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
	if got, err := catalog.OfferingScopes(ctx, s.pool, now, offering, false, ""); err != nil || !slices.Equal(got, []string{"school"}) {
		t.Errorf("released: %v %v", got, err)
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
