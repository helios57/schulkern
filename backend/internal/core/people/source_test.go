package people_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
)

// The writes of the import (slice 1A.4): an enrolment from today on, keeping the history; a staff member's name and class.
func TestSourceWrites(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	tim := s.student("Tim", "Aebi")
	ben := s.student("Ben", "Aeschlimann")
	other := s.class("OS 8/9")
	write := func(do func(tx pgx.Tx) error) {
		t.Helper()
		if err := pgx.BeginFunc(bg, s.pool, do); err != nil {
			t.Fatal(err)
		}
	}
	// A change in the middle of the year ends the old enrolment yesterday and keeps the coach.
	write(func(tx pgx.Tx) error { return people.SetEnrolment(bg, tx, today, tim, 10, other) })
	if got := s.count(`SELECT count(*) FROM student_enrollments WHERE student_id = $1::uuid`, tim); got != 2 {
		t.Fatalf("%d enrolments", got)
	}
	if got := s.id(`SELECT grade || ':' || upper(active_period)::text FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> DATE '2027-01-10'`, tim); got != "9:2027-01-11" {
		t.Errorf("old: %s", got)
	}
	// A second change on the same day changes the new enrolment in place.
	write(func(tx pgx.Tx) error { return people.SetEnrolment(bg, tx, today, tim, 11, other) })
	if got := s.id(`SELECT string_agg(grade::text, ',' ORDER BY active_period) FROM student_enrollments WHERE student_id = $1::uuid`, tim); got != "9,11" {
		t.Errorf("grades %s", got)
	}
	// A student without an enrolment today gets one to the end of the school year.
	write(func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, `DELETE FROM student_enrollments WHERE student_id = $1::uuid`, ben)
		return err
	})
	write(func(tx pgx.Tx) error { return people.SetEnrolment(bg, tx, today, ben, 3, other) })
	if got := s.id(`SELECT active_period::text FROM student_enrollments WHERE student_id = $1::uuid`, ben); got != "[2027-01-11,2027-07-03)" {
		t.Errorf("new enrolment %s", got)
	}
	write(func(tx pgx.Tx) error {
		if err := people.SetEnrolment(bg, tx, today, ben, 13, other); err == nil {
			t.Error("grade 13 was accepted")
		}
		return nil
	})

	since := s.clock.Now()
	lukas := s.id(`SELECT user_id::text FROM users WHERE external_id = 'P-104'`)
	write(func(tx pgx.Tx) error {
		for _, err := range []error{
			people.SetStaffName(bg, tx, since, lukas, " Lukas ", "Meier-Muster"),
			people.SetClassTeacher(bg, tx, other, lukas),
			people.TouchStudent(bg, tx, since, tim),
			people.AnnounceChanged(bg, tx, since, tim),
			people.AnnounceStudentChanged(bg, tx, since, today, tim),
		} {
			if err != nil {
				return err
			}
		}
		return nil
	})
	if p := s.person(lukas); p.GetLastName() != "Meier-Muster" || p.GetClassTeacherOf()[0] != "3./4. Klasse" {
		t.Errorf("Lukas: %v", p)
	}
	write(func(tx pgx.Tx) error {
		if err := people.SetStaffName(bg, tx, since, lukas, " ", "Meier"); err == nil {
			t.Error("a staff member without a first name was accepted")
		}
		return nil
	})

	// In a broken transaction every write reports the failure.
	for name, call := range map[string]func(tx pgx.Tx) error{
		"SetEnrolment":    func(tx pgx.Tx) error { return people.SetEnrolment(bg, tx, today, tim, 9, other) },
		"SetStaffName":    func(tx pgx.Tx) error { return people.SetStaffName(bg, tx, since, lukas, "L", "M") },
		"SetClassTeacher": func(tx pgx.Tx) error { return people.SetClassTeacher(bg, tx, other, lukas) },
		"Announce":        func(tx pgx.Tx) error { return people.AnnounceStudentChanged(bg, tx, since, today, tim) },
	} {
		tx, err := s.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(bg, `SELECT 1/0`); err == nil {
			t.Fatal("the division did not fail")
		}
		if err := call(tx); err == nil {
			t.Errorf("%s in a broken transaction", name)
		}
		_ = tx.Rollback(bg)
	}
}

// A change of an enrolment that a broken insert stops after the old one was closed fails as a whole.
func TestSetEnrolment_unknownClass(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	tim := s.student("Tim", "Aebi")
	err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
		return people.SetEnrolment(bg, tx, today, tim, 9, "0190a3c4-0000-7000-8000-000000000000")
	})
	if err == nil {
		t.Fatal("an unknown class was accepted")
	}
}
