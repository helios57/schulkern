// Package daysheet serves schulkern.epochs.v1.DaySheetService (slice 2E.6; REQ-CUST-ACAD-034, REQ-CUST-ACAD-035,
// REQ-CUST-ACAD-036; UJ-17.S64, S65, E32, E33, E34): the day sheet *Tagblatt* of an epoch's weekday as an A4 PDF and the
// marks *nicht da* per student, day and time window. The sheet is computed on request and nothing of it is stored; a mark is
// live only: it tells nobody, writes no audit row and is deleted without a trace.
package daysheet

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EventType is the live event of a mark set or removed (scopes: the office and every teacher).
const EventType = "schulkern.epochs.v1.NotThereChanged"

// maxFile is the largest file one answer carries (the transport's payload limit is 256 KiB).
var maxFile = 240 << 10

// Service implements DaySheetService.
type Service struct {
	epochsv1.UnimplementedDaySheetServiceServer
	pool *pgxpool.Pool
	// db is what the reads use: the pool, or a database that fails in a test.
	db    catalog.DB
	clock clock.Clock
	log   *slog.Logger
	// presence knows who is reported absent (Presence, ADR-24); nobody is while no feature keeps the absences.
	presence *presence.Hooks
	// duty knows for whom somebody stands in; nobody does while no feature keeps the substitutions.
	duty *duty.Hooks
	// wake starts the job runner after a commit that wrote notices; nil for none.
	wake func()
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// done turns an error of the database into INTERNAL and keeps a status as it is.
func (s *Service) done(what string, err error) error {
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "daysheet", what, err)
}

// readers are the callers who read the sheet and the marks: every teacher and the office (authz decides).
func readers(p session.Principal) error {
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionDaySheet) {
		return status.Error(codes.PermissionDenied, "daysheet")
	}
	return nil
}

// dayOf reads a calendar day; an unset or impossible one is not ok.
func dayOf(d *commonv1.LocalDate) (time.Time, bool) {
	if d == nil {
		return time.Time{}, false
	}
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	return t, d.GetYear() >= 1900 && d.GetYear() <= 9999 && t.Year() == int(d.GetYear()) && int(t.Month()) == int(d.GetMonth()) && t.Day() == int(d.GetDay())
}

func dateText(t time.Time) string { return t.Format(time.DateOnly) }

// weekdayOf is 1 (Monday) to 7 (Sunday).
func weekdayOf(t time.Time) int {
	if w := int(t.Weekday()); w != 0 {
		return w
	}
	return 7
}

// reader runs queries and keeps the first error, so a load asks its error once.
type reader struct {
	ctx context.Context
	db  catalog.DB
	err error
}

// rows runs a query and scans every row with scan; after an error it returns nothing.
func rows[T any](r *reader, sql string, scan func(row pgx.CollectableRow) (T, error), args ...any) []T {
	if r.err != nil {
		return nil
	}
	found, err := r.db.Query(r.ctx, sql, args...)
	if err != nil {
		r.err = err
		return nil
	}
	out, err := pgx.CollectRows(found, scan)
	r.err = err
	return out
}

// window is a time window or fixed block of the weekday.
type window struct {
	ID         string
	Position   int
	Number     int // window_number: what people read, 0 for a fixed block
	Start, End string
	Fixed      bool
	Label      string
}

// grid is a time grid to choose from.
type grid struct {
	ID, Name string
	Default  bool
}

// offering is a released offering of the weekday, placed in the columns of the grid shown.
type offering struct {
	ID, Title, Grid string
	First, Last     int
	Own             bool
	Start, End      string
	Subject, Art    int32
	// Personal is the student whose personal offering it is, "" for none.
	Personal string
	// Special: an offering of a special day, which stands by its real times and is on every sheet.
	Special bool
}

// colour is the colour of the offering's Art, else of its subject (REQ-CUST-ACAD-039); 0 is neutral.
func (o offering) colour() int32 {
	if o.Art > 0 {
		return o.Art
	}
	return o.Subject
}

