package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// A deputy for a coach (slice 2D.19; REQ-CUST-GOV-030; UJ-17.S81, E59, E60, E61; ADR-27; DATA-MODEL *A coach's deputy*):
// the coach herself, the secretary or the school admin appoints a teacher as a coach's deputy for a first and a last day. From the first day
// to the end of the last day the deputy acts as the coach on the coach's coachees of the day, or on those it names (the SQL function
// acts_as_coach_of, checked against the day of the injected clock at every call, so the period starts and ends without a
// job). The coach keeps her rights. A coach has at most one deputy on a day. Appointing, changing and removing are
// audited and told to the deputy and the coach, to the school admins when the coach did it, and to the families where the appointment says so
// (issue #519), one notice per child.

// ErrTeacherLocked: the deputy's account is locked.
var ErrTeacherLocked = errors.New("people: the teacher's account is locked")

// DeputyOverlapError: the coach has a deputy already on one of the days; ID, Name, First and Last name it (empty when
// only the database's constraint found it, in a race).
type DeputyOverlapError struct {
	ID, Name    string
	First, Last time.Time
}

func (e *DeputyOverlapError) Error() string { return "people: the coach has a deputy on these days" }

// Deputy is a coach's deputy with her period (first and last day, as dates at midnight UTC).
type Deputy struct {
	ID          string
	CoachUserID string
	UserID      string
	Name        string
	First, Last time.Time
	// Selected: she stands in for the coachees of Students alone, not for every one.
	Selected bool
	Students []string
	// Tell: the families of these coachees are told and see who stands in (issue #519).
	Tell bool
	// Told are the coachees whose families know that somebody stands in on one of these days: they hear when nobody does any more, or not as long.
	Told []string
}

// covers reports whether the appointment holds for a coachee.
func (d *Deputy) covers(student string) bool {
	return !d.Selected || slices.Contains(d.Students, student)
}

// DeputyInput is what SetCoachDeputy takes: ID empty for a new deputy.
type DeputyInput struct {
	ID, CoachUserID, DeputyUserID string
	First, Last                   time.Time
	// Selected, Students and Tell are those of Deputy.
	Selected bool
	Students []string
	Tell     bool
	// untold are accounts that get no notice of the change: they read a larger one (HandOver).
	untold []string
}

// DeputyChange is the outcome of a change: the accounts whose facts changed (the deputies before and after and the
// coach), to whom the live event goes.
type DeputyChange struct {
	Deputy Deputy
	Users  []string
}

// toldSQL are the coachees of this coach whose families know of a deputy on one of the days of the appointment d, by whichever appointment they were told.
const toldSQL = `FROM coach_deputy_told t JOIN coach_deputies o ON o.deputy_id = t.deputy_id WHERE o.coach_user_id = d.coach_user_id AND daterange(t.first_day, t.last_day, '[]') && d.period
		             AND EXISTS (SELECT 1 FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = t.student_id AND e.active_period && d.period
		                         AND coalesce(e.coach_user_id, c.class_teacher_user_id) = d.coach_user_id) ORDER BY 1`

// deputySQL reads the columns of Deputy; a condition follows.
const deputySQL = `
		SELECT d.deputy_id::text, d.coach_user_id::text, d.deputy_user_id::text, u.first_name || ' ' || u.last_name,
		       lower(d.period), upper(d.period) - 1, d.selected,
		       ARRAY(SELECT s.student_id::text FROM coach_deputy_students s WHERE s.deputy_id = d.deputy_id ORDER BY s.student_id), d.tell_families,
		       ARRAY(SELECT DISTINCT t.student_id::text ` + toldSQL + `)
		FROM coach_deputies d JOIN users u ON u.user_id = d.deputy_user_id`

