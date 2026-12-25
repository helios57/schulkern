// Package catalog is the catalog of the epochs feature (PLAN Phase 2, DATA-MODEL §4). Slice 2A.1
// brings the epochs of the school year (REQ-CUST-ACAD-006, ADR-27; UJ-17.S29, E14, E15): their days,
// the enrolment window and the closing week, and the state that follows from these dates and the
// injected clock. Modules and offerings join with their slices.
package catalog

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// DB is what the package needs from a pool or a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Dates are the days of an epoch as the school admin enters them; every day is a calendar day (UTC
// midnight), both ends inclusive. The enrolment window opens at the start of EnrolFirst and closes on
// EnrolLast at ClosesAt ("HH:MM"), Europe/Zurich.
type Dates struct {
	First, Last               time.Time
	EnrolFirst, EnrolLast     time.Time
	ClosesAt                  string
	ClosingFirst, ClosingLast time.Time
}

// Epoch is a saved epoch.
type Epoch struct {
	ID     string
	YearID string
	Number int
	Dates
	DrawSeed int64
	// Overridden is set when the school admin saved it over an overlap with a reason.
	Overridden bool
	// Offerings is the number of its offerings that are not cancelled (slice 2A.7).
	Offerings int
	// Released is the number of its released offerings (slice 2D.2): a change of its dates tells people.
	Released int
	// YearPlanningFrom is the date of the year planning of the epoch's school year (slice 2D.21; REQ-CUST-ACAD-045): from that
	// day the epoch takes enrolments before its window opens; the zero time without one.
	YearPlanningFrom time.Time
	// YearReleased: the school year is in preparation no more (slice 11A.2a); until then only staff find the epoch (Find, Get).
	YearReleased bool
}

// State is the state of an epoch, from its dates and the clock alone.
type State int

const (
	Planned State = iota + 1
	EnrolmentOpen
	Running
	Done
)

// Status is an epoch's state at an instant, with its two marks.
type Status struct {
	State State
	// ClosingWeekNow: running, and today lies in the closing week.
	ClosingWeekNow bool
	// EnrolmentClosed: planned, after the enrolment window closed.
	EnrolmentClosed bool
}

// ErrInvalid is an input the epochs refuse; the error names the field after a colon.
var ErrInvalid = errors.New("epochs: invalid")

func invalid(field string) error { return fmt.Errorf("%w: %s", ErrInvalid, field) }

// Day is the calendar day of an instant in Europe/Zurich, as UTC midnight.
func Day(t time.Time) time.Time {
	z := t.In(clock.Zurich)
	return time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
}

// closesAt reads "HH:MM" as minutes after midnight.
func closesAt(s string) (h, m int, ok bool) {
	hs, ms, found := strings.Cut(s, ":")
	if !found || len(hs) != 2 || len(ms) != 2 {
		return 0, 0, false
	}
	h, err1 := strconv.Atoi(hs)
	m, err2 := strconv.Atoi(ms)
	return h, m, err1 == nil && err2 == nil && h >= 0 && h <= 23 && m >= 0 && m <= 59
}

// Window is the enrolment window as instants: [opens, closes).
func (d Dates) Window() (opens, closes time.Time) {
	h, m, _ := closesAt(d.ClosesAt)
	opens = time.Date(d.EnrolFirst.Year(), d.EnrolFirst.Month(), d.EnrolFirst.Day(), 0, 0, 0, 0, clock.Zurich)
	closes = time.Date(d.EnrolLast.Year(), d.EnrolLast.Month(), d.EnrolLast.Day(), h, m, 0, 0, clock.Zurich)
	return opens, closes
}