// placed are the indexes of the module windows an offering stands in, and whether its real times are printed: an offering of
// the grid shown stands in the windows it names, one with an own time or of another grid in every window it overlaps.
func placed(o offering, gridID string, windows []window) (at []int, times bool) {
	byWindows := o.Grid == gridID && !o.Own && o.First > 0
	for i, w := range windows {
		if w.Fixed {
			continue
		}
		in := o.First <= w.Position && w.Position <= o.Last
		if !byWindows {
			in = o.Start != "" && o.End != "" && o.Start < w.End && w.Start < o.End
		}
		if in {
			at = append(at, i)
		}
	}
	if o.Special && len(at) == 0 {
		at = nearest(o, windows)
	}
	return at, !byWindows
}

// nearest is the module window that begins closest to an offering of a special day whose times lie in none, so that it is on the sheet all the same.
func nearest(o offering, windows []window) []int {
	best, gap := -1, 0
	for i, w := range windows {
		if d := minutes(w.Start) - minutes(o.Start); !w.Fixed && (best < 0 || max(d, -d) < gap) {
			best, gap = i, max(d, -d)
		}
	}
	if best < 0 {
		return nil
	}
	return []int{best}
}

// minutes is a time of day "HH:MM" as minutes after midnight.
func minutes(s string) int {
	t, _ := time.Parse("15:04", s)
	return t.Hour()*60 + t.Minute()
}

// cell is one offering of a person in a window.
type cell struct {
	Title, Times string
	Trial        bool
	Colour       int32
}

// person is a row of the sheet.
type person struct {
	ID, Name, Class string
	Staff           bool
	Cells           map[string][]cell // by window ID
}

// view is the day sheet as the screen and the PDF read it.
type view struct {
	epoch   catalog.Epoch
	epochs  []catalog.Epoch
	date    time.Time // the zero time without a date
	weekday int
	grids   []grid
	grid    grid
	windows []window
	people  []person
}

// epochOnDay is the epoch whose days hold the day; ok is false for a day in no epoch, and in one of a year that nobody has released.
func epochOnDay(ctx context.Context, db catalog.DB, day time.Time) (e catalog.Epoch, ok bool, err error) {
	var id string
	err = db.QueryRow(ctx, `SELECT epoch_id::text FROM epochs WHERE active_period @> $1::date AND year_released(academic_year_id)`, dateText(day)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, false, nil
	}
	if err != nil {
		return e, false, err
	}
	e, err = catalog.Find(ctx, db, id)
	return e, err == nil, err
}

// defaultEpoch is the epoch of the list that has not ended (the running one, else the next), else the last one.
func defaultEpoch(list []catalog.Epoch, today time.Time) catalog.Epoch {
	for _, e := range list {
		if !e.Last.Before(today) {
			return e
		}
	}
	return list[len(list)-1]
}

// resolve finds the epoch, the day or weekday and the grid of a request: the checks that both the screen and the PDF make.
// found is false while the school has no epoch to show.
func (s *Service) resolve(ctx context.Context, db catalog.DB, now time.Time, epochID string, date *commonv1.LocalDate, weekday int32, gridID, user string) (v *view, found bool, err error) {
	if gridID != "" && !isUUID(gridID) {
		return nil, false, status.Error(codes.InvalidArgument, "grid_id")
	}
	if v, found, err = s.when(ctx, db, now, epochID, date, weekday); err != nil || !found {
		return nil, false, err
	}
	return v, true, v.pickGrid(ctx, db, now, gridID, user)
}