// ReadDeputies lists the deputies whose period has not ended on today, by coach and first day.
func ReadDeputies(ctx context.Context, db Querier, today time.Time) ([]Deputy, error) {
	rows, err := db.Query(ctx, deputySQL+`
		WHERE upper(d.period) > $1::date
		ORDER BY d.coach_user_id, lower(d.period)`, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: listing the deputies: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Deputy])
	if err != nil {
		return nil, fmt.Errorf("people: listing the deputies: %w", err)
	}
	return out, nil
}

// periodText is how a period is stored in a notice and the audit trail: "2026-11-02|2026-11-13".
func periodText(first, last time.Time) string {
	return first.Format(time.DateOnly) + "|" + last.Format(time.DateOnly)
}

// SetCoachDeputy appoints a deputy for a coach, or changes the one with in.ID. ErrInvalid "coach" for an unknown coach,
// "deputy_invalid" for the coach herself or someone without the teacher role, "period" for a last day before the first
// or before today; ErrTeacherLocked for a locked deputy; *DeputyOverlapError when the coach has another deputy on one of
// the days; ErrNotFound for an unknown or ended deputy to change.
func SetCoachDeputy(ctx context.Context, db TxDB, now, today time.Time, actor Actor, in DeputyInput, batch *notify.Batch) (DeputyChange, error) {
	if in.ID != "" && !isUUID(in.ID) {
		return DeputyChange{}, ErrNotFound
	}
	if in.ID != "" {
		// The coach of a period never changes: her account can be locked before the period's row.
		err := db.QueryRow(ctx, `SELECT coach_user_id::text FROM coach_deputies WHERE deputy_id = $1::uuid`, in.ID).Scan(&in.CoachUserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return DeputyChange{}, ErrNotFound
		}
		if err != nil {
			return DeputyChange{}, fmt.Errorf("people: reading the deputy: %w", err)
		}
	}
	if !isUUID(in.CoachUserID) {
		return DeputyChange{}, invalid("coach")
	}
	// The two accounts before the period: neither of them loses the role or leaves while she is appointed.
	if err := holdAccounts(ctx, db, in.CoachUserID, in.DeputyUserID); err != nil {
		return DeputyChange{}, err
	}
	var old *Deputy
	if in.ID != "" {
		d, err := lockDeputy(ctx, db, today, in.ID)
		if err != nil {
			return DeputyChange{}, err
		}
		old = &d
	}
	var coachName string
	err := db.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0`,
		in.CoachUserID, int32(authz.RoleTeacher)).Scan(&coachName)
	if errors.Is(err, pgx.ErrNoRows) {
		return DeputyChange{}, invalid("coach")
	}
	if err != nil {
		return DeputyChange{}, fmt.Errorf("people: reading the coach: %w", err)
	}
	if !isUUID(in.DeputyUserID) || in.DeputyUserID == in.CoachUserID {
		return DeputyChange{}, invalid("deputy_invalid")
	}
	var name, state string
	var roles int32
	err = db.QueryRow(ctx, `SELECT first_name || ' ' || last_name, status, roles FROM users WHERE user_id = $1::uuid`, in.DeputyUserID).
		Scan(&name, &state, &roles)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && authz.Role(roles)&authz.RoleTeacher == 0) {
		return DeputyChange{}, invalid("deputy_invalid")
	}
	if err != nil {
		return DeputyChange{}, fmt.Errorf("people: reading the deputy: %w", err)
	}
	if state == "LOCKED" {
		return DeputyChange{}, ErrTeacherLocked
	}
	if in.Last.Before(in.First) || in.Last.Before(today) {
		return DeputyChange{}, invalid("period")
	}
	// A change may not move the first day into the past; a period that has started keeps its first day.
	if old != nil && in.First.Before(today) && (!in.First.Equal(old.First) || old.First.After(today)) {
		return DeputyChange{}, invalid("period")
	}
	// The same deputy on a period that has started keeps its first day: a later one would take the days that have passed away.
	if old != nil && old.First.Before(today) && old.UserID == in.DeputyUserID && !in.First.Equal(old.First) {
		return DeputyChange{}, invalid("period")
	}
	// One change per coach at a time, so the overlap is found here and named.
	if _, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('coach_deputy:' || $1))`, in.CoachUserID); err != nil {
		return DeputyChange{}, err
	}
	// Another person on a period that has started takes over on the first day entered, at the earliest today: the days
	// before stay the old deputy's.
	started := old != nil && old.First.Before(today)
	first := in.First
	if started && old.UserID != in.DeputyUserID && first.Before(today) {
		first = today
	}
	var other DeputyOverlapError
	err = db.QueryRow(ctx, `
		SELECT d.deputy_id::text, u.first_name || ' ' || u.last_name, lower(d.period), upper(d.period) - 1
		FROM coach_deputies d JOIN users u ON u.user_id = d.deputy_user_id
		WHERE d.coach_user_id = $1::uuid AND d.period && daterange($2::date, $3::date, '[]') AND d.deputy_id::text <> $4
		ORDER BY lower(d.period) LIMIT 1`, in.CoachUserID, first.Format(time.DateOnly), in.Last.Format(time.DateOnly), in.ID).
		Scan(&other.ID, &other.Name, &other.First, &other.Last)
	if err == nil {
		return DeputyChange{}, &other
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return DeputyChange{}, fmt.Errorf("people: reading the deputies: %w", err)
	}
	known, err := toldOf(ctx, db, today, in.CoachUserID)
	if err != nil {
		return DeputyChange{}, err
	}
	d := Deputy{ID: in.ID, CoachUserID: in.CoachUserID, UserID: in.DeputyUserID, Name: name, First: first, Last: in.Last, Selected: in.Selected, Tell: in.Tell}
	if d.Selected {
		mine, err := OwnCoachees(ctx, db, coacheesDay(today, d.First), d.CoachUserID)
		if err != nil {
			return DeputyChange{}, err
		}
		d.Students = slices.Clone(in.Students)
		slices.Sort(d.Students)
		d.Students = slices.Compact(d.Students)
		// Whoever left the coach since the appointment was entered goes out of it without a question.
		if old != nil {
			d.Students = slices.DeleteFunc(d.Students, func(id string) bool { return slices.Contains(old.Students, id) && !slices.Contains(mine, id) })
		}
		if len(d.Students) == 0 || slices.ContainsFunc(d.Students, func(id string) bool { return !slices.Contains(mine, id) }) {
			return DeputyChange{}, invalid("student_ids")
		}
	}
	sameDays := old != nil && old.UserID == d.UserID && old.First.Equal(d.First) && old.Last.Equal(d.Last)
	if sameDays && old.Selected == d.Selected && slices.Equal(old.Students, d.Students) && old.Tell == d.Tell {
		return DeputyChange{Deputy: d}, nil
	}
	if started && old.UserID != d.UserID {
		// The days before the switch keep their deputy (what she decided stays hers): her period ends the day before the new
		// deputy's first day, and the new deputy gets a period of her own.
		if _, err := db.Exec(ctx, `UPDATE coach_deputies SET period = daterange(lower(period), least(upper(period), $2::date), '[)') WHERE deputy_id = $1::uuid`,
			old.ID, first.Format(time.DateOnly)); err != nil {
			return DeputyChange{}, fmt.Errorf("people: ending the deputy: %w", err)
		}
		d.ID = ""
	}
	if d.ID == "" {
		err = db.QueryRow(ctx, `
			INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_by, set_at, selected, tell_families)
			VALUES ($1::uuid, $2::uuid, daterange($3::date, $4::date, '[]'), NULLIF($5, '')::uuid, $6, $7, $8)
			RETURNING deputy_id::text`, d.CoachUserID, d.UserID, d.First.Format(time.DateOnly), d.Last.Format(time.DateOnly), actor.UserID, now, d.Selected, d.Tell).Scan(&d.ID)
	} else {
		// The same deputy (a started period keeps its first day, so the days that have passed stay covered), or a period
		// that has not started.
		_, err = db.Exec(ctx, `
			UPDATE coach_deputies SET deputy_user_id = $2::uuid, period = daterange($3::date, $4::date, '[]'),
			       set_by = NULLIF($5, '')::uuid, set_at = $6, selected = $7, tell_families = $8
			WHERE deputy_id = $1::uuid`, d.ID, d.UserID, d.First.Format(time.DateOnly), d.Last.Format(time.DateOnly), actor.UserID, now, d.Selected, d.Tell)
	}
	if pgErr := (*pgconn.PgError)(nil); errors.As(err, &pgErr) && pgErr.Code == "23P01" {
		return DeputyChange{}, &DeputyOverlapError{}
	}
	if err != nil {
		return DeputyChange{}, fmt.Errorf("people: writing the deputy: %w", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM coach_deputy_students WHERE deputy_id = $1::uuid`, d.ID); err != nil {
		return DeputyChange{}, fmt.Errorf("people: writing the coachees of the deputy: %w", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO coach_deputy_students (deputy_id, student_id) SELECT $1::uuid, unnest($2::uuid[])`, d.ID, d.Students); err != nil {
		return DeputyChange{}, fmt.Errorf("people: writing the coachees of the deputy: %w", err)
	}
	before := ""
	if old != nil {
		before = old.audited()
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.CoachDeputySet,
		SubjectKind: audit.KindStaff, SubjectID: d.CoachUserID, RelatedID: d.UserID, Field: "deputy",
		Before: before, After: d.audited()}); err != nil {
		return DeputyChange{}, err
	}
	params := notify.Params{Subject: d.Name, Message: coachName, After: periodText(d.First, d.Last)}
	staff := []string{d.UserID, d.CoachUserID}
	if old != nil && old.UserID != d.UserID {
		// Another deputy: the old one is told that hers ended, or (a later switch on a started period) her new last day;
		// everyone else learns of the new one.
		ended := notify.Params{Subject: old.Name, Message: coachName}
		unchanged := false
		if started && first.After(today) {
			if newLast := first.AddDate(0, 0, -1); newLast.Before(old.Last) {
				ended.Before, ended.After = periodText(old.First, old.Last), periodText(old.First, newLast)
			} else {
				// The new deputy starts after the old one's last day: her days do not change, so she is told nothing.
				unchanged = true
			}
		}
		if !unchanged {
			if err := tellDeputy(ctx, db, batch, without([]string{old.UserID}, in.untold...), nil, ended); err != nil {
				return DeputyChange{}, err
			}
		}
	} else if old != nil && !sameDays {
		params.Before = periodText(old.First, old.Last)
	}
	params.From = d.coachees()
	admins, err := adminsFor(ctx, db, now, actor, d.CoachUserID)
	if err != nil {
		return DeputyChange{}, err
	}
	if err := tellDeputy(ctx, db, batch, without(staff, in.untold...), admins, params); err != nil {
		return DeputyChange{}, err
	}
	if err := tellDeputyFamilies(ctx, db, today, batch, coachName, known, d, d.Tell); err != nil {
		return DeputyChange{}, err
	}
	users := []string{d.UserID, d.CoachUserID}
	if old != nil && old.UserID != d.UserID {
		users = append(users, old.UserID)
	}
	return DeputyChange{Deputy: d, Users: users}, nil
}