// Check refuses dates that cannot be saved: "dates" for a missing day or time, "end" for an end
// before the start, "closing_week" for a closing week outside the epoch, "enrolment_window" for a
// window that closes before it opens. The overlap with another epoch is a warning, not checked here.
func Check(d Dates) error {
	for _, t := range []time.Time{d.First, d.Last, d.EnrolFirst, d.EnrolLast, d.ClosingFirst, d.ClosingLast} {
		if t.IsZero() {
			return invalid("dates")
		}
	}
	if _, _, ok := closesAt(d.ClosesAt); !ok {
		return invalid("dates")
	}
	if d.Last.Before(d.First) {
		return invalid("end")
	}
	if d.ClosingLast.Before(d.ClosingFirst) || d.ClosingFirst.Before(d.First) || d.ClosingLast.After(d.Last) {
		return invalid("closing_week")
	}
	if opens, closes := d.Window(); !closes.After(opens) {
		return invalid("enrolment_window")
	}
	return nil
}

// StatusAt is the epoch's state at the instant now.
func (d Dates) StatusAt(now time.Time) Status {
	today := Day(now)
	switch {
	case today.After(d.Last):
		return Status{State: Done}
	case !today.Before(d.First):
		return Status{State: Running, ClosingWeekNow: !today.Before(d.ClosingFirst) && !today.After(d.ClosingLast)}
	}
	opens, closes := d.Window()
	switch {
	case now.Before(opens):
		return Status{State: Planned}
	case now.Before(closes):
		return Status{State: EnrolmentOpen}
	}
	return Status{State: Planned, EnrolmentClosed: true}
}

// YearPlanningOpen reports whether the epoch takes enrolments before its own window opens, because the date of the year
// planning has been reached (slice 2D.21): once the window has opened the window's own rules apply, as before it.
func (e Epoch) YearPlanningOpen(now time.Time) bool {
	if e.YearPlanningFrom.IsZero() {
		return false
	}
	opens, _ := e.Window()
	return now.Before(opens) && !Day(now).Before(e.YearPlanningFrom)
}

// EnrolFrom is the first day the epoch takes enrolments while its window has not opened: the opening of its window, or the
// date of the year planning when that is earlier; ok is false once the window has opened.
func (e Epoch) EnrolFrom(now time.Time) (day time.Time, ok bool) {
	opens, _ := e.Window()
	if !now.Before(opens) {
		return time.Time{}, false
	}
	day = e.EnrolFirst
	if !e.YearPlanningFrom.IsZero() && e.YearPlanningFrom.Before(day) {
		day = e.YearPlanningFrom
	}
	return day, true
}

// Planning is the epoch being planned at now, the one every default looks at (the dashboard card, the person
// page, the plan, the coach's list, the enrolment overview and its reminder): the epoch whose enrolment
// window is open, else the first whose window has closed and which has not started (on its first day it
// runs), else the next one to come, else the running one; the last epoch when all are over. ok is false
// without epochs.
func Planning(list []Epoch, now time.Time) (e Epoch, ok bool) {
	for _, want := range []func(st Status) bool{
		func(st Status) bool { return st.State == EnrolmentOpen },
		func(st Status) bool { return st.State == Planned && st.EnrolmentClosed },
		func(st Status) bool { return st.State == Planned },
		func(st Status) bool { return st.State == Running },
	} {
		for _, c := range list {
			if want(c.StatusAt(now)) {
				return c, true
			}
		}
	}
	if len(list) == 0 {
		return Epoch{}, false
	}
	return list[len(list)-1], true
}

// Overlap is another epoch whose days meet the dates, and the days both would run.
type Overlap struct {
	Epoch       Epoch
	First, Last time.Time
}

// FindOverlap returns the epoch of others (the lowest number) whose days meet d, leaving out the
// epoch with the ID self; ok is false when none does.
func FindOverlap(d Dates, self string, others []Epoch) (o Overlap, ok bool) {
	for _, e := range others {
		if e.ID == self || d.First.After(e.Last) || d.Last.Before(e.First) {
			continue
		}
		first, last := d.First, d.Last
		if e.First.After(first) {
			first = e.First
		}
		if e.Last.Before(last) {
			last = e.Last
		}
		return Overlap{Epoch: e, First: first, Last: last}, true
	}
	return Overlap{}, false
}

