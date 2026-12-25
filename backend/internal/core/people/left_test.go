package people_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-GOV-072 (UJ-06.S88): nobody has left because the new school year has no classes yet, or not all of them; a last day that was entered counts at once.
func TestWhoIsHere(t *testing.T) {
	t.Parallel()
	ctx, pool := context.Background(), testfx.NewPool(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	id := func(first, last string) (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	leo, norah, mael := id("Leo", "Keller"), id("Norah", "Keller"), id("Mael", "Wyss")
	exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-03-01') WHERE student_id = $1::uuid AND active_period @> DATE '2027-02-01'`, mael)
	look := func(day string) string {
		t.Helper()
		at, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		here, left, err := people.WhoIsHere(ctx, pool, at)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, x := range []string{leo, norah, mael} {
			state := " -"
			if last, ok := left[x]; ok {
				state = " left " + last.Format(time.DateOnly)
			}
			for _, h := range here {
				if h.ID == x {
					state = " here " + h.Day.Format(time.DateOnly)
				}
			}
			out += state
		}
		return out
	}
	want := func(day, state string) {
		t.Helper()
		if got := look(day); got != state {
			t.Errorf("%s:%s, want%s", day, got, state)
		}
	}
	want("2026-01-01", " - - -")
	want("2027-01-11", " here 2027-01-11 here 2027-01-11 here 2027-01-11")
	want("2027-03-01", " here 2027-03-01 here 2027-03-01 left 2027-02-28")
	want("2027-07-20", " here 2027-07-02 here 2027-07-02 left 2027-02-28")
	exec(`WITH y AS (INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-31)') RETURNING academic_year_id)
		INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neue Klasse' FROM y`)
	// The year has begun, and nobody is in it: that says nothing, however long it takes.
	want("2027-12-01", " here 2027-07-02 here 2027-07-02 left 2027-02-28")
	exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-20,2028-07-31)', 9, class_id FROM classes WHERE name = 'Neue Klasse'`, norah)
	want("2027-08-20", " here 2027-07-02 here 2027-08-20 left 2027-02-28")
	want("2027-09-18", " here 2027-07-02 here 2027-09-18 left 2027-02-28")
	want("2027-09-19", " left 2027-07-02 here 2027-09-19 left 2027-02-28")
	// Somebody who comes back has not left.
	exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2028-01-10,2028-07-31)', 6, class_id FROM classes WHERE name = 'Neue Klasse'`, leo)
	want("2027-12-01", " here 2027-07-02 here 2027-12-01 left 2027-02-28")
	pool.Close()
	if _, _, err := people.WhoIsHere(ctx, pool, time.Now()); err == nil { //nolint: any day
		t.Error("answered without a database")
	}
}