// RemoveCoachDeputy removes a deputy whose period has not ended (one that has started ends yesterday); ErrNotFound for an
// unknown or ended one.
func RemoveCoachDeputy(ctx context.Context, db TxDB, now, today time.Time, actor Actor, id string, batch *notify.Batch) (DeputyChange, error) {
	return removeDeputy(ctx, db, now, today, actor, id, batch)
}

// removeDeputy is RemoveCoachDeputy without a notice for the accounts of not.
func removeDeputy(ctx context.Context, db TxDB, now, today time.Time, actor Actor, id string, batch *notify.Batch, not ...string) (DeputyChange, error) {
	if !isUUID(id) {
		return DeputyChange{}, ErrNotFound
	}
	// The two accounts before the period, as in SetCoachDeputy and in a handover.
	var coach, deputy string
	err := db.QueryRow(ctx, `SELECT coach_user_id::text, deputy_user_id::text FROM coach_deputies WHERE deputy_id = $1::uuid`, id).Scan(&coach, &deputy)
	if errors.Is(err, pgx.ErrNoRows) {
		return DeputyChange{}, ErrNotFound
	}
	if err != nil {
		return DeputyChange{}, fmt.Errorf("people: reading the deputy: %w", err)
	}
	if err := holdAccounts(ctx, db, coach, deputy); err != nil {
		return DeputyChange{}, err
	}
	d, err := lockDeputy(ctx, db, today, id)
	if err != nil {
		return DeputyChange{}, err
	}
	var coachName string
	if err := db.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, d.CoachUserID).Scan(&coachName); err != nil {
		return DeputyChange{}, fmt.Errorf("people: reading the coach: %w", err)
	}
	// One change per coach at a time, as in SetCoachDeputy.
	if _, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('coach_deputy:' || $1))`, d.CoachUserID); err != nil {
		return DeputyChange{}, err
	}
	known, err := toldOf(ctx, db, today, d.CoachUserID)
	if err != nil {
		return DeputyChange{}, err
	}
	// A period that has started ends yesterday, so what the deputy did stays hers; one that has not started goes.
	sql := `DELETE FROM coach_deputies WHERE deputy_id = $1::uuid AND $2::date IS NOT NULL`
	if d.First.Before(today) {
		sql = `UPDATE coach_deputies SET period = daterange(lower(period), $2::date, '[)') WHERE deputy_id = $1::uuid`
	}
	if _, err := db.Exec(ctx, sql, id, today.Format(time.DateOnly)); err != nil {
		return DeputyChange{}, fmt.Errorf("people: removing the deputy: %w", err)
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.CoachDeputySet,
		SubjectKind: audit.KindStaff, SubjectID: d.CoachUserID, RelatedID: d.UserID, Field: "deputy",
		Before: d.audited()}); err != nil {
		return DeputyChange{}, err
	}
	admins, err := adminsFor(ctx, db, now, actor, d.CoachUserID)
	if err != nil {
		return DeputyChange{}, err
	}
	if err := tellDeputy(ctx, db, batch, without([]string{d.UserID, d.CoachUserID}, not...), admins, notify.Params{Subject: d.Name, Message: coachName}); err != nil {
		return DeputyChange{}, err
	}
	if err := tellDeputyFamilies(ctx, db, today, batch, coachName, known, d, false); err != nil {
		return DeputyChange{}, err
	}
	return DeputyChange{Deputy: d, Users: []string{d.UserID, d.CoachUserID}}, nil
}

// endDeputies ends every period of a person who is no teacher any more, as the coach and as the deputy, from today on: one
// that stays would let nobody act, or somebody who may not. The other one of each two and the coachees' families are told.
func endDeputies(ctx context.Context, db TxDB, now, today time.Time, actor Actor, userID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT deputy_id::text FROM coach_deputies WHERE $1::uuid IN (coach_user_id, deputy_user_id) AND upper(period) > $2::date ORDER BY deputy_id`,
		userID, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the deputies: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("people: reading the deputies: %w", err)
	}
	var users []string
	batch := notify.NewBatch(actor.UserID, now)
	for _, id := range ids {
		c, err := removeDeputy(ctx, db, now, today, actor, id, batch, userID)
		if err != nil {
			return nil, err
		}
		users = append(users, c.Users...)
	}
	return users, batch.Close(ctx, db)
}