// Year is a school year: the one that holds today, else the next one.
type Year struct {
	ID          string
	First, Last time.Time
}

// YearOf finds the school year that holds today (a day), else the next one; ok is false without one. A year in preparation is neither
// (docs/architecture/SCHOOL-YEAR.md §2).
func YearOf(ctx context.Context, db DB, today time.Time) (y Year, ok bool, err error) {
	err = db.QueryRow(ctx, `
		SELECT academic_year_id::text, lower(period), upper(period) - 1 FROM released_years
		WHERE upper(period) > $1::date
		ORDER BY lower(period)
		LIMIT 1`, today.Format(time.DateOnly)).Scan(&y.ID, &y.First, &y.Last)
	if errors.Is(err, pgx.ErrNoRows) {
		return Year{}, false, nil
	}
	if err != nil {
		return Year{}, false, fmt.Errorf("epochs: reading the school year: %w", err)
	}
	return y, true, nil
}

// YearByID reads one school year; ok is false when none has the ID, or when it is in preparation and the caller may not learn of it.
func YearByID(ctx context.Context, db DB, id string) (y Year, ok bool, err error) {
	var released bool
	err = db.QueryRow(ctx, `SELECT academic_year_id::text, lower(period), upper(period) - 1, year_released(academic_year_id) FROM academic_years WHERE academic_year_id = $1::uuid`, id).
		Scan(&y.ID, &y.First, &y.Last, &released)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !released && !StaffReads(ctx) {
		return Year{}, false, nil
	}
	if err != nil {
		return Year{}, false, fmt.Errorf("epochs: reading the school year: %w", err)
	}
	return y, true, nil
}

// SchoolYearOf finds the school year that counts on a day for what is done or still open: the one that holds the day; in the summer,
// when no year does, the one that ended last, else the next one; ok is false without any.
func SchoolYearOf(ctx context.Context, db DB, day time.Time) (y Year, ok bool, err error) {
	err = db.QueryRow(ctx, `
		SELECT academic_year_id::text, lower(period), upper(period) - 1 FROM released_years
		ORDER BY period @> $1::date DESC, lower(period) <= $1::date DESC, CASE WHEN lower(period) <= $1::date THEN lower(period) END DESC, lower(period)
		LIMIT 1`, day.Format(time.DateOnly)).Scan(&y.ID, &y.First, &y.Last)
	if errors.Is(err, pgx.ErrNoRows) {
		return Year{}, false, nil
	}
	if err != nil {
		return Year{}, false, fmt.Errorf("epochs: reading the school year: %w", err)
	}
	return y, true, nil
}

// SchoolDay is the day whose enrolments count when an epoch that has begun is read: the day itself, or in the summer, when nobody is
// enrolled, the last day of the school year that ended last.
func SchoolDay(ctx context.Context, db DB, day time.Time) (time.Time, error) {
	y, ok, err := SchoolYearOf(ctx, db, day)
	if err == nil && ok && day.After(y.Last) {
		return y.Last, nil
	}
	return day, err
}

// NextYear is the school year after cur (the first that begins after cur's last day); without a cur it is the one in preparation. ok is false
// without one. released says whether it is in preparation no more: until then only staff may learn of it (StaffReads).
func NextYear(ctx context.Context, db DB, cur Year) (y Year, released, ok bool, err error) {
	err = db.QueryRow(ctx, `
		SELECT academic_year_id::text, lower(period), upper(period) - 1, year_released(academic_year_id) FROM academic_years
		WHERE CASE WHEN $1 = '' THEN NOT year_released(academic_year_id) ELSE lower(period) > $2::date END
		ORDER BY lower(period)
		LIMIT 1`, cur.ID, cur.Last.Format(time.DateOnly)).Scan(&y.ID, &y.First, &y.Last, &released)
	if errors.Is(err, pgx.ErrNoRows) {
		return Year{}, false, false, nil
	}
	if err != nil {
		return Year{}, false, false, fmt.Errorf("epochs: reading the next school year: %w", err)
	}
	return y, released, true, nil
}