// when finds the epoch and the day or weekday of a request, without a grid.
func (s *Service) when(ctx context.Context, db catalog.DB, now time.Time, epochID string, date *commonv1.LocalDate, weekday int32) (v *view, found bool, err error) {
	if epochID != "" && !isUUID(epochID) {
		return nil, false, status.Error(codes.InvalidArgument, "epoch_id")
	}
	v = &view{}
	today := catalog.Day(now)
	if date != nil {
		day, ok := dayOf(date)
		if !ok {
			return nil, false, status.Error(codes.InvalidArgument, "date")
		}
		if v.weekday = weekdayOf(day); v.weekday > 5 {
			return nil, false, status.Error(codes.FailedPrecondition, "weekend")
		}
		on, inside, err := epochOnDay(ctx, db, day)
		if err != nil {
			return nil, false, err
		}
		if !inside {
			return nil, false, status.Error(codes.FailedPrecondition, "outside_epoch")
		}
		if epochID != "" && epochID != on.ID {
			if _, err := catalog.Find(ctx, db, epochID); errors.Is(err, catalog.ErrNotFound) {
				return nil, false, status.Error(codes.NotFound, "epoch")
			} else if err != nil {
				return nil, false, err
			}
			return nil, false, status.Error(codes.FailedPrecondition, "other_epoch")
		}
		v.date, v.epoch = day, on
	} else {
		if v.weekday = int(weekday); v.weekday < 0 || v.weekday > 5 {
			return nil, false, status.Error(codes.InvalidArgument, "weekday")
		}
		if v.weekday == 0 {
			if v.weekday = weekdayOf(today); v.weekday > 5 {
				v.weekday = 1
			}
		}
		if epochID != "" {
			e, err := catalog.Find(ctx, db, epochID)
			if errors.Is(err, catalog.ErrNotFound) {
				return nil, false, status.Error(codes.NotFound, "epoch")
			}
			if err != nil {
				return nil, false, err
			}
			v.epoch = e
		}
	}
	yearID := v.epoch.YearID
	if v.epoch.ID == "" {
		year, ok, err := catalog.YearOf(ctx, db, today)
		if err != nil || !ok {
			return nil, false, err
		}
		yearID = year.ID
	}
	if v.epochs, err = catalog.List(ctx, db, yearID); err != nil || len(v.epochs) == 0 {
		return nil, false, err
	}
	if v.epoch.ID == "" {
		v.epoch = defaultEpoch(v.epochs, today)
	}
	return v, true, nil
}

// ownGrid is the time grid a sheet opens with when none is asked for: the one that most of her released offerings of the epoch use (as in her
// week), else the default grid, and while nobody stands in that one the grid with the most students. "" is the default grid.
func (v *view) ownGrid(ctx context.Context, db catalog.DB, now time.Time, user string) (id string, err error) {
	err = db.QueryRow(ctx, `
		SELECT coalesce(coalesce(
		    (SELECT o.grid_id FROM module_offerings o JOIN module_offering_teachers t ON t.offering_id = o.offering_id JOIN time_grids g ON g.time_grid_id = o.grid_id
		     WHERE o.epoch_id = $1::uuid AND o.status = 'RELEASED' AND t.user_id = $2::uuid
		     GROUP BY g.time_grid_id, o.grid_id ORDER BY count(*) DESC, g.is_default DESC, g.name COLLATE "und-x-icu", g.time_grid_id LIMIT 1),
		    CASE WHEN NOT EXISTS (SELECT 1 FROM student_enrollments se JOIN time_grids g ON g.is_default
		                          WHERE se.active_period @> $3::date AND student_week_grid_id(se.student_id, $3::date) = g.time_grid_id) THEN
		        (SELECT x.grid_id FROM (SELECT student_week_grid_id(se.student_id, $3::date) AS grid_id FROM student_enrollments se WHERE se.active_period @> $3::date) x
		         JOIN time_grids g ON g.time_grid_id = x.grid_id
		         GROUP BY g.time_grid_id, x.grid_id ORDER BY count(*) DESC, g.name COLLATE "und-x-icu", g.time_grid_id LIMIT 1) END)::text, '')`,
		v.epoch.ID, user, dateText(v.refDay(now))).Scan(&id)
	return id, err
}