// DeputyFor is the account of whoever stands in for the coach at a student on the day, "" for nobody: a coach has at most one deputy on a day, for all
// of her coachees or for single ones.
func DeputyFor(ctx context.Context, db Querier, day time.Time, coach, student string) (string, error) {
	rows, err := db.Query(ctx, `SELECT coalesce(coach_deputy_for(NULLIF($1, '')::uuid, $2::uuid, $3::date)::text, '')`, coach, student, day.Format(time.DateOnly))
	if err != nil {
		return "", fmt.Errorf("people: reading the coach's deputy: %w", err)
	}
	id, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("people: reading the coach's deputy: %w", err)
	}
	return id, nil
}

// StandIns are the coaches a user stands in for on a day, each with the appointment.
type StandIns map[string]Deputy

// Covers reports whether she stands in for the coach at the student.
func (s StandIns) Covers(coach, student string) bool {
	d, ok := s[coach]
	return ok && d.covers(student)
}

// StandsInFor reads whom a user stands in for on the day. It is no right by itself: a right asks CoachRelations, which leaves out a child a pickup
// restriction keeps from her.
func StandsInFor(ctx context.Context, db Querier, day time.Time, userID string) (StandIns, error) {
	rows, err := db.Query(ctx, deputySQL+` WHERE d.deputy_user_id = $1::uuid AND d.period @> $2::date`, userID, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading whom she stands in for: %w", err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Deputy])
	if err != nil {
		return nil, fmt.Errorf("people: reading whom she stands in for: %w", err)
	}
	out := StandIns{}
	for _, d := range list {
		out[d.CoachUserID] = d
	}
	return out, nil
}

// lockDeputy reads and locks a deputy whose period has not ended.
func lockDeputy(ctx context.Context, db TxDB, today time.Time, id string) (Deputy, error) {
	rows, err := db.Query(ctx, deputySQL+` WHERE d.deputy_id = $1::uuid AND upper(d.period) > $2::date FOR UPDATE OF d`, id, today.Format(time.DateOnly))
	if err != nil {
		return Deputy{}, fmt.Errorf("people: reading the deputy: %w", err)
	}
	d, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Deputy])
	if errors.Is(err, pgx.ErrNoRows) {
		return Deputy{}, ErrNotFound
	}
	if err != nil {
		return Deputy{}, fmt.Errorf("people: reading the deputy: %w", err)
	}
	return d, nil
}