// StaffReads reports whether the caller may learn of a school year in preparation with its epochs: the teachers, the care staff and the office,
// who plan it, and a job, which has no caller. For everybody else the year does not exist (REQ-CUST-GOV-062).
func StaffReads(ctx context.Context) bool {
	p, ok := session.PrincipalFrom(ctx)
	return !ok || p.Roles&(authz.RoleTeacher|authz.RoleCareStaff|authz.Office) != 0
}

// YearAhead reports whether the school year lies ahead of the one that holds today: it is in preparation, or it has not begun and
// another year still holds today. In the gap between two years the next one is the year of today (YearOf), so
// it is not ahead. The epochs of a year ahead take no enrolments, so the jobs of their windows do nothing
// (slice 2D.26).
func YearAhead(ctx context.Context, db DB, yearID string, now time.Time) (bool, error) {
	ahead, _, err := YearAheadUntil(ctx, db, yearID, now)
	return ahead, err
}

// YearAheadUntil is YearAhead and, for a year ahead, the first instant of the day after the last day of the year of today (in
// Zurich), when the year of the epochs becomes the year of today: a job of a window that came due earlier is queued again then
// (slice 2D.27), also when the dates of the current year moved after the window was saved.
func YearAheadUntil(ctx context.Context, db DB, yearID string, now time.Time) (ahead bool, again time.Time, err error) {
	today := Day(now)
	var begins time.Time
	var released bool
	if err := db.QueryRow(ctx, `SELECT lower(period), year_released(academic_year_id) FROM academic_years WHERE academic_year_id = $1::uuid`, yearID).
		Scan(&begins, &released); err != nil {
		return false, time.Time{}, fmt.Errorf("epochs: reading the school year: %w", err)
	}
	if !released {
		// Nobody knows when the school releases it: the window looks again when the next day begins.
		return true, time.Date(today.Year(), today.Month(), today.Day()+1, 0, 0, 0, 0, clock.Zurich), nil
	}
	if !begins.After(today) {
		return false, time.Time{}, nil
	}
	cur, ok, err := YearOf(ctx, db, today)
	if err != nil || !ok || cur.ID == yearID {
		return false, time.Time{}, err
	}
	return true, time.Date(cur.Last.Year(), cur.Last.Month(), cur.Last.Day()+1, 0, 0, 0, 0, clock.Zurich), nil
}

// Postpone queues a window job again for `at`, with its payload: the job came due while its year was still ahead. Once per
// epoch, instant and day.
func Postpone(ctx context.Context, db jobs.DB, now time.Time, kind string, payload []byte, at time.Time) error {
	epochID, instant, ok := OpenPayload(payload)
	if !ok {
		return nil
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: kind, Payload: payload, RunAt: at,
		IdempotencyKey: kind + ":" + epochID + ":" + strconv.FormatInt(instant.Unix(), 10) + ":again:" + strconv.FormatInt(at.Unix(), 10)})
}

// errWindowBefore is an enrolment window that opens before the year of its epochs is the year of today.
var errWindowBefore = fmt.Errorf("%w: window_before_year", ErrInvalid)

// errBadYear is a year_id that is neither the school year of today nor the one after it.
var errBadYear = fmt.Errorf("%w: year_id", ErrInvalid)

// ChooseYear resolves the year of a request (slice 2D.26): an empty ID is the school year that holds today (for staff, without one, the year in
// preparation); otherwise the ID must name that year or the one after it. found is false without any school year. A year in preparation is an
// unknown ID for whoever may not learn of it.
func ChooseYear(ctx context.Context, db DB, today time.Time, id string) (y Year, found bool, err error) {
	cur, ok, err := YearOf(ctx, db, today)
	if err != nil {
		return Year{}, false, err
	}
	if ok && (id == "" || id == cur.ID) {
		return cur, true, nil
	}
	next, released, found, err := NextYear(ctx, db, cur)
	if err != nil {
		return Year{}, false, err
	}
	found = found && (released || StaffReads(ctx))
	if found && (id == next.ID || id == "" && !ok) {
		return next, true, nil
	}
	if !ok && !found {
		return Year{}, false, nil
	}
	return Year{}, false, errBadYear
}

