package duty_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/session"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// answers are the sources of features that are on.
type answers struct {
	absent, standsIn []string
	teaches          bool
	err              error
}

func (a answers) AbsentAllDay(context.Context, duty.Querier, time.Time) ([]string, error) {
	return a.absent, a.err
}
func (a answers) StandsInFor(context.Context, duty.Querier, time.Time, string) ([]string, error) {
	return a.standsIn, a.err
}
func (a answers) StandsInLesson(context.Context, duty.Querier, time.Time, string) ([]string, error) {
	return a.standsIn, a.err
}
func (a answers) Teaches(context.Context, duty.Querier, time.Time, string, string) (bool, error) {
	return a.teaches, a.err
}

func (a answers) Taught(_ context.Context, _ duty.Querier, day time.Time, _ string) (map[string]duty.Taught, error) {
	return map[string]duty.Taught{"leo": {Since: day}}, a.err
}

func at(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, clock.Zurich) }

// On duty is every teacher and every substitute on a school day, at school every enrolled student who is not absent the whole day
// (REQ-CUST-GOV-004); on a weekend, in the holidays and in the summer nobody is either.
func TestDuty(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	var leo string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = 'Leo'`).Scan(&leo); err != nil {
		t.Fatal(err)
	}
	teacher := authz.Subject{UserID: "00000000-0000-7000-8000-000000000001", Roles: authz.RoleTeacher}
	secretary := authz.Subject{UserID: "00000000-0000-7000-8000-000000000002", Roles: authz.RoleSecretary}
	none := &duty.Hooks{}
	for _, tc := range []struct {
		name string
		at   time.Time
		want bool
	}{
		{"a Monday", at(2027, 1, 11, 8), true},
		{"just before midnight", at(2027, 1, 11, 23), true},
		{"a Saturday", at(2027, 1, 16, 10), false},
		{"Christmas", at(2026, 12, 28, 10), false},
		{"the last day of the year", at(2027, 7, 2, 10), true},
		{"the summer", at(2027, 7, 5, 10), false},
	} {
		on, err := none.OnDuty(ctx, pool, tc.at, teacher)
		if err != nil || on != tc.want {
			t.Errorf("%s: on duty %t, %v", tc.name, on, err)
		}
		there, err := none.AtSchool(ctx, pool, duty.DayOf(tc.at))
		if err != nil || slices.Contains(there, leo) != tc.want || (len(there) > 0) != tc.want {
			t.Errorf("%s: %d at school, %v", tc.name, len(there), err)
		}
	}

	monday := at(2027, 1, 11, 8)
	if on, err := none.OnDuty(ctx, pool, monday, secretary); err != nil || on {
		t.Errorf("the secretary is on duty: %v", err)
	}
	if ok, err := none.Teaches(ctx, pool, duty.DayOf(monday), teacher.UserID, leo); err != nil || ok {
		t.Errorf("nobody says that she teaches Leo: %v", err)
	}
	var off *duty.Hooks
	if ids, err := off.StandsInFor(ctx, pool, monday, secretary.UserID); err != nil || ids != nil {
		t.Errorf("without hooks: %v, %v", ids, err)
	}
	if ids, err := off.StandsInLesson(ctx, pool, duty.DayOf(monday), secretary.UserID); err != nil || ids != nil {
		t.Errorf("in a lesson without hooks: %v, %v", ids, err)
	}
	src := answers{absent: []string{leo}, standsIn: []string{leo}, teaches: true}
	full := &duty.Hooks{Absences: src, Substitutions: src, Lessons: src, Teaching: src}
	if ids, err := full.StandsInLesson(ctx, pool, duty.DayOf(monday), secretary.UserID); err != nil || !slices.Equal(ids, []string{leo}) {
		t.Errorf("in a lesson: %v, %v", ids, err)
	}
	if on, err := full.OnDuty(ctx, pool, monday, secretary); err != nil || !on {
		t.Errorf("a substitute in her window: %t, %v", on, err)
	}
	// In a command a child whom a pickup restriction keeps from the substitute is nobody she stands in for, as on the page.
	var substitute string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE roles = $1 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary)).Scan(&substitute); err != nil {
		t.Fatal(err)
	}
	named := session.WithPrincipal(ctx, session.Principal{UserID: substitute, SessionID: "s", Roles: authz.RoleSecretary})
	_, guard := namedfx.Named(t, named, pool, clocktest.NewFakeClock(monday), leo)
	named = guard(named, "/schulkern.health.v1.HealthService/OpenEmergencyCardInEmergency", &healthv1.OpenEmergencyCardInEmergencyRequest{})
	if on, err := full.OnDuty(named, pool, monday, authz.Subject{UserID: substitute, Roles: authz.RoleSecretary}); err != nil || on {
		t.Errorf("a substitute for a child kept from her: %t, %v", on, err)
	}
	if ids, err := full.StandsInLesson(ctx, pool, duty.DayOf(monday), substitute); err != nil || len(ids) != 0 {
		t.Errorf("in a lesson of a child kept from her: %v, %v", ids, err)
	}
	if on, err := full.OnDuty(ctx, pool, monday, authz.Subject{}); err != nil || on {
		t.Errorf("nobody is on duty: %t, %v", on, err)
	}
	if there, err := full.AtSchool(ctx, pool, duty.DayOf(monday)); err != nil || len(there) == 0 || slices.Contains(there, leo) {
		t.Errorf("absent the whole day: %d, %v", len(there), err)
	}
	if ok, err := full.Teaches(ctx, pool, duty.DayOf(monday), teacher.UserID, leo); err != nil || !ok {
		t.Errorf("teaches: %v", err)
	}
	if list, err := full.Taught(ctx, pool, duty.DayOf(monday), teacher.UserID); err != nil || len(list) != 1 {
		t.Errorf("whom she teaches: %v, %v", list, err)
	}
	if list, err := off.Taught(ctx, pool, duty.DayOf(monday), teacher.UserID); err != nil || len(list) != 0 {
		t.Errorf("whom she teaches without hooks: %v, %v", list, err)
	}
	broken := answers{err: errors.New("off")}
	if _, err := (&duty.Hooks{Absences: broken}).AtSchool(ctx, pool, duty.DayOf(monday)); err == nil {
		t.Error("AtSchool hides an error of the absences")
	}
	for name, f := range map[string]func(context.Context, duty.Querier, time.Time, string) ([]string, error){
		"StandsInFor": (&duty.Hooks{Substitutions: broken}).StandsInFor, "StandsInLesson": (&duty.Hooks{Lessons: broken}).StandsInLesson,
	} {
		if _, err := f(ctx, pool, monday, secretary.UserID); err == nil {
			t.Errorf("%s hides an error of its source", name)
		}
	}
	pool.Close()
	if _, err := full.StandsInLesson(ctx, pool, monday, secretary.UserID); err == nil {
		t.Error("StandsInLesson hides a database error")
	}
	if _, err := none.OnDuty(ctx, pool, monday, teacher); err == nil {
		t.Error("OnDuty hides a database error")
	}
	if _, err := none.AtSchool(ctx, pool, duty.DayOf(monday)); err == nil {
		t.Error("AtSchool hides a database error")
	}
}