// audited is how the audit trail names an appointment: "Petra Lang · 2026-11-02|2026-11-13" for all coachees with the families told; else the number of
// single coachees and "told" follow, "…|3|told", "…||".
func (d *Deputy) audited() string {
	text := d.Name + " · " + periodText(d.First, d.Last)
	if !d.Selected && d.Tell {
		return text
	}
	told := ""
	if d.Tell {
		told = "told"
	}
	return text + "|" + d.coachees() + "|" + told
}

// coachees is the number of the single coachees, "" for all of them.
func (d *Deputy) coachees() string {
	if !d.Selected {
		return ""
	}
	return strconv.Itoa(len(d.Students))
}

// adminsFor are the school admins who hear of an appointment: every active one when the coach entered it herself, else nobody, because the office did it.
func adminsFor(ctx context.Context, db TxDB, now time.Time, actor Actor, coach string) ([]string, error) {
	if actor.UserID != coach {
		return nil, nil
	}
	rows, err := db.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' AND user_id::text <> $3 ORDER BY user_id`,
		int32(authz.RoleSchoolAdmin), now, actor.UserID)
	if err != nil {
		return nil, fmt.Errorf("people: reading the school admins: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("people: reading the school admins: %w", err)
	}
	return ids, nil
}

// coacheesDay is the day whose coachees a deputy's notice goes to: her first day, or today once the period has started
// (the deputy acts on the coach's coachees of each day; a coach change before the first day is told by its own notice).
func coacheesDay(today, first time.Time) time.Time {
	if first.After(today) {
		return first
	}
	return today
}

