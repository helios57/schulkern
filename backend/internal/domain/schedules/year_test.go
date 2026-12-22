package schedules_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
)

// The timetables follow the days of a school year with the enrolment they stand in (UJ-17.S127), as often as the days change: the last week runs to the new
// last day, the first one from the new first day; a week planned for days the year does not have any more is gone, and the one before it goes on when
// the year gets longer again. A child who was entered in July keeps her weeks from July.
func TestFeature_followsTheSchoolYear(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	day := func(text string) time.Time { d, _ := time.Parse(time.DateOnly, text); return d }
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE student_weekly_schedules SET valid_period = '[2026-08-17,2026-08-20)' WHERE student_id = $1::uuid`, leo)
	for _, period := range []string{"[2026-08-20,2027-06-01)", "[2027-06-01,2027-07-03)"} {
		exec(`INSERT INTO student_weekly_schedules (student_id, valid_period, halfdays_mask, min_halfdays, decided_at)
			SELECT student_id, $2::daterange, halfdays_mask, min_halfdays, decided_at FROM student_weekly_schedules WHERE student_id = $1::uuid LIMIT 1`, leo, period)
	}
	exec(`WITH e AS (UPDATE student_enrollments SET active_period = '[2026-07-10,2027-07-03)' WHERE student_id = $1::uuid)
		UPDATE student_weekly_schedules SET valid_period = '[2026-07-10,2027-07-03)' WHERE student_id = $1::uuid`, mael)
	year := s.text(`SELECT academic_year_id::text FROM academic_years`)
	was := people.Days{From: day("2026-08-17"), To: day("2027-07-03")}
	periods := func(student string) string {
		return s.text(`SELECT string_agg(valid_period::text, ' ' ORDER BY valid_period) FROM student_weekly_schedules WHERE student_id = $1::uuid`, student)
	}
	for _, c := range []struct{ what, from, to, leo, mael string }{
		{"longer", "2026-08-17", "2027-07-10", "[2026-08-17,2026-08-20) [2026-08-20,2027-06-01) [2027-06-01,2027-07-10)", "[2026-07-10,2027-07-10)"},
		{"shorter", "2026-08-17", "2027-06-26", "[2026-08-17,2026-08-20) [2026-08-20,2027-06-01) [2027-06-01,2027-06-26)", "[2026-07-10,2027-06-26)"},
		{"to before the last week", "2026-08-17", "2027-05-29", "[2026-08-17,2026-08-20) [2026-08-20,2027-05-29)", "[2026-07-10,2027-05-29)"},
		{"and longer again", "2026-08-17", "2027-07-03", "[2026-08-17,2026-08-20) [2026-08-20,2027-07-03)", "[2026-07-10,2027-07-03)"},
		{"from an earlier day", "2026-08-10", "2027-07-03", "[2026-08-10,2026-08-20) [2026-08-20,2027-07-03)", "[2026-07-10,2027-07-03)"},
		{"from after the first week", "2026-08-24", "2027-07-03", "[2026-08-24,2027-07-03)", "[2026-07-10,2027-07-03)"},
		{"and earlier again", "2026-08-17", "2027-07-03", "[2026-08-17,2027-07-03)", "[2026-07-10,2027-07-03)"},
	} {
		m := people.YearMove{YearID: year, Was: was, Is: people.Days{From: day(c.from), To: day(c.to)}, At: s.clock.Now()}
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if err := people.MoveYear(ctx, tx, m); err != nil {
				return err
			}
			return schedules.Feature().YearMoved(ctx, tx, m, true)
		}); err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		was = m.Is
		if periods(leo) != c.leo || periods(mael) != c.mael {
			t.Errorf("%s:\n got %s and %s\nwant %s and %s", c.what, periods(leo), periods(mael), c.leo, c.mael)
		}
	}
	exec(`ALTER TABLE student_weekly_schedules RENAME TO gone`)
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return schedules.Feature().YearMoved(ctx, tx, people.YearMove{YearID: year, Was: was, Is: was}, false)
	}); err == nil {
		t.Error("followed without its table")
	}
}