// pickGrid lists the time grids, takes the one asked for (else ownGrid) and reads its windows of the weekday.
func (v *view) pickGrid(ctx context.Context, db catalog.DB, now time.Time, gridID, user string) error {
	r := &reader{ctx: ctx, db: db}
	v.grids = rows(r, `SELECT time_grid_id::text, name, is_default FROM time_grids ORDER BY is_default DESC, name COLLATE "und-x-icu", time_grid_id`,
		func(row pgx.CollectableRow) (g grid, err error) { return g, row.Scan(&g.ID, &g.Name, &g.Default) })
	if r.err != nil {
		return r.err
	}
	if gridID == "" && len(v.grids) > 1 {
		var err error
		if gridID, err = v.ownGrid(ctx, db, now, user); err != nil {
			return err
		}
	}
	i := slices.IndexFunc(v.grids, func(g grid) bool { return gridID == "" && g.Default || g.ID == gridID })
	if i < 0 {
		return status.Error(codes.NotFound, "grid")
	}
	v.grid = v.grids[i]
	v.windows = rows(r, `
		SELECT time_window_id::text, position, to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI'), kind = 'FIXED', coalesce(label, ''), window_number(grid_id, weekday, position)
		FROM time_windows WHERE grid_id = $1::uuid AND weekday = $2 ORDER BY position`, func(row pgx.CollectableRow) (w window, err error) {
		return w, row.Scan(&w.ID, &w.Position, &w.Start, &w.End, &w.Fixed, &w.Label, &w.Number)
	}, v.grid.ID, v.weekday)
	return r.err
}

// refDay is the day whose enrolments, classes and grids decide who is on the sheet: the date, else today inside the epoch.
func (v *view) refDay(now time.Time) time.Time {
	if !v.date.IsZero() {
		return v.date
	}
	day := catalog.Day(now)
	if day.Before(v.epoch.First) {
		return v.epoch.First
	}
	if day.After(v.epoch.Last) {
		return v.epoch.Last
	}
	return day
}

// day is the date of the sheet as SQL takes it; nil for a weekday without a date, which shows the model week of the epoch.
func (v *view) day() *string {
	if v.date.IsZero() {
		return nil
	}
	d := dateText(v.date)
	return &d
}

// offerings are the released offerings of the weekday, on a date those that take place (offering_held), with the colours they show (REQ-CUST-ACAD-039).
func (v *view) offerings(ctx context.Context, db catalog.DB) ([]offering, error) {
	r := &reader{ctx: ctx, db: db}
	offerings := rows(r, `
		SELECT o.offering_id::text,
		       m.title || CASE WHEN coalesce(o.group_label, '') <> '' THEN ' · ' || o.group_label ELSE '' END,
		       o.grid_id::text, coalesce(o.first_window, 0), coalesce(o.last_window, 0), o.starts_at IS NOT NULL,
		       coalesce(to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), ''), coalesce(to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'), ''),
		       coalesce(s.colour, 0), coalesce(o.personal_for_student_id::text, '')
		FROM module_offerings o
		JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN subjects s ON s.subject_id = m.subject_id
		LEFT JOIN time_windows fw ON fw.grid_id = o.grid_id AND fw.weekday = o.weekday AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.grid_id = o.grid_id AND lw.weekday = o.weekday AND lw.position = o.last_window
		WHERE o.epoch_id = $1::uuid AND o.status = 'RELEASED' AND o.weekday = $2 AND ($3::date IS NULL OR offering_held(o.offering_id, $3::date))`,
		func(row pgx.CollectableRow) (o offering, err error) {
			return o, row.Scan(&o.ID, &o.Title, &o.Grid, &o.First, &o.Last, &o.Own, &o.Start, &o.End, &o.Subject, &o.Personal)
		}, v.epoch.ID, v.weekday, v.day())
	if r.err != nil {
		return nil, r.err
	}
	// The colour each offering shows for its Art (REQ-CUST-ACAD-039).
	protos := make([]*epochsv1.Offering, len(offerings))
	for i, o := range offerings {
		protos[i] = &epochsv1.Offering{Id: o.ID, Fields: &epochsv1.OfferingFields{}}
	}
	if r.err = kinds.Fill(ctx, db, protos...); r.err != nil {
		return nil, r.err
	}
	for i := range offerings {
		offerings[i].Art = protos[i].GetTypeColour()
	}
	return offerings, nil
}