// tellDeputy writes the notice to the deputy and the coach, and to the school admins named, each about her own account and once.
func tellDeputy(ctx context.Context, db TxDB, batch *notify.Batch, staff, admins []string, p notify.Params) error {
	for _, id := range append(slices.Clone(staff), without(admins, staff...)...) {
		kind := notify.KindCoachDeputy
		if !slices.Contains(staff, id) {
			kind = notify.KindCoachDeputyOffice
		}
		if _, err := batch.Add(ctx, db, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: id, Params: p}, id); err != nil {
			return err
		}
	}
	return nil
}

// told is what the family of a coachee was told: who stands in from which day to which. It stands at the appointment that was told, also when that one was
// shortened since and somebody else goes on without a word to the families.
type told struct {
	DeputyID, StudentID, UserID, Name string
	First, Last                       time.Time
}

// toldOf reads what the families of the coachees of a coach know about today and the days to come. It is read before an appointment changes.
func toldOf(ctx context.Context, db Querier, today time.Time, coach string) ([]told, error) {
	rows, err := db.Query(ctx, `
		SELECT t.deputy_id::text, t.student_id::text, t.told_user_id::text, u.first_name || ' ' || u.last_name, t.first_day, t.last_day
		FROM coach_deputy_told t JOIN coach_deputies d USING (deputy_id) JOIN users u ON u.user_id = t.told_user_id
		WHERE d.coach_user_id = $1::uuid AND t.last_day >= $2::date ORDER BY t.student_id, t.first_day`, coach, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading who knows of a deputy: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[told])
	if err != nil {
		return nil, fmt.Errorf("people: reading who knows of a deputy: %w", err)
	}
	return out, nil
}

