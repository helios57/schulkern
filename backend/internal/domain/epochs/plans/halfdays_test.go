package plans_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// attends is what the feature that keeps the half-days would answer.
type attends struct {
	periods []halfdays.Period
	err     error
}

func (a attends) Attended(_ context.Context, _ halfdays.Querier, students []string, _, _ time.Time) (map[string][]halfdays.Period, error) {
	return map[string][]halfdays.Period{students[0]: a.periods}, a.err
}

func half(t *testing.T, week string) halfdays.Mask {
	t.Helper()
	m, err := halfdays.Parse(week)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// outside is the hint of a plan: "Mo Nachmittag: Ballspiele (Mo 13:30–15:45)".
func outside(p *epochsv1.Plan) string {
	var out []string
	for _, o := range p.OutsideHalfDays {
		out = append(out, halfdays.HalfDay{Weekday: int(o.Weekday), Afternoon: o.Afternoon}.Name(i18n.DeCH)+": "+strings.Join(o.Blocks, ", "))
	}
	return strings.Join(out, "; ")
}

// UJ-02.E19 (Go): a pick outside the half-days is saved like any other and named in the plan, for the coach and the family; without a
// feature that keeps half-days there is no hint.
func TestHalfDays_hint(t *testing.T) {
	s := newSite(t)
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`)
	lukas := s.as(s.id(`SELECT user_id::text FROM users WHERE last_name = 'Meier' AND first_name = 'Lukas'`))
	mirjam := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Mirjam'`))
	ball := s.offer("Mathematik: Prozentrechnen", 1, 4, 5, 0, true)
	morning := s.offer("Mathematik: Prozentrechnen", 1, 1, 1, 0, true)
	hooks := &halfdays.Hooks{}
	s.svc.UseHalfDays(hooks)
	coach := plans.NewCoachService(s.svc)
	for _, o := range []string{ball, morning} {
		got, err := s.svc.Enrol(lukas, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: o})
		if err != nil || len(got.Enrolment.Warnings) != 0 {
			t.Fatalf("the enrolment: %+v, %v", got, err)
		}
	}
	read := func(ctx context.Context) string {
		t.Helper()
		got, err := s.svc.GetPlan(ctx, &epochsv1.GetPlanRequest{StudentId: leo})
		if err != nil {
			t.Fatal(err)
		}
		return outside(got.Plan)
	}
	if got := read(lukas); got != "" {
		t.Errorf("nobody keeps half-days: %s", got)
	}
	const (
		mornings = "1111100000"
		title    = "Mathematik: Prozentrechnen (Mo 13:30–15:45)"
	)
	epochStart, epochEnd := day(2026, time.October, 26), day(2026, time.December, 19)
	hooks.SetPresence(attends{periods: []halfdays.Period{{From: epochStart, To: epochEnd, Attends: half(t, mornings)}}})
	for name, ctx := range map[string]context.Context{"coach": lukas, "mother": mirjam} {
		if got := read(ctx); got != "Mo Nachmittag: "+title {
			t.Errorf("the hint of the %s: %q", name, got)
		}
	}
	// The answer of a change is what the planner shows next: it has the hint as well.
	afternoon := s.offer("Mathematik: Prozentrechnen", 4, 4, 4, 0, true)
	thursday := "Mathematik: Prozentrechnen (Do 13:30–14:30)"
	enrolled, err := s.svc.Enrol(lukas, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: afternoon})
	if err != nil || !strings.Contains(outside(enrolled.Plan), "Mo Nachmittag: "+title+"; Do Nachmittag: "+thursday) {
		t.Fatalf("the answer of an enrolment: %q, %v", outside(enrolled.GetPlan()), err)
	}
	gone, err := s.svc.Withdraw(lukas, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: leo, EnrolmentId: enrolled.Enrolment.Id})
	if err != nil || outside(gone.Plan) != "Mo Nachmittag: "+title {
		t.Fatalf("the answer of a removal: %q, %v", outside(gone.GetPlan()), err)
	}
	back, err := s.svc.RestoreEnrolments(lukas, &epochsv1.RestoreEnrolmentsRequest{IdempotencyKey: key(), StudentId: leo, RemovalId: gone.RemovalId})
	if err != nil || !strings.Contains(outside(back.Plan), "Mo Nachmittag: "+title+"; Do Nachmittag: "+thursday) {
		t.Fatalf("the answer of an undo: %q, %v", outside(back.GetPlan()), err)
	}
	if gone, err = s.svc.Withdraw(lukas, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: leo, EnrolmentId: enrolled.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	sent, err := s.svc.SubmitPlan(lukas, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: leo, EpochId: gone.Plan.EpochId})
	if err != nil || outside(sent.Plan) != "Mo Nachmittag: "+title {
		t.Fatalf("the answer of the submission: %q, %v", outside(sent.GetPlan()), err)
	}
	view, err := coach.GetCoacheePlan(lukas, &epochsv1.GetCoacheePlanRequest{StudentId: leo})
	if err != nil || outside(view.Plan) != "Mo Nachmittag: "+title {
		t.Errorf("the coach's plan: %q, %v", outside(view.GetPlan()), err)
	}
	teacher := plans.NewTeacherService(s.svc)
	week, err := teacher.GetStudentWeekPlan(s.as(s.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`)), &epochsv1.GetStudentWeekPlanRequest{StudentId: leo})
	if err != nil || outside(week.Plan.View.Plan) != "Mo Nachmittag: "+title {
		t.Errorf("another teacher's view: %v", err)
	}
	// A new timetable in the middle of the epoch: one Monday outside is enough, a stretch without a Monday is none.
	hooks.SetPresence(attends{periods: []halfdays.Period{
		{From: epochStart, To: day(2026, time.November, 3), Attends: halfdays.All},
		{From: day(2026, time.November, 3), To: day(2026, time.November, 9), Attends: half(t, mornings)}, // Tuesday to Sunday
		{From: day(2026, time.November, 9), To: epochEnd, Attends: halfdays.All},
	}})
	if got := read(lukas); got != "" {
		t.Errorf("no Monday outside: %s", got)
	}
	hooks.SetPresence(attends{periods: []halfdays.Period{{From: epochStart, To: day(2026, time.October, 27), Attends: half(t, mornings)}}})
	if got := read(lukas); got == "" {
		t.Error("the first Monday is outside")
	}
	// The one Monday outside is a school holiday: nobody misses the module that day. With the next Monday outside as well it counts.
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO school_holidays (academic_year_id, name, first_day, last_day)
		SELECT academic_year_id, 'Brückentag', '2026-11-09', '2026-11-10' FROM academic_years WHERE period @> '2026-11-09'::date`); err != nil {
		t.Fatal(err)
	}
	for to, want := range map[time.Time]string{day(2026, time.November, 16): "", day(2026, time.November, 17): "Mo Nachmittag: " + title} {
		hooks.SetPresence(attends{periods: []halfdays.Period{{From: day(2026, time.November, 9), To: to, Attends: half(t, mornings)}}})
		if got := read(lukas); got != want {
			t.Errorf("outside to %s with a holiday: %q", to.Format(time.DateOnly), got)
		}
	}
	// The border of the half-days is the school's *Mittag*: with a noon after the module it lies in the morning, which Leo attends.
	if _, err := s.pool.Exec(context.Background(), `UPDATE school_settings SET noon = '15:45'`); err != nil {
		t.Fatal(err)
	}
	hooks.SetPresence(attends{periods: []halfdays.Period{{From: epochStart, To: epochEnd, Attends: half(t, mornings)}}})
	if got := read(lukas); got != "" {
		t.Errorf("a module that ends at noon: %q", got)
	}
	hooks.SetPresence(attends{err: errors.New("broken")})
	_, err = s.svc.GetPlan(lukas, &epochsv1.GetPlanRequest{StudentId: leo})
	if code(err) != codes.Internal {
		t.Errorf("the half-days cannot be read: %v", err)
	}
	if _, err = coach.GetCoacheePlan(lukas, &epochsv1.GetCoacheePlanRequest{StudentId: leo}); code(err) != codes.Internal {
		t.Errorf("the half-days cannot be read: %v", err)
	}
}