// HasEpochs reports whether something of the epochs is planned in a school year: then it is not removed with a click (schoolyear.Keeps, slice 11A.2b).
func HasEpochs(ctx context.Context, db schoolyear.Querier, yearID string) (has bool, err error) {
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM epochs WHERE academic_year_id = $1::uuid UNION ALL SELECT 1 FROM epoch_year_settings WHERE academic_year_id = $1::uuid
		UNION ALL SELECT 1 FROM year_summaries WHERE academic_year_id = $1::uuid UNION ALL SELECT 1 FROM year_general_texts WHERE academic_year_id = $1::uuid)`, yearID).Scan(&has); err != nil {
		return false, fmt.Errorf("epochs: looking for the epochs of a year: %w", err)
	}
	return has, nil
}

// Years lists every school year by its first day (the epoch choice of the coach, slice 2D.9).
func Years(ctx context.Context, db DB) ([]Year, error) {
	rows, err := db.Query(ctx, `SELECT academic_year_id::text, lower(period), upper(period) - 1 FROM academic_years ORDER BY lower(period)`)
	if err != nil {
		return nil, fmt.Errorf("epochs: listing the school years: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Year, error) {
		var y Year
		return y, row.Scan(&y.ID, &y.First, &y.Last)
	})
	if err != nil {
		return nil, fmt.Errorf("epochs: listing the school years: %w", err)
	}
	return out, nil
}

const selectEpoch = `
	SELECT epoch_id::text, academic_year_id::text, number, lower(active_period), upper(active_period) - 1,
	       lower(enrolment_window), upper(enrolment_window), lower(closing_week), upper(closing_week) - 1,
	       draw_seed, override_reason IS NOT NULL, counted.offerings, counted.released,
	       (SELECT y.year_planning_from FROM epoch_year_settings y WHERE y.academic_year_id = epochs.academic_year_id), year_released(academic_year_id)
	FROM epochs CROSS JOIN LATERAL (
	    SELECT (count(*) FILTER (WHERE o.status <> 'CANCELLED'))::integer AS offerings, (count(*) FILTER (WHERE o.status = 'RELEASED'))::integer AS released
	    FROM module_offerings o WHERE o.epoch_id = epochs.epoch_id) counted`

func scanEpoch(row pgx.Row) (Epoch, error) {
	var e Epoch
	var opens, closes time.Time
	var planning *time.Time
	err := row.Scan(&e.ID, &e.YearID, &e.Number, &e.First, &e.Last, &opens, &closes, &e.ClosingFirst, &e.ClosingLast,
		&e.DrawSeed, &e.Overridden, &e.Offerings, &e.Released, &planning, &e.YearReleased)
	if err != nil {
		return Epoch{}, err
	}
	if planning != nil {
		e.YearPlanningFrom = *planning
	}
	e.EnrolFirst, e.EnrolLast = Day(opens), Day(closes)
	e.ClosesAt = closes.In(clock.Zurich).Format("15:04")
	return e, nil
}

// List returns the epochs of a school year by number.
func List(ctx context.Context, db DB, yearID string) ([]Epoch, error) {
	rows, err := db.Query(ctx, selectEpoch+` WHERE academic_year_id = $1::uuid ORDER BY number`, yearID)
	if err != nil {
		return nil, fmt.Errorf("epochs: listing: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Epoch, error) { return scanEpoch(row) })
	if err != nil {
		return nil, fmt.Errorf("epochs: listing: %w", err)
	}
	return out, nil
}

// everyEpoch reads the epochs of every school year in the order of their first days.
func everyEpoch(ctx context.Context, db DB) ([]Epoch, error) {
	rows, err := db.Query(ctx, selectEpoch+` ORDER BY lower(active_period), number`)
	if err != nil {
		return nil, fmt.Errorf("epochs: listing: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Epoch, error) { return scanEpoch(row) })
	if err != nil {
		return nil, fmt.Errorf("epochs: listing: %w", err)
	}
	return out, nil
}

// ErrNotFound means no epoch has the ID.
var ErrNotFound = errors.New("epochs: not found")

// Get returns one epoch, locked for the rest of the transaction.
func Get(ctx context.Context, tx DB, id string) (Epoch, error) {
	e, err := scanEpoch(tx.QueryRow(ctx, selectEpoch+` WHERE epoch_id = $1::uuid FOR UPDATE OF epochs`, id))
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !e.YearReleased && !StaffReads(ctx) {
		return Epoch{}, ErrNotFound
	}
	if err != nil {
		return Epoch{}, fmt.Errorf("epochs: reading: %w", err)
	}
	return e, nil
}

// Find returns one epoch of any school year without locking it (a read of an earlier year's epoch, e.g. an
// old self module).
func Find(ctx context.Context, db DB, id string) (Epoch, error) {
	e, err := scanEpoch(db.QueryRow(ctx, selectEpoch+` WHERE epoch_id = $1::uuid`, id))
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !e.YearReleased && !StaffReads(ctx) {
		return Epoch{}, ErrNotFound
	}
	if err != nil {
		return Epoch{}, fmt.Errorf("epochs: reading: %w", err)
	}
	return e, nil
}

// LockYear takes the school year's row for the rest of the transaction: two saves of its epochs run
// one after the other, so neither misses the other's overlap or number.
func LockYear(ctx context.Context, tx DB, yearID string) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM academic_years WHERE academic_year_id = $1::uuid FOR UPDATE`, yearID); err != nil {
		return fmt.Errorf("epochs: locking the school year: %w", err)
	}
	return nil
}