// tellDeputyFamilies tells the family of a coachee (herself with a login and her guardians with custody or academic view) what she does not know yet after an
// appointment was entered, changed or ended: who stands in, when changed is told to families (tell) and covers the child; else what no longer is as she
// was told. That is the end only when nobody stands in for the child any more (or that the deputy does not come, before her first day), and the new days when the one she knows of stands in for a shorter time and
// nobody goes on after her. While somebody else goes on, the family hears nothing. known is toldOf from before the change.
func tellDeputyFamilies(ctx context.Context, db TxDB, today time.Time, batch *notify.Batch, coachName string, known []told, changed Deputy, tell bool) error {
	if !tell && len(known) == 0 {
		return nil
	}
	rows, err := db.Query(ctx, deputySQL+` WHERE d.coach_user_id = $1::uuid AND upper(d.period) > $2::date ORDER BY d.period`, changed.CoachUserID, today.Format(time.DateOnly))
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	now, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Deputy])
	if err != nil {
		return fmt.Errorf("people: reading the deputies: %w", err)
	}
	day := coacheesDay(today, changed.First)
	mine, err := OwnCoachees(ctx, db, day, changed.CoachUserID)
	if err != nil {
		return err
	}
	of := map[string][]told{}
	for _, k := range known {
		of[k.StudentID] = append(of[k.StudentID], k)
	}
	if !tell {
		mine = slices.DeleteFunc(mine, func(id string) bool { return len(of[id]) == 0 })
	}
	for _, id := range mine {
		var keep []told
		var say []notify.Params
		if tell && changed.covers(id) {
			p := notify.Params{Subject: changed.Name, Message: coachName, After: periodText(changed.First, changed.Last)}
			for _, k := range of[id] {
				if k.UserID == changed.UserID && (k.DeputyID == changed.ID || !k.First.After(changed.Last) && !k.Last.Before(changed.First)) {
					p.Before = periodText(k.First, k.Last)
				}
			}
			if p.Before != p.After {
				say = append(say, p)
			}
			keep = append(keep, told{DeputyID: changed.ID, StudentID: id, UserID: changed.UserID, Name: changed.Name, First: changed.First, Last: changed.Last})
			// The new word takes the place of what she knew of these days: what is left is the time before, and nothing when that is over.
			for i := range of[id] {
				if k := &of[id][i]; k.First.Before(changed.First) && !k.Last.Before(changed.First) {
					k.Last = changed.First.AddDate(0, 0, -1)
				}
			}
			of[id] = slices.DeleteFunc(of[id], func(k told) bool {
				return k.DeputyID == changed.ID || k.Last.Before(today) || !k.First.Before(changed.First) && !k.First.After(changed.Last)
			})
		}
		for _, k := range of[id] {
			left, still, over := k.left(now, today)
			if over {
				p := notify.Params{Subject: k.Name, Message: coachName}
				if k.First.After(today) { // she never began, and who is responsible today stays
					p.Before = periodText(k.First, k.Last)
				}
				say = append(say, p)
				continue
			}
			if !still {
				say = append(say, notify.Params{Subject: k.Name, Message: coachName, Before: periodText(k.First, k.Last), After: periodText(left.First, left.Last)})
			}
			keep = append(keep, left)
		}
		if err := keepTold(ctx, db, today, changed.CoachUserID, id, keep); err != nil {
			return err
		}
		if len(say) == 0 {
			continue
		}
		family, _, err := familyOf(ctx, db, day, id)
		if err != nil {
			return err
		}
		var user string
		if err := db.QueryRow(ctx, `SELECT coalesce(user_id::text, '') FROM students WHERE student_id = $1::uuid`, id).Scan(&user); err != nil {
			return fmt.Errorf("people: reading the student: %w", err)
		}
		recipients := slices.DeleteFunc(append([]string{user}, family...), func(u string) bool { return u == "" })
		for _, p := range say {
			if _, err := batch.Add(ctx, db, notify.Notice{Kind: notify.KindCoachDeputyFamily, SubjectKind: notify.SubjectStudent, SubjectID: id, Params: p}, recipients...); err != nil {
				return err
			}
		}
	}
	return nil
}