// load reads the people of the sheet and what each holds in each window: the students of the grid with their confirmed
// enrolments, and the staff who teach an offering of the grid that weekday, by last name.
func (v *view) load(ctx context.Context, db catalog.DB, now time.Time) error {
	r := &reader{ctx: ctx, db: db}
	ref := dateText(v.refDay(now))
	students := rows(r, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, c.name
		FROM student_enrollments se
		JOIN students st ON st.student_id = se.student_id
		JOIN classes c ON c.class_id = se.class_id
		WHERE se.active_period @> $1::date AND student_week_grid_id(st.student_id, $1::date) = $2::uuid
		ORDER BY c.name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.student_id`,
		func(row pgx.CollectableRow) (p person, err error) {
			err = row.Scan(&p.ID, &p.Name, &p.Class)
			return p, err
		}, ref, v.grid.ID)
	offerings, err := v.offerings(ctx, db)
	if err != nil {
		return err
	}
	ids := make([]string, len(offerings))
	byID := map[string]offering{}
	for i, o := range offerings {
		ids[i], byID[o.ID] = o.ID, o
	}
	type enrolment struct {
		student, offering string
		trial             bool
	}
	scanEnrolment := func(row pgx.CollectableRow) (e enrolment, err error) {
		return e, row.Scan(&e.student, &e.offering, &e.trial)
	}
	var enrolled []enrolment
	if day := v.day(); day == nil {
		enrolled = rows(r, `
			SELECT pl.student_id::text, en.offering_id::text, en.trial
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			WHERE pl.epoch_id = $1::uuid AND en.status = 'CONFIRMED' AND en.offering_id = ANY($2::uuid[])`, scanEnrolment, v.epoch.ID, ids)
	} else {
		// On a date everybody has what student_lessons and teacher_lessons say: on a special day its offerings, never a self module here.
		enrolled = rows(r, `SELECT student_id::text, lesson_id::text, trial FROM student_lessons(NULL, $1::date, $1::date) WHERE kind <> 'SELF'`, scanEnrolment, *day)
		for _, o := range rows(r, `
			SELECT d.lesson_id::text, d.title, to_char(d.starts_at, 'HH24:MI'), to_char(d.ends_at, 'HH24:MI')
			FROM lesson_details(ARRAY(SELECT DISTINCT lesson_id FROM teacher_lessons(NULL, $1::date, $1::date) WHERE kind = 'SPECIAL')) d`,
			func(row pgx.CollectableRow) (o offering, err error) {
				o.Special = true
				return o, row.Scan(&o.ID, &o.Title, &o.Start, &o.End)
			}, *day) {
			ids, byID[o.ID] = append(ids, o.ID), o
		}
	}
	type teacher struct{ offering, id, name, last, first string }
	teachers := rows(r, `
		SELECT t.lesson_id::text, u.user_id::text, u.first_name || ' ' || u.last_name, u.last_name, u.first_name
		FROM (SELECT offering_id AS lesson_id, user_id FROM module_offering_teachers WHERE $2::date IS NULL AND offering_id = ANY($1::uuid[])
		      UNION ALL SELECT lesson_id, user_id FROM teacher_lessons(NULL, $2::date, $2::date) WHERE lesson_id = ANY($1::uuid[])) t JOIN users u ON u.user_id = t.user_id`,
		func(row pgx.CollectableRow) (t teacher, err error) {
			return t, row.Scan(&t.offering, &t.id, &t.name, &t.last, &t.first)
		}, ids, v.day())
	if r.err != nil {
		return r.err
	}

	add := func(p *person, o offering, trial bool) {
		at, times := placed(o, v.grid.ID, v.windows)
		c := cell{Title: o.Title, Trial: trial, Colour: o.colour()}
		if times {
			c.Times = o.Start + "–" + o.End
		}
		for _, i := range at {
			p.Cells[v.windows[i].ID] = append(p.Cells[v.windows[i].ID], c)
		}
	}
	// An offering of a special day has no grid: its teacher is on the sheet of every grid a child of hers has, and everywhere while it has no child.
	pos := map[string]int{}
	for i := range students {
		students[i].Cells = map[string][]cell{}
		pos[students[i].ID] = i
	}
	visits, hers := map[string]bool{}, map[string]bool{}
	for _, e := range enrolled {
		_, on := pos[e.student]
		visits[e.offering], hers[e.offering] = true, hers[e.offering] || on
	}
	// The staff first, by last name: whoever teaches an offering of the grid on this weekday.
	staff := map[string]*person{}
	var order []teacher
	for _, t := range teachers {
		if o := byID[t.offering]; !o.Special && o.Grid != v.grid.ID || o.Special && visits[o.ID] && !hers[o.ID] {
			continue
		}
		if staff[t.id] == nil {
			staff[t.id] = &person{ID: t.id, Name: t.name, Staff: true, Cells: map[string][]cell{}}
			order = append(order, t)
		}
		add(staff[t.id], byID[t.offering], false)
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := strings.ToLower(order[i].last), strings.ToLower(order[j].last)
		if a != b {
			return a < b
		}
		return strings.ToLower(order[i].first) < strings.ToLower(order[j].first)
	})
	for _, t := range order {
		v.people = append(v.people, *staff[t.id])
	}
	// Her offerings in the order of their first window, so a cell reads the same on every sheet.
	slices.SortStableFunc(enrolled, func(a, b enrolment) int { return strings.Compare(byID[a.offering].Title, byID[b.offering].Title) })
	for _, e := range enrolled {
		if i, ok := pos[e.student]; ok {
			add(&students[i], byID[e.offering], e.trial)
		}
	}
	v.people = append(v.people, students...)
	return nil
}

// marks are the windows a student is marked in on the date.
type marks map[string]map[string]bool

// marksOf reads the marks of the date.
func marksOf(ctx context.Context, db catalog.DB, day time.Time) (marks, error) {
	r := &reader{ctx: ctx, db: db}
	type pair struct{ student, window string }
	list := rows(r, `SELECT student_id::text, window_id::text FROM not_there_marks WHERE day = $1::date`,
		func(row pgx.CollectableRow) (p pair, err error) { return p, row.Scan(&p.student, &p.window) }, dateText(day))
	out := marks{}
	for _, p := range list {
		if out[p.student] == nil {
			out[p.student] = map[string]bool{}
		}
		out[p.student][p.window] = true
	}
	return out, r.err
}

// sheet is the data of the PDF: the people with their cells in the order of the windows, the marks of the date in place of the
// offerings.
func (v *view) sheet(m marks) printouts.SheetData {
	d := printouts.SheetData{Epoch: v.epoch.Number, Weekday: v.weekday, Date: v.date}
	if len(v.grids) > 1 {
		d.Grid = v.grid.Name
	}
	for _, w := range v.windows {
		d.Windows = append(d.Windows, printouts.SheetWindow{Number: w.Number, Start: w.Start, End: w.End, Fixed: w.Fixed, Label: w.Label})
	}
	for _, p := range v.people {
		row := printouts.SheetRow{Name: p.Name, Class: p.Class, Staff: p.Staff, Cells: make([][]printouts.SheetCell, len(v.windows))}
		for i, w := range v.windows {
			if m[p.ID][w.ID] && !p.Staff {
				row.Cells[i] = []printouts.SheetCell{{NotThere: true}}
				continue
			}
			for _, c := range p.Cells[w.ID] {
				row.Cells[i] = append(row.Cells[i], printouts.SheetCell{Title: c.Title, Times: c.Times, Trial: c.Trial, Colour: c.Colour})
			}
		}
		d.Rows = append(d.Rows, row)
	}
	return d
}
