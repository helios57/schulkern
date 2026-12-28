// Package duty answers the two questions of REQ-CUST-GOV-004 that every emergency asks: who is on duty and who is at school today (slice 6A.1;
// AUTH-AND-SECURITY §3, *Facts of the safety features*). On duty is, on a school day, every teacher and every substitute in her window, without a
// look at a timetable. At school today is, on a school day, every enrolled student who is not reported absent for the whole day. Absences and
// substitutions belong to features that can be off, so they are asked through interfaces: without a source nobody is absent and nobody stands
// in for anyone.
package duty

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Absences knows who is reported absent for the whole of a day.
type Absences interface {
	AbsentAllDay(ctx context.Context, db Querier, day time.Time) (studentIDs []string, err error)
}

// Substitutions knows for whom somebody stands in at an instant: the students of the class teachers and coaches she replaces.
type Substitutions interface {
	StandsInFor(ctx context.Context, db Querier, at time.Time, userID string) (studentIDs []string, err error)
}

// Lessons knows for which children somebody stands in on a day in one lesson alone, an offering or a coaching (REQ-CUST-GOV-102). She replaces nobody who is
// responsible for them, so it opens what belongs to the lesson and nothing else: no health data, no contact persons, no files. Whoever takes over a class
// for some days is a matter of Substitutions.
type Lessons interface {
	StandsInLesson(ctx context.Context, db Querier, day time.Time, userID string) (studentIDs []string, err error)
}

// Teaching knows whom somebody teaches on a day: the students of her lessons, whatever their class.
type Teaching interface {
	Teaches(ctx context.Context, db Querier, day time.Time, userID, studentID string) (bool, error)
	// Taught are all of them at once, by ID, each with how she came to be taught.
	Taught(ctx context.Context, db Querier, day time.Time, userID string) (map[string]Taught, error)
}

// Taught is how somebody came to teach a student: the first day of it, and the member of the staff who entered the student into the lesson, ""
// when the student or her family did. Of several lessons it is one the teacher did not enter her into herself, if there is one.
type Taught struct {
	Since     time.Time
	EnteredBy string
}

// Hooks are the sources of the enabled features, set once at start (feature.Registrar) and read-only afterwards. The zero value and nil know
// nothing.
type Hooks struct {
	Absences      Absences
	Substitutions Substitutions
	Lessons       Lessons
	Teaching      Teaching
}

// DayOf is the school's date in Zurich of an instant.
func DayOf(at time.Time) time.Time {
	at = at.In(clock.Zurich)
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
}

// SchoolDays are the days with school from one day to another, both included; until zero: to the end of the last school year there is. A school day
// is a Monday to Friday in a school year that is no holiday.
func SchoolDays(ctx context.Context, db Querier, from, until time.Time) ([]time.Time, error) {
	last := "9999-12-31"
	if !until.IsZero() {
		last = until.Format(time.DateOnly)
	}
	rows, err := db.Query(ctx, `
		SELECT d::date FROM released_years y, generate_series(greatest(lower(y.period), $1::date), least(upper(y.period) - 1, $2::date), interval '1 day') d
		WHERE extract(isodow FROM d) < 6 AND NOT EXISTS (SELECT 1 FROM school_holidays h WHERE d::date BETWEEN h.first_day AND h.last_day) ORDER BY 1`,
		from.Format(time.DateOnly), last)
	if err != nil {
		return nil, fmt.Errorf("duty: reading the calendar: %w", err)
	}
	days, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return nil, fmt.Errorf("duty: reading the calendar: %w", err)
	}
	return days, nil
}

// SchoolDay reports whether the day is one.
func SchoolDay(ctx context.Context, db Querier, day time.Time) (bool, error) {
	days, err := SchoolDays(ctx, db, day, day)
	return len(days) > 0, err
}

// StandsInFor returns the students of those the person stands in for now, without those a pickup restriction keeps from her: nothing that is allowed because
// of a child tells her where that child is, whatever the call. (people.KeptBack alone does not hold in a call that judges everybody, authz.JudgesEverybody.)
func (h *Hooks) StandsInFor(ctx context.Context, db Querier, at time.Time, userID string) ([]string, error) {
	if h == nil || h.Substitutions == nil {
		return nil, nil
	}
	whom, err := h.Substitutions.StandsInFor(ctx, db, at, userID)
	if err != nil {
		return nil, err
	}
	return withoutKept(ctx, db, DayOf(at), userID, whom)
}

// StandsInLesson returns the children of the lessons in which the person stands in on the day, as StandsInFor without those kept from her.
func (h *Hooks) StandsInLesson(ctx context.Context, db Querier, day time.Time, userID string) ([]string, error) {
	if h == nil || h.Lessons == nil {
		return nil, nil
	}
	whom, err := h.Lessons.StandsInLesson(ctx, db, day, userID)
	if err != nil {
		return nil, err
	}
	return withoutKept(ctx, db, day, userID, whom)
}

// withoutKept leaves out the children whom a pickup restriction keeps from the person, on the day or later.
func withoutKept(ctx context.Context, db Querier, day time.Time, userID string, whom []string) ([]string, error) {
	if len(whom) == 0 || userID == "" {
		return whom, nil
	}
	rows, err := db.Query(ctx, `SELECT x::text FROM unnest($1::uuid[]) x WHERE pickup_restricted(x, $2::uuid, daterange($3::date, NULL))`, whom, userID, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("duty: reading who is kept from a substitute: %w", err)
	}
	kept, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("duty: reading who is kept from a substitute: %w", err)
	}
	kept = append(kept, people.KeptBack(ctx)...)
	return slices.DeleteFunc(slices.Clone(whom), func(id string) bool { return slices.Contains(kept, id) }), nil
}

// Teaches reports whether the person teaches the student on the day.
func (h *Hooks) Teaches(ctx context.Context, db Querier, day time.Time, userID, studentID string) (bool, error) {
	if h == nil || h.Teaching == nil {
		return false, nil
	}
	return h.Teaching.Teaches(ctx, db, day, userID, studentID)
}

// Taught returns whom the person teaches on the day.
func (h *Hooks) Taught(ctx context.Context, db Querier, day time.Time, userID string) (map[string]Taught, error) {
	if h == nil || h.Teaching == nil {
		return nil, nil
	}
	return h.Teaching.Taught(ctx, db, day, userID)
}

// OnDuty reports whether the person is on duty now: a teacher on a school day, or a substitute in her window.
func (h *Hooks) OnDuty(ctx context.Context, db Querier, at time.Time, s authz.Subject) (bool, error) {
	ok, err := SchoolDay(ctx, db, DayOf(at))
	if err != nil || !ok || s.UserID == "" {
		return false, err
	}
	if s.Roles.Has(authz.RoleTeacher) {
		return true, nil
	}
	whom, err := h.StandsInFor(ctx, db, at, s.UserID)
	return len(whom) > 0, err
}

// AtSchool returns the students who are at school on the day, by ID; nobody on a day without school.
func (h *Hooks) AtSchool(ctx context.Context, db Querier, day time.Time) ([]string, error) {
	ok, err := SchoolDay(ctx, db, day)
	if err != nil || !ok {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT student_id::text FROM student_enrollments WHERE active_period @> $1::date ORDER BY student_id`, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("duty: reading the students: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("duty: reading the students: %w", err)
	}
	if h == nil || h.Absences == nil {
		return ids, nil
	}
	absent, err := h.Absences.AbsentAllDay(ctx, db, day)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(absent, id) }), nil
}
