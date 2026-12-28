package people_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// Between two school years each child stands in the class, and with the coach, of her own day, and the list keeps its order (the rule has its test in
// core attending).
func TestWhoIsHere(t *testing.T) {
	t.Parallel()
	ctx, pool := context.Background(), testfx.NewPool(t)
	id := func(sql string) (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	leo, norah := id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`), id(`SELECT student_id::text FROM students WHERE first_name = 'Norah' AND last_name = 'Keller'`)
	lukas, petra := id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`), id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	before, err := people.EnrolledStudents(ctx, pool, testfx.FixtureStart())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-31)', '2026-08-17') RETURNING academic_year_id),
		c AS (INSERT INTO classes (academic_year_id, name, class_teacher_user_id) SELECT academic_year_id, 'Neue Klasse', $2::uuid FROM y RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-16,2028-07-31)', 9, class_id FROM c`, norah, petra); err != nil {
		t.Fatal(err)
	}
	today := time.Date(2027, 8, 20, 0, 0, 0, 0, time.UTC)
	here, left, err := people.WhoIsHere(ctx, pool, today)
	if err != nil || len(left) != 0 {
		t.Fatalf("%d have left, %v", len(left), err)
	}
	was, is := []string{}, []string{}
	for _, x := range before {
		was = append(was, x.ID)
	}
	for _, x := range here {
		is = append(is, x.ID)
		if (x.ClassName == "Neue Klasse") != (x.ID == norah) || x.Day.Equal(today) != (x.ID == norah) {
			t.Errorf("%s %s stands in %s on %s", x.FirstName, x.LastName, x.ClassName, x.Day.Format(time.DateOnly))
		}
	}
	if !slices.Equal(was, is) {
		t.Errorf("another order or other children: %v, %v", was, is)
	}
	coach, err := people.RelationsHere(ctx, pool, here, today, lukas)
	if err != nil || !coach.Coachees[leo] || coach.Coachees[norah] {
		t.Errorf("Lukas: %v, %v", coach, err)
	}
	teacher, err := people.RelationsHere(ctx, pool, here, today, petra)
	if err != nil || !teacher.ClassMembers[norah] {
		t.Errorf("Petra: %v, %v", teacher, err)
	}
	// In a command of Petra's the child whom a restriction keeps from her is none of hers, and everybody else stays.
	s := session.WithPrincipal(ctx, session.Principal{UserID: petra, SessionID: "s", Roles: authz.RoleTeacher})
	_, guard := namedfx.Named(t, s, pool, clocktest.NewFakeClock(today.Add(8*time.Hour)), norah)
	command := guard(s, "/schulkern.epochs.v1.DaySheetService/SetNotThere", &epochsv1.SetNotThereRequest{StudentId: leo})
	if mine := people.Hers(command, here); len(mine) != len(here)-1 || slices.ContainsFunc(mine, func(x people.Pupil) bool { return x.ID == norah }) {
		t.Errorf("%d of %d children", len(mine), len(here))
	}
	if named, err := people.RelationsHere(command, pool, here, today, petra); err != nil || named.ClassMembers[norah] || len(named.ClassMembers) != len(teacher.ClassMembers)-1 {
		t.Errorf("Petra in a command: %v, %v", named, err)
	}
	pool.Close()
	if _, _, err := people.WhoIsHere(ctx, pool, today); err == nil {
		t.Error("answered without a database")
	}
	if _, err := people.RelationsHere(ctx, pool, here, today, lukas); err == nil {
		t.Error("related without a database")
	}
}
