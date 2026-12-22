package people_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.S127 (Go): the enrolments of a school year follow its days: whoever was there from the first day or to the last one is so with the new days. Whoever
// joined, left or changed class within it keeps the day, whoever was entered in July too, and a year that would cut such a day off is refused by name;
// nobody of another year moves. A level by hand from the first day follows.
func TestMoveYear(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	day := func(text string) time.Time { d, _ := time.Parse(time.DateOnly, text); return d }
	leo, lara, mael := s.student("Leo", "Keller"), s.student("Lara", "Wenger"), s.student("Mael", "Wyss")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	str := func(sql string, args ...any) (out string) {
		t.Helper()
		if err := s.pool.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	year := str(`SELECT academic_year_id::text FROM academic_years`)
	// Lara left at the end of March; Leo changes his class in February, and the year before has a row of his own; Mael was entered in July.
	exec(`UPDATE student_enrollments SET active_period = '[2026-08-17,2027-04-01)' WHERE student_id = $1::uuid`, lara)
	exec(`UPDATE student_enrollments SET active_period = '[2026-08-17,2027-02-01)' WHERE student_id = $1::uuid`, leo)
	exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-02-01,2027-07-03)', 6, class_id FROM classes WHERE name = '5./6. Klasse'`, leo)
	exec(`WITH y AS (INSERT INTO academic_years (name, period) VALUES ('2025/26', '[2025-08-18,2026-07-04)') RETURNING academic_year_id),
		c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, '2. Klasse' FROM y RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2025-08-18,2026-07-04)', 4, class_id FROM c`, leo)
	exec(`UPDATE student_enrollments SET active_period = '[2026-07-10,2027-07-03)' WHERE student_id = $1::uuid`, mael)
	exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, from_day, set_at) SELECT $1::uuid, $2::uuid, level_id, '2026-08-17', '2027-01-01' FROM school_levels LIMIT 1`, lara, year)
	exec(`INSERT INTO student_level_history (student_id, academic_year_id, level_id, period, set_at) SELECT $1::uuid, $2::uuid, level_id, '[2026-08-17,2026-12-01)', '2027-01-01' FROM school_levels LIMIT 1`, mael, year)
	was := people.Days{From: day("2026-08-17"), To: day("2027-07-03")}
	move := func(from, to string) string {
		t.Helper()
		is := people.Days{From: day(from), To: day(to)}
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			return people.MoveYear(ctx, tx, people.YearMove{YearID: year, Was: was, Is: is, At: testfx.FixtureStart()})
		})
		if held := (*people.YearHeldError)(nil); errors.As(err, &held) {
			return fmt.Sprint(held.Names)
		}
		if err != nil {
			t.Fatal(err)
		}
		was = is
		return str(`SELECT string_agg(s.first_name || ' ' || e.active_period::text, ' ' ORDER BY s.first_name, e.active_period) || ' ' ||
				(SELECT from_day::text FROM student_levels) || ' ' || (SELECT period::text FROM student_level_history)
			FROM student_enrollments e JOIN students s USING (student_id) WHERE s.student_id = ANY ($1::uuid[])`, []string{leo, lara, mael})
	}
	for _, c := range []struct{ what, from, to, want string }{
		{"a week longer", "2026-08-17", "2027-07-10", "Lara [2026-08-17,2027-04-01) Leo [2025-08-18,2026-07-04) Leo [2026-08-17,2027-02-01) Leo [2027-02-01,2027-07-10) Mael [2026-07-10,2027-07-10) 2026-08-17 [2026-08-17,2026-12-01)"},
		{"shorter", "2026-08-17", "2027-06-26", "Lara [2026-08-17,2027-04-01) Leo [2025-08-18,2026-07-04) Leo [2026-08-17,2027-02-01) Leo [2027-02-01,2027-06-26) Mael [2026-07-10,2027-06-26) 2026-08-17 [2026-08-17,2026-12-01)"},
		{"an end before Lara left (mistyped)", "2026-08-17", "2027-03-02", "[Lara Wenger]"},
		{"an end before Leo changed his class", "2026-08-17", "2027-01-30", "[Leo Keller Lara Wenger]"},
		{"a week earlier", "2026-08-10", "2027-07-03", "Lara [2026-08-10,2027-04-01) Leo [2025-08-18,2026-07-04) Leo [2026-08-10,2027-02-01) Leo [2027-02-01,2027-07-03) Mael [2026-07-10,2027-07-03) 2026-08-10 [2026-08-10,2026-12-01)"},
		{"a week later", "2026-08-24", "2027-07-03", "Lara [2026-08-24,2027-04-01) Leo [2025-08-18,2026-07-04) Leo [2026-08-24,2027-02-01) Leo [2027-02-01,2027-07-03) Mael [2026-07-10,2027-07-03) 2026-08-24 [2026-08-24,2026-12-01)"},
		{"a start after Leo changed his class", "2027-02-08", "2027-07-03", "[Leo Keller]"},
	} {
		if got := move(c.from, c.to); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, got, c.want)
		}
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = 'schulkern.core.v1.KitchenListChanged'`); n == 0 {
		t.Error("the kitchen's list does not follow the days of the year")
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = 'schulkern.core.v1.ContactListsChanged'`); n != 4 {
		t.Errorf("%d live events", n)
	}
	// Without the tables it says so and moves nothing.
	for _, table := range []string{"classes", "students", "student_levels", "domain_events"} {
		exec(`ALTER TABLE ` + table + ` RENAME TO gone`)
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			return people.MoveYear(ctx, tx, people.YearMove{YearID: year, Was: was, Is: people.Days{From: day("2026-08-17"), To: day("2027-07-10")}, At: testfx.FixtureStart()})
		})
		if err == nil {
			t.Errorf("moved without %s", table)
		}
		exec(`ALTER TABLE gone RENAME TO ` + table)
	}
	// A year without enrolments has nothing to follow.
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return people.MoveYear(ctx, tx, people.YearMove{YearID: key(7), Was: was, Is: was, At: testfx.FixtureStart()})
	}); err != nil {
		t.Error(err)
	}
}