// RandomSeed is the seed of a new epoch's draw (DATA-MODEL §4).
func RandomSeed() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails (Go 1.24+)
	return int64(binary.BigEndian.Uint64(b[:]) >> 1)
}

// Override is the school admin's reason to save over an overlap; empty Reason clears the mark.
type Override struct {
	Reason string
	By     string
	At     time.Time
}

func ranges(d Dates) (period, closing string, opens, closes time.Time) {
	opens, closes = d.Window()
	day := func(t time.Time) string { return t.Format(time.DateOnly) }
	period = "[" + day(d.First) + "," + day(d.Last.AddDate(0, 0, 1)) + ")"
	closing = "[" + day(d.ClosingFirst) + "," + day(d.ClosingLast.AddDate(0, 0, 1)) + ")"
	return period, closing, opens, closes
}

// Insert creates an epoch of the year with the next number and the seed of its draw. Check has
// passed; the caller holds LockYear.
func Insert(ctx context.Context, tx DB, yearID string, d Dates, seed int64, o Override) (Epoch, error) {
	if err := Check(d); err != nil {
		return Epoch{}, err
	}
	period, closing, opens, closes := ranges(d)
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed,
		                    override_reason, override_by, override_at)
		VALUES ($1::uuid, (SELECT coalesce(max(number), 0) + 1 FROM epochs WHERE academic_year_id = $1::uuid),
		        $2::daterange, tstzrange($3, $4), $5::daterange, $6, NULLIF($7, ''), NULLIF($8, '')::uuid, $9)
		RETURNING epoch_id::text`,
		yearID, period, opens, closes, closing, seed, o.Reason, o.By, overrideAt(o)).Scan(&id)
	if err != nil {
		return Epoch{}, fmt.Errorf("epochs: creating: %w", err)
	}
	return Get(ctx, tx, id)
}

// Update changes an epoch's dates and its override mark. The caller has checked the dates (Check) and holds LockYear.
func Update(ctx context.Context, tx DB, id string, d Dates, o Override) (Epoch, error) {
	period, closing, opens, closes := ranges(d)
	_, err := tx.Exec(ctx, `
		UPDATE epochs SET active_period = $2::daterange, enrolment_window = tstzrange($3, $4), closing_week = $5::daterange,
		                  override_reason = NULLIF($6, ''), override_by = NULLIF($7, '')::uuid, override_at = $8
		WHERE epoch_id = $1::uuid`,
		id, period, opens, closes, closing, o.Reason, o.By, overrideAt(o))
	if err != nil {
		return Epoch{}, fmt.Errorf("epochs: changing: %w", err)
	}
	return Get(ctx, tx, id)
}

func overrideAt(o Override) *time.Time {
	if o.Reason == "" {
		return nil
	}
	return &o.At
}

// JobEnrolmentOpen is the job that tells students and guardians the enrolment window of an epoch has
// opened (slice 2B.1, UJ-15.S24). Its payload is the epoch ID (field 1) and the opening instant in
// Unix seconds (field 2), so a job for a window that was moved since is recognised and skipped.
const JobEnrolmentOpen = "epochs.enrolment_open"

// ScheduleOpen queues the job for the opening of the epoch's enrolment window, due at that instant,
// once per epoch and instant. A window that has opened already needs none.
func ScheduleOpen(ctx context.Context, db jobs.DB, now time.Time, epochID string, d Dates) error {
	opens, _ := d.Window()
	if !opens.After(now) {
		return nil
	}
	payload := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), epochID)
	payload = protowire.AppendVarint(protowire.AppendTag(payload, 2, protowire.VarintType), uint64(opens.Unix()))
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: JobEnrolmentOpen, Payload: payload, RunAt: opens,
		IdempotencyKey: JobEnrolmentOpen + ":" + epochID + ":" + strconv.FormatInt(opens.Unix(), 10)})
}

// The two reminders of the coach (slice 2F.8; REQ-CUST-ACAD-021, REQ-CUST-ACAD-012): JobTrialReminder at the start of the eighth
// day of an epoch tells her of the trials of her coachees that nobody decided, JobPlanReminder at the start of the seventh day
// before the epoch of the coachees without a confirmed plan. Their payload is that of JobEnrolmentOpen (the epoch ID and the
// instant), so a job for dates that were moved since is recognised and skipped.
const (
	JobTrialReminder = "epochs.trial_reminder"
	JobPlanReminder  = "epochs.plan_reminder"
)

// TrialReminderAt is the start (Europe/Zurich) of the eighth day of the epoch: the day after its first week.
func TrialReminderAt(d Dates) time.Time {
	return time.Date(d.First.Year(), d.First.Month(), d.First.Day()+7, 0, 0, 0, 0, clock.Zurich)
}

// PlanReminderAt is the start (Europe/Zurich) of the seventh day before the first day of the epoch.
func PlanReminderAt(d Dates) time.Time {
	return time.Date(d.First.Year(), d.First.Month(), d.First.Day()-7, 0, 0, 0, 0, clock.Zurich)
}

// JobRemindersBackfill is the job that queues the two reminders of every epoch that existed before they did (slice 2F.8): it
// runs once and does what saving each epoch again would do.
const JobRemindersBackfill = "epochs.reminders_backfill"

// EnqueueRemindersBackfill queues the backfill once (a start of the feature asks for it each time, the key makes it one job).
func EnqueueRemindersBackfill(ctx context.Context, db jobs.DB, now time.Time) error {
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: JobRemindersBackfill, IdempotencyKey: JobRemindersBackfill + ":v1"})
}

// ScheduleReminders queues the two reminders of the coach for the dates of the epoch, each due at its instant, once per epoch and
// instant (a handler reminds once per epoch besides). An instant that has passed needs none. Saving an epoch again with other
// dates queues them for the new instants; the earlier jobs find their instant moved and do nothing.
func ScheduleReminders(ctx context.Context, db jobs.DB, now time.Time, epochID string, d Dates) error {
	for _, r := range []struct {
		kind string
		at   time.Time
	}{{JobTrialReminder, TrialReminderAt(d)}, {JobPlanReminder, PlanReminderAt(d)}} {
		if !r.at.After(now) {
			continue
		}
		payload := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), epochID)
		payload = protowire.AppendVarint(protowire.AppendTag(payload, 2, protowire.VarintType), uint64(r.at.Unix()))
		if err := jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: r.kind, Payload: payload, RunAt: r.at,
			IdempotencyKey: r.kind + ":" + epochID + ":" + strconv.FormatInt(r.at.Unix(), 10)}); err != nil {
			return err
		}
	}
	return nil
}

// ScheduleAllReminders queues the reminders of every epoch: for the epochs that existed before the reminders did (the backfill), and for
// those the demo writes without saving each.
func ScheduleAllReminders(ctx context.Context, db DB, now time.Time) error {
	list, err := everyEpoch(ctx, db)
	if err != nil {
		return err
	}
	for _, e := range list {
		if err := ScheduleReminders(ctx, db, now, e.ID, e.Dates); err != nil {
			return err
		}
	}
	return nil
}

// JobDraw is the job that runs the draw of an epoch when its enrolment window closes (slice 2B.5,
// UJ-15.S10, UJ-02.S16). Its payload is that of JobEnrolmentOpen: the epoch ID and the closing instant,
// so a job for a window that was moved since is recognised and skipped.
const JobDraw = "epochs.draw"

// ScheduleDraw queues the draw for the closing of the epoch's enrolment window, due at that instant,
// once per epoch and instant. A window that was closed early, to an instant that has passed, is drawn
// at the next job tick: the job is due now and still carries the closing instant.
func ScheduleDraw(ctx context.Context, db jobs.DB, now time.Time, epochID string, d Dates) error {
	_, closes := d.Window()
	runAt := closes
	if !closes.After(now) {
		runAt = now
	}
	payload := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), epochID)
	payload = protowire.AppendVarint(protowire.AppendTag(payload, 2, protowire.VarintType), uint64(closes.Unix()))
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: JobDraw, Payload: payload, RunAt: runAt,
		IdempotencyKey: JobDraw + ":" + epochID + ":" + strconv.FormatInt(closes.Unix(), 10)})
}

// ScheduleDrawNow queues the draw of an epoch whose window closed at `closes` again, due now (slice 2D.24): an offering that left a
// whole-year series before the series' draw has requests that its epoch's draw has not seen. Once per call instant.
func ScheduleDrawNow(ctx context.Context, db jobs.DB, now time.Time, epochID string, closes time.Time) error {
	payload := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), epochID)
	payload = protowire.AppendVarint(protowire.AppendTag(payload, 2, protowire.VarintType), uint64(closes.Unix()))
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: "epochs", Kind: JobDraw, Payload: payload, RunAt: now,
		IdempotencyKey: JobDraw + ":" + epochID + ":" + strconv.FormatInt(closes.Unix(), 10) + ":now:" + strconv.FormatInt(now.UnixNano(), 10)})
}

// OpenPayload reads the payload of JobEnrolmentOpen and JobDraw (the instant is the opening of the
// window, or its closing).
func OpenPayload(b []byte) (epochID string, opens time.Time, ok bool) {
	for len(b) > 0 {
		number, kind, n := protowire.ConsumeTag(b)
		if n < 0 {
			return "", time.Time{}, false
		}
		b = b[n:]
		switch {
		case number == 1 && kind == protowire.BytesType:
			v, n := protowire.ConsumeString(b)
			if n < 0 {
				return "", time.Time{}, false
			}
			epochID, b = v, b[n:]
		case number == 2 && kind == protowire.VarintType:
			v, n := protowire.ConsumeVarint(b)
			if n < 0 {
				return "", time.Time{}, false
			}
			opens, b = time.Unix(int64(v), 0), b[n:]
		default:
			n := protowire.ConsumeFieldValue(number, kind, b)
			if n < 0 {
				return "", time.Time{}, false
			}
			b = b[n:]
		}
	}
	return epochID, opens, epochID != "" && !opens.IsZero()
}
