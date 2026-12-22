package catalog_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// The coach in a student's circle is the one of the enrolment active today, not of a later one.
func TestCircleOf_coachOfTodaysEnrolment(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	now := at(2026, time.October, 6, 9, 0)
	var student, coach, other string
	if err := s.pool.QueryRow(ctx, `
		SELECT se.student_id::text, coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se
		JOIN classes c USING (class_id) WHERE se.active_period @> $1::date AND coalesce(se.coach_user_id, c.class_teacher_user_id) IS NOT NULL
		ORDER BY se.student_id LIMIT 1`, now.Format(time.DateOnly)).Scan(&student, &coach); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), coach).Scan(&other); err != nil {
		t.Fatal(err)
	}
	// A later enrolment (the next school year) with another coach starts on 2030-01-01.
	if _, err := s.pool.Exec(ctx, `
		UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2030-01-01') WHERE student_id = $1::uuid AND active_period @> $2::date`,
		student, now.Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
		SELECT student_id, daterange('2030-01-01', NULL), grade, class_id, $2::uuid FROM student_enrollments
		WHERE student_id = $1::uuid AND upper(active_period) = '2030-01-01'`, student, other); err != nil {
		t.Fatal(err)
	}
	got, err := catalog.CircleOf(ctx, s.pool, now, student)
	if err != nil || !slices.Contains(got, coach) || slices.Contains(got, other) {
		t.Fatalf("today's coach %s, not the later %s: %v %v", coach, other, got, err)
	}
	// On a day of the later enrolment its coach counts.
	got, err = catalog.CircleOf(ctx, s.pool, at(2031, time.January, 5, 9, 0), student)
	if err != nil || !slices.Contains(got, other) || slices.Contains(got, coach) {
		t.Fatalf("the later enrolment's coach %s: %v %v", other, got, err)
	}
	// A student without an enrolment active today has no coach in her circle (CoachSQL reads today's
	// enrolment only, slice 2D.9): before her first enrolment neither coach is in it.
	got, err = catalog.CircleOf(ctx, s.pool, at(2001, time.January, 8, 9, 0), student)
	if err != nil || slices.Contains(got, coach) || slices.Contains(got, other) {
		t.Fatalf("no coach without an enrolment today: %v %v", got, err)
	}
}

func TestOfferingScopes(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	now := at(2026, time.October, 6, 9, 0)
	var student string
	if err := s.pool.QueryRow(ctx, `SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`).Scan(&student); err != nil {
		t.Fatal(err)
	}
	const offering = "00000000-0000-4000-8000-000000000001"
	if got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, ""); err != nil || !slices.Equal(got, []string{"office", "teachers"}) {
		t.Errorf("released, an offering without a grid: %v %v", got, err)
	}
	if got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, true, ""); err != nil || got[0] != "office" {
		t.Errorf("draft: %v %v", got, err)
	}
	got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, student)
	if err != nil || slices.Contains(got, "school") || !slices.Contains(got, "office") {
		t.Errorf("personal: %v %v", got, err)
	}
	s.pool.Close()
	if _, err := catalog.OfferingScopes(ctx, s.pool, now, offering, true, ""); err == nil {
		t.Error("closed pool, teachers")
	}
	if _, err := catalog.CircleOf(ctx, s.pool, now, student); err == nil {
		t.Error("closed pool, circle")
	}
}

// Find reads an epoch by its ID without a lock; an unknown ID is ErrNotFound (slice 2D.8).
func TestFind_byID(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	var id string
	var number int
	if err := s.pool.QueryRow(ctx, `SELECT epoch_id::text, number FROM epochs ORDER BY lower(active_period) LIMIT 1`).Scan(&id, &number); err != nil {
		t.Fatal(err)
	}
	if e, err := catalog.Find(ctx, s.pool, id); err != nil || e.ID != id || e.Number != number {
		t.Fatalf("an epoch by its ID: %+v %v", e, err)
	}
	if _, err := catalog.Find(ctx, s.pool, "00000000-0000-0000-0000-000000000000"); err != catalog.ErrNotFound {
		t.Fatalf("an unknown epoch: %v", err)
	}
	if _, err := catalog.Find(ctx, s.pool, "not-a-uuid"); err == nil || err == catalog.ErrNotFound {
		t.Fatalf("a broken ID: %v", err)
	}
}

// The epoch choice of the coach lists every school year in order (slice 2D.9; UJ-16.S30); a dropped table is an error.
func TestYears(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `INSERT INTO academic_years (name, period) VALUES ('2025/26', '[2025-08-18,2026-07-04)')`); err != nil {
		t.Fatal(err)
	}
	years, err := catalog.Years(ctx, s.pool)
	if err != nil || len(years) != 2 || years[0].First.Year() != 2025 || years[1].First.Year() != 2026 ||
		years[0].Last.Format(time.DateOnly) != "2026-07-03" {
		t.Fatalf("years: %v %v", years, err)
	}
	if d := catalog.DateProto(years[1].First); d.GetYear() != 2026 || d.GetMonth() != 8 || d.GetDay() != 17 {
		t.Fatalf("date: %v", d)
	}
	if _, err := s.pool.Exec(ctx, `ALTER TABLE academic_years RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Years(ctx, s.pool); err == nil {
		t.Fatal("no error without the table")
	}
}