// left is what holds of it with the appointments of now, in the order of their days: still while the child has somebody on every day she was told of, or
// while somebody else than she was told of goes on; over when nobody stands in any more; else the shorter time of the one she knows.
func (k told) left(now []Deputy, today time.Time) (left told, still, over bool) {
	from := k.First
	if from.Before(today) {
		from = today
	}
	var first, last time.Time // the days without a gap from the first one on that somebody stands in
	who := ""
	for _, d := range now {
		if !d.covers(k.StudentID) || d.Last.Before(from) || d.First.After(k.Last) {
			continue
		}
		if who == "" {
			first, last, who, k.DeputyID = d.First, d.Last, d.UserID, d.ID
		} else if d.First.Equal(last.AddDate(0, 0, 1)) {
			last = d.Last
		}
	}
	switch late := first.After(from); {
	case who == "" || late && who != k.UserID && !k.First.After(today):
		return k, false, true
	case who != k.UserID || !late && !last.Before(k.Last):
		return k, true, false
	case late:
		k.First = first
	}
	if last.Before(k.Last) {
		k.Last = last
	}
	return k, false, false
}

// keepTold writes down what the family of a coachee of the coach knows from now on.
func keepTold(ctx context.Context, db TxDB, today time.Time, coach, student string, keep []told) error {
	if _, err := db.Exec(ctx, `DELETE FROM coach_deputy_told t USING coach_deputies d WHERE d.deputy_id = t.deputy_id AND d.coach_user_id = $1::uuid AND t.student_id = $2::uuid AND t.last_day >= $3::date`,
		coach, student, today.Format(time.DateOnly)); err != nil {
		return fmt.Errorf("people: writing who knows of the deputy: %w", err)
	}
	for _, k := range keep {
		if _, err := db.Exec(ctx, `
			INSERT INTO coach_deputy_told (deputy_id, student_id, told_user_id, first_day, last_day) VALUES ($1::uuid, $2::uuid, $3::uuid, $4::date, $5::date)
			ON CONFLICT (deputy_id, student_id, first_day) DO UPDATE SET told_user_id = excluded.told_user_id, last_day = excluded.last_day`,
			k.DeputyID, student, k.UserID, k.First.Format(time.DateOnly), k.Last.Format(time.DateOnly)); err != nil {
			return fmt.Errorf("people: writing who knows of the deputy: %w", err)
		}
	}
	return nil
}
