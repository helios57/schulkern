package attending_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-GOV-072 (UJ-06.S88): nobody has left because the new school year has no classes yet, or not all of them; a last day that was entered counts at once.
func TestAt(t *testing.T) {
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
		here, left, err := attending.At(ctx, pool, at)
		if err != nil {
			t.Fatal(err)
		}
		if one, _, err := attending.At(ctx, pool, at, leo); err != nil || len(one) > 1 || !one[leo].Equal(here[leo]) {
			t.Errorf("%s: about Leo alone: %v, %v", day, one, err)
		}
		if students, days := attending.Days(here); len(students) != len(here) || len(days) != len(here) || len(here) > 0 && !here[students[0]].Equal(days[0]) {
			t.Errorf("%s: %d children, %d days of %d", day, len(students), len(days), len(here))
		}
		sameInSQL(ctx, t, pool, day, here)
		out := ""
		for _, x := range []string{leo, norah, mael} {
			state := " -"
			if last, ok := left[x]; ok {
				state = " left " + last.Last.Format(time.DateOnly)
			}
			since := attending.Left{}.Since
			if x == mael {
				since = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
			} else if day >= "2027-09" {
				since = at // the day she counts as gone is asked for on that day alone
			}
			if last, ok := left[x]; ok && !last.Since.Equal(since) {
				t.Errorf("%s: gone since %s", day, last.Since.Format(time.DateOnly))
			}
			if on, ok := here[x]; ok {
				state = " here " + on.Format(time.DateOnly)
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
	exec(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-31)', '2026-08-17') RETURNING academic_year_id)
		INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neue Klasse' FROM y`)
	// The year has begun, and nobody is in it: that says nothing, however long it takes.
	want("2027-12-01", " here 2027-07-02 here 2027-07-02 left 2027-02-28")
	exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-20,2028-07-31)', 9, class_id FROM classes WHERE name = 'Neue Klasse'`, norah)
	// Whoever was here before does not come: she is still of the school. Before the year of the fixture all three of them do.
	comes := func(day string) (n int) {
		t.Helper()
		at, _ := time.Parse(time.DateOnly, day)
		coming, err := attending.Coming(ctx, pool, at)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range []string{leo, norah, mael} {
			if first, ok := coming[x]; ok && first.After(at) && first.Year() == 2026 {
				n++
			}
		}
		return n
	}
	if early, late := comes("2026-01-01"), comes("2027-07-20"); early != 3 || late != 0 {
		t.Errorf("who comes: %d and %d", early, late)
	}
	want("2027-08-20", " here 2027-07-02 here 2027-08-20 left 2027-02-28")
	want("2027-09-18", " here 2027-07-02 here 2027-09-18 left 2027-02-28")
	want("2027-09-19", " left 2027-07-02 here 2027-09-19 left 2027-02-28")
	// Somebody who comes back has not left.
	exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2028-01-10,2028-07-31)', 6, class_id FROM classes WHERE name = 'Neue Klasse'`, leo)
	want("2027-12-01", " here 2027-07-02 here 2027-12-01 left 2027-02-28")
	// What was entered in the holidays holds at once and says nothing about the others before school begins.
	exec(`DELETE FROM student_enrollments WHERE active_period && '[2027-07-03,)'`)
	exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-07-05,2028-07-31)', 9, class_id FROM classes WHERE name = 'Neue Klasse'`, norah)
	want("2027-08-05", " here 2027-07-02 here 2027-08-05 left 2027-02-28")
	want("2027-09-14", " here 2027-07-02 here 2027-09-14 left 2027-02-28")
	want("2027-09-15", " left 2027-07-02 here 2027-09-15 left 2027-02-28")
	pool.Close()
	if _, err := attending.Coming(ctx, pool, time.Time{}); err == nil {
		t.Error("who comes, answered without a database")
	}
	if _, _, err := attending.At(ctx, pool, time.Time{}); err == nil {
		t.Error("answered without a database")
	}
}