// UJ-15.S38, REALTIME §2: the live event of a released offering reaches the office, the teachers, the families of the
// grid in its school year and the circle of each student enrolled in it; a cancelled enrolment adds nobody.
func TestOfferingScopes_gridAndEnrolled(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	now := at(2026, time.October, 6, 9, 0)
	var student, user, offering, grid, year string
	if err := s.pool.QueryRow(ctx, `
		SELECT st.student_id::text, st.user_id::text FROM students st JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $1::date
		WHERE st.user_id IS NOT NULL ORDER BY st.student_id LIMIT 1`, now.Format(time.DateOnly)).Scan(&student, &user); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `
		WITH o AS (INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
		           SELECT (SELECT module_id FROM modules LIMIT 1), epoch_id, 'RELEASED', $1, $1, $1 FROM epochs WHERE number = 2 RETURNING offering_id, grid_id, epoch_id),
		     p AS (INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
		           SELECT $2::uuid, epoch_id, 15, 20, $1, $1 FROM o RETURNING plan_id),
		     e AS (INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at)
		           SELECT plan_id, offering_id, 'CONFIRMED', $1, $1 FROM p, o RETURNING 1)
		SELECT o.offering_id::text, o.grid_id::text, (SELECT academic_year_id::text FROM epochs WHERE epoch_id = o.epoch_id) FROM o`, now, student).
		Scan(&offering, &grid, &year); err != nil {
		t.Fatal(err)
	}
	got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, "")
	if err != nil || !slices.Contains(got, "office") || !slices.Contains(got, "teachers") || !slices.Contains(got, "grid:"+grid+":"+year) ||
		!slices.Contains(got, "user:"+user) || slices.Contains(got, "school") {
		t.Fatalf("scopes of a released offering: %v %v", got, err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = 'WITHDRAWN' WHERE offering_id = $1::uuid`, offering, now); err != nil {
		t.Fatal(err)
	}
	if got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, ""); err != nil || slices.Contains(got, "user:"+user) {
		t.Fatalf("a cancelled enrolment: %v %v", got, err)
	}
}

// REALTIME §2: after a change of grid the event also reaches the former grid, and a rejected enrolment keeps no circle.
func TestOfferingScopes_formerGrid(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	now := at(2026, time.October, 6, 9, 0)
	var offering, grid, year string
	if err := s.pool.QueryRow(ctx, `
		WITH o AS (INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
		           SELECT (SELECT module_id FROM modules LIMIT 1), epoch_id, 'RELEASED', $1, $1, $1 FROM epochs WHERE number = 2 RETURNING offering_id, grid_id, epoch_id)
		SELECT o.offering_id::text, o.grid_id::text, (SELECT academic_year_id::text FROM epochs WHERE epoch_id = o.epoch_id) FROM o`, now).
		Scan(&offering, &grid, &year); err != nil {
		t.Fatal(err)
	}
	const former = "00000000-0000-4000-8000-0000000000aa"
	got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, "", former, grid)
	if err != nil || !slices.Contains(got, "grid:"+grid+":"+year) || !slices.Contains(got, "grid:"+former+":"+year) {
		t.Fatalf("the new and the former grid: %v %v", got, err)
	}
	if got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, ""); err != nil || slices.Contains(got, "grid:"+former+":"+year) {
		t.Fatalf("without a former grid: %v %v", got, err)
	}
}

// The coach who looks after what an epoch left open: the one of the day while the student is enrolled, else the one of the epoch's last day; a
// child who left before it has none.
func TestCoachFor(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	in := at(2026, time.October, 6, 9, 0)
	var student, coach, id string
	if err := s.pool.QueryRow(ctx, `
		SELECT se.student_id::text, coalesce(se.coach_user_id, c.class_teacher_user_id)::text, (SELECT epoch_id::text FROM epochs ORDER BY number DESC LIMIT 1)
		FROM student_enrollments se JOIN classes c USING (class_id)
		WHERE se.active_period @> $1::date AND coalesce(se.coach_user_id, c.class_teacher_user_id) IS NOT NULL
		ORDER BY se.student_id LIMIT 1`, in.Format(time.DateOnly)).Scan(&student, &coach, &id); err != nil {
		t.Fatal(err)
	}
	e, err := catalog.Find(ctx, s.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	on := func(day time.Time) string {
		t.Helper()
		got, err := catalog.CoachFor(ctx, s.pool, day, e, student)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := on(catalog.Day(in)); got != coach {
		t.Errorf("while she is enrolled: %q", got)
	}
	if got := on(e.Last.AddDate(0, 0, 3)); got != coach {
		t.Errorf("in the summer: %q", got)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`,
		student, e.Last.Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	for _, day := range []time.Time{e.Last.AddDate(0, 0, -1), e.Last, e.Last.AddDate(0, 0, 3)} {
		want := ""
		if day.Before(e.Last) {
			want = coach
		}
		if got := on(day); got != want {
			t.Errorf("she left on the last day of the epoch, %s: %q", day.Format(time.DateOnly), got)
		}
	}
	if _, err := s.pool.Exec(ctx, `ALTER TABLE student_enrollments RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.CoachFor(ctx, s.pool, e.Last, e, student); err == nil {
		t.Error("a coach without the enrolments")
	}
}