// UJ-02.E37 (Go): a change of the half-days names the modules outside the new ones, only from its first day on, in the reader's
// language; a student without a module with a time has no line. UJ-02.S38 (Go): the starts of the epochs.
func TestHalfDays_effects(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`)
	lukas := s.as(s.id(`SELECT user_id::text FROM users WHERE last_name = 'Meier' AND first_name = 'Lukas'`))
	to := func(from time.Time, week halfdays.Mask, l i18n.Locale) halfdays.Change {
		return halfdays.Change{StudentID: leo, Weeks: []halfdays.Week{{From: from, To: day(2027, time.July, 3), Before: halfdays.All, After: week}}, Locale: l}
	}
	epochStart, mornings := day(2026, time.October, 26), half(t, "1111100000")
	change := to(epochStart, mornings, i18n.DeCH)
	if got, err := (plans.HalfDays{}).HalfDayEffects(ctx, s.pool, time.Time{}, change); err != nil || got != nil {
		t.Fatalf("Leo has no module: %+v, %v", got, err)
	}
	for _, o := range []string{s.offer("Mathematik: Prozentrechnen", 1, 4, 5, 0, true), s.offer("Mathematik: Prozentrechnen", 2, 1, 1, 0, true)} {
		if _, err := s.svc.Enrol(lukas, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: leo, OfferingId: o}); err != nil {
			t.Fatal(err)
		}
	}
	line := func(c halfdays.Change) string {
		t.Helper()
		got, err := (plans.HalfDays{}).HalfDayEffects(ctx, s.pool, time.Time{}, c)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 {
			return ""
		}
		return got[0].Title + ": " + got[0].Text
	}
	if got := line(change); got != "Module: Mathematik: Prozentrechnen (Mo 13:30–15:45) liegt danach ausserhalb der Halbtage." {
		t.Errorf("one outside: %s", got)
	}
	if got := line(to(epochStart, half(t, "0000000001"), i18n.En)); got != "Modules: Mathematik: Prozentrechnen (Mon 13:30–15:45), Mathematik: Prozentrechnen (Tue 08:30–09:30) then lie outside the half-days." {
		t.Errorf("both outside: %s", got)
	}
	if got := line(to(epochStart, halfdays.All, i18n.DeCH)); got != "Module: Kein Modul liegt ausserhalb der Halbtage." {
		t.Errorf("none outside: %s", got)
	}
	// Only a later week of the change leaves the afternoon out: the module is named all the same.
	later := to(epochStart, halfdays.All, i18n.DeCH)
	later.Weeks[0].To = day(2026, time.November, 9)
	later.Weeks = append(later.Weeks, halfdays.Week{From: day(2026, time.November, 9), To: day(2027, time.July, 3), Before: halfdays.All, After: mornings})
	if got := line(later); got != "Module: Mathematik: Prozentrechnen (Mo 13:30–15:45) liegt danach ausserhalb der Halbtage." {
		t.Errorf("outside from November on: %s", got)
	}
	// The last Monday of the epoch is the 14th of December: a change from the day after it on touches nothing of it.
	if got := line(to(day(2026, time.December, 15), mornings, i18n.DeCH)); got != "Module: Kein Modul liegt ausserhalb der Halbtage." {
		t.Errorf("after the last Monday: %s", got)
	}
	if got := line(to(day(2026, time.December, 19), mornings, i18n.DeCH)); got != "" {
		t.Errorf("after the epoch: %s", got)
	}

	for from, want := range map[string]string{"2026-10-19": "2026-10-26", "2026-10-26": "2026-10-26", "2030-01-01": ""} {
		d, _ := time.Parse(time.DateOnly, from)
		start, ok, err := (plans.HalfDays{}).NextEpochStart(ctx, s.pool, d)
		if err != nil || ok != (want != "") || (ok && start.Format(time.DateOnly) != want) {
			t.Errorf("the next epoch from %s: %v %v %v", from, start, ok, err)
		}
	}
	if _, err := s.pool.Exec(ctx, `ALTER TABLE epochs RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := (plans.HalfDays{}).NextEpochStart(ctx, s.pool, change.From()); err == nil {
		t.Error("the epochs cannot be read, and nobody says so")
	}
	if _, err := (plans.HalfDays{}).HalfDayEffects(ctx, s.pool, time.Time{}, change); err == nil {
		t.Error("the plans cannot be read, and nobody says so")
	}
}

// The epochs of the released school years, for the lists of core.
func TestHalfDays_epochs(t *testing.T) {
	s := newSite(t)
	got, err := plans.HalfDays{}.Epochs(context.Background(), s.pool, day(2026, 8, 1), day(2027, 7, 31))
	if err != nil || len(got) == 0 || got[0].ID == "" || got[0].Number != 1 || !got[0].Last.After(got[0].First) {
		t.Fatalf("%v, %v", got, err)
	}
	if one, err := (plans.HalfDays{}).Epochs(context.Background(), s.pool, got[0].Last, got[0].Last); err != nil || len(one) != 1 || one[0].ID != got[0].ID {
		t.Errorf("its last day: %v, %v", one, err)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (plans.HalfDays{}).Epochs(gone, s.pool, got[0].First, got[0].Last); err == nil {
		t.Error("no error without a database")
	}
}