// REQ-CUST-GOV-062, REQ-CUST-GOV-072: a school year in preparation makes nobody leave and nobody enrolled, also after its first day, and its 30 days
// begin with the release.
func TestAt_aYearInPreparation(t *testing.T) {
	t.Parallel()
	ctx, pool := context.Background(), testfx.NewPool(t)
	one := func(sql string, args ...any) (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	leo := one(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	norah := one(`SELECT student_id::text FROM students WHERE first_name = 'Norah' AND last_name = 'Keller'`)
	year := one(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-31)') RETURNING academic_year_id::text`)
	one(`SELECT 'prepared' FROM (SELECT prepare_year($1::uuid)) x`, year)
	one(`INSERT INTO year_student_choices (academic_year_id, student_id, goes, seen, set_at) VALUES ($1::uuid, $2::uuid, true, '', '2027-05-10T08:00Z') RETURNING student_id::text`, year, leo)
	noa := one(`WITH s AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ('Noa', 'Zimmerli', 'de-CH', '2027-05-10T08:00Z', '2027-05-10T08:00Z') RETURNING student_id)
		INSERT INTO student_entries (student_id, first_day, grade, class_id, source, entered_at)
		SELECT student_id, '2027-08-16', 1, (SELECT class_id FROM classes WHERE academic_year_id = $1::uuid AND name = 'Basisstufe'), 'OFFICE', '2027-05-10T08:00Z' FROM s RETURNING student_id::text`, year)
	want := func(day, leoOn, norahOn string, gone int) {
		t.Helper()
		at, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		here, left, err := attending.At(ctx, pool, at)
		if err != nil {
			t.Fatal(err)
		}
		sameInSQL(ctx, t, pool, day, here)
		on := func(id string) string {
			if d, ok := here[id]; ok {
				return d.Format(time.DateOnly)
			}
			return ""
		}
		if _, was := left[noa]; was || on(noa) != "" {
			t.Errorf("%s: a child who enters counts as at the school (%s) or as gone (%v)", day, on(noa), was)
		}
		if on(leo) != leoOn || on(norah) != norahOn || len(left) != gone {
			t.Errorf("%s: Leo %q, Norah %q, %d gone; want %q, %q, %d", day, on(leo), on(norah), len(left), leoOn, norahOn, gone)
		}
	}
	want("2027-05-10", "2027-05-10", "2027-05-10", 0)
	want("2027-07-20", "2027-07-02", "2027-07-02", 0)
	want("2027-10-20", "2027-07-02", "2027-07-02", 0) // nobody has released it, long after its first day
	// Released late, on 20 October, with Norah alone: whoever is not in it has the 30 days from then on.
	one(`UPDATE academic_years SET released_at = '2027-10-20T08:00Z' WHERE academic_year_id = $1::uuid RETURNING name`, year)
	one(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id)
		SELECT $1::uuid, '[2027-08-16,2028-07-31)', 9, class_id FROM classes WHERE academic_year_id = $2::uuid ORDER BY name LIMIT 1 RETURNING student_id::text`, norah, year)
	want("2027-11-18", "2027-07-02", "2027-11-18", 0)
	all, err := pool.Exec(ctx, `SELECT 1 FROM student_enrollments WHERE active_period @> '2027-07-02'::date`)
	if err != nil {
		t.Fatal(err)
	}
	want("2027-11-19", "", "2027-11-19", int(all.RowsAffected())-1)
}

// sameInSQL: SQL that joins the days of a child asks the same rule; nobody is at the school after the last school year that is released.
func sameInSQL(ctx context.Context, t *testing.T, pool *pgxpool.Pool, day string, here map[string]time.Time) {
	t.Helper()
	var same bool
	attended, _ := attending.Days(here)
	if err := pool.QueryRow(ctx, `SELECT ARRAY(SELECT DISTINCT student_id FROM attending_stays($1::date) WHERE period @> $1::date ORDER BY 1)
		= ARRAY(SELECT x FROM unnest($2::uuid[]) x WHERE $1::date < (SELECT max(upper(period)) FROM released_years) ORDER BY 1)`, day, attended).Scan(&same); err != nil || !same {
		t.Errorf("%s: attending_stays names other children: %v", day, err)
	}
}

// A child whose enrolment has no end is at the school, and the question about everybody is answered.
func TestAt_withoutAnEnd(t *testing.T) {
	t.Parallel()
	ctx, pool := context.Background(), testfx.NewPool(t)
	var leo string
	if err := pool.QueryRow(ctx, `UPDATE student_enrollments e SET active_period = daterange(lower(e.active_period), NULL) FROM students s
		WHERE s.student_id = e.student_id AND s.first_name = 'Leo' AND s.last_name = 'Keller' AND e.active_period @> DATE '2027-01-11' RETURNING s.student_id::text`).Scan(&leo); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	here, left, err := attending.At(ctx, pool, day)
	if _, gone := left[leo]; err != nil || gone || !here[leo].Equal(day) || len(here) < 2 {
		t.Errorf("%d are here, Leo on %v, gone %v, %v", len(here), here[leo], gone, err)
	}
}

// Whoever comes back never left: the classes are entered on the fourth school day, and on that day the three before it are asked about; and an entry for a
// later day says already that she is a child of the school.
func TestStays_untilTheNextEnrolment(t *testing.T) {
	t.Parallel()
	ctx, pool := context.Background(), testfx.NewPool(t)
	one := func(sql string, args ...any) (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	leo := one(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	class := one(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-31)', '2026-08-17') RETURNING academic_year_id)
		INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neue Klasse' FROM y RETURNING class_id::text`)
	one(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-19,2028-07-31)', 6, $2::uuid) RETURNING student_id::text`, leo, class)
	for _, known := range []string{"2027-06-01", "2027-08-10", "2027-08-19", "2027-12-01"} {
		if got := one(`SELECT count(*)::text || ' ' || count(DISTINCT d) FROM generate_series('2027-07-01'::date, '2027-08-25', '1 day') d JOIN attending_stays($1::date) s ON s.student_id = $2::uuid AND s.period @> d::date`,
			known, leo); got != "56 56" {
			t.Errorf("as known on %s: %s of the 56 days", known, got)
		}
	}
	for _, day := range []string{"2027-08-17", "2027-08-19"} {
		at, _ := time.Parse(time.DateOnly, day)
		here, _, err := attending.At(ctx, pool, at)
		if err != nil || here[leo].IsZero() {
			t.Errorf("%s: %v, %v", day, here[leo], err)
		}
		sameInSQL(ctx, t, pool, day, here)
	}
}
