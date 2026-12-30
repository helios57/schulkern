package meals_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// absent is who is reported absent on which day, as the feature that keeps the absences tells it (presence.Source).
type absent map[time.Time]map[string]presence.Halves

func (a absent) Away(_ context.Context, _ presence.Querier, first, last time.Time, students []string) (out []presence.Span, err error) {
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		for id, halves := range a[day] {
			if slices.Contains(students, id) {
				out = append(out, presence.Span{StudentID: id, Day: day, Halves: halves, Why: presence.Absent, Since: day})
			}
		}
	}
	return out, nil
}

// school is the lunch with the absences on.
type school struct {
	*lunch
	away  absent
	hooks *presence.Hooks
	// other is a second child, where a test has one.
	other string
}

func newSchool(t *testing.T) *school {
	s := &school{lunch: newLunch(t), away: absent{}, hooks: &presence.Hooks{}}
	s.hooks.AddSource(s.away)
	s.svc.WithPresence(s.hooks)
	return s
}

// report makes a child absent for the halves of the days, or takes it back with none of them, as a report does: the fact in its transaction.
func (s *school) report(student string, halves presence.Halves, days ...*commonv1.LocalDate) {
	s.t.Helper()
	f := presence.AbsenceChanged{StudentID: student, ActorUserID: s.one(`SELECT user_id::text FROM users WHERE email = $1`, mirjam), At: s.clock.Now()}
	for _, d := range days {
		at := time.Date(int(d.Year), time.Month(d.Month), int(d.Day), 0, 0, 0, 0, time.UTC)
		if s.away[at] == nil {
			s.away[at] = map[string]presence.Halves{}
		}
		f.Days = append(f.Days, presence.DayChange{Day: at, Before: s.away[at][student], After: halves})
		s.away[at][student] = halves
	}
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		return s.svc.AbsenceChanged(context.Background(), tx, f)
	}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *school) preview(halves presence.Halves, days ...int) []presence.Effect {
	s.t.Helper()
	p := presence.AbsencePlan{StudentID: s.leo, Locale: i18n.DeCH}
	for _, d := range days {
		p.Days = append(p.Days, presence.DayChange{Day: time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC), After: halves})
	}
	out, err := meals.Absences{Presence: s.hooks}.AbsenceEffects(context.Background(), s.pool, s.clock.Now(), p)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *school) meal(who string, d *commonv1.LocalDate) *mealsv1.MealDay {
	s.t.Helper()
	return s.mealOf(who, s.leo, d)
}

func (s *school) mealOf(who, student string, d *commonv1.LocalDate) *mealsv1.MealDay {
	s.t.Helper()
	for _, x := range s.get(who, student).Days {
		if x.Day.Month == d.Month && x.Day.Day == d.Day {
			return x
		}
	}
	return nil
}

var (
	wholeDay = presence.Whole
	morning  = presence.Halves{Morning: true}
	nothing  = presence.None
)

// UJ-03.S2, E4, E6: a whole day of absence takes the lunch away, a part of it does not, and it comes back with the child. What somebody
// cancelled by hand stays cancelled.
func TestAbsence_theLunchFollows(t *testing.T) {
	s := newSchool(t)
	s.subscribe(s.as(mirjam), s.leo, tueThu(christmas, day(2026, 11, 3)))
	s.clock.Set(at(2026, 11, 9, 7, 0))
	tue, wed, thu := day(2026, 11, 10), day(2026, 11, 11), day(2026, 11, 12)
	rows := func() string { return s.one(`SELECT count(*)::text FROM meal_day_overrides`) }
	expect := func(what string, tuesday, thursday mealsv1.MealDayState, eat int32) {
		t.Helper()
		if a, b, n := s.meal(mirjam, tue).State, s.meal(mirjam, thu).State, s.count(tue); a != tuesday || b != thursday || n != eat {
			t.Errorf("%s: Tuesday %v, Thursday %v, %d eat on Tuesday", what, a, b, n)
		}
		if bill := s.get(mirjam, s.leo).TotalRappen; bill != 13300 {
			t.Errorf("%s: the bill is %d", what, bill)
		}
	}
	// The lunch list hears of every absence: who sits at the table changes.
	events := s.one(`SELECT count(*)::text FROM domain_events WHERE type <> $1`, meals.EventList)
	s.report(s.leo, morning, tue)
	expect("a morning", on, on, 1)
	if s.one(`SELECT count(*)::text FROM domain_events WHERE type <> $1`, meals.EventList) != events {
		t.Error("nothing changed for the lunch, and still there is an event")
	}
	s.report(s.leo, wholeDay, tue, wed, thu)
	expect("the whole days", off, off, 0)
	if rows() != "2" {
		t.Errorf("%s rows, want one for each day with lunch", rows())
	}
	if m := s.meal(mirjam, tue); m.CanSignIn {
		t.Error("she can be signed in while she is absent")
	}
	_, err := s.svc.AddMeal(s.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: tue, Menu: veg})
	want(t, "signing in an absent child", err, codes.FailedPrecondition, "absent")
	_, err = s.svc.AddMeal(s.as(karin), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: wed, Menu: veg})
	want(t, "a single meal of an absent child", err, codes.FailedPrecondition, "absent")

	// Mirjam also cancels Thursday by hand; then Leo is expected again.
	if err := s.cancel(s.as(mirjam), s.leo, thu); err != nil {
		t.Fatal(err)
	}
	s.report(s.leo, nothing, tue, wed, thu)
	expect("back again", on, off, 1)
	if rows() != "1" {
		t.Errorf("%s rows left", rows())
	}
	// A day that was cancelled by hand before stays so through an absence.
	s.report(s.leo, wholeDay, thu)
	s.report(s.leo, nothing, thu)
	expect("cancelled before", on, off, 1)
	if s.one(`SELECT count(*)::text FROM notifications`) != "0" {
		t.Error("the lunch of an absence is a message of its own")
	}

	// After the cutoff: late, billed, and waived like any other; the waiver stays when she comes after all.
	s.clock.Set(at(2026, 11, 17, 8, 30))
	tue = day(2026, 11, 17)
	s.report(s.leo, wholeDay, tue)
	expect("after the cutoff", late, off, 0)
	if err := s.waive(s.as(thomas), tue, "x"); err != nil {
		t.Fatal(err)
	}
	s.report(s.leo, nothing, tue)
	if m := s.meal(mirjam, tue); m.State != late || !m.Waived {
		t.Errorf("waived, then expected again: %v", m)
	}
}

// A single meal that an absence takes away before the cutoff is not billed, after it is; it comes back with the child.
func TestAbsence_aSingleMeal(t *testing.T) {
	s := newSchool(t)
	fri := day(2026, 11, 13)
	if _, err := s.svc.AddMeal(s.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: fri, Menu: veg}); err != nil {
		t.Fatal(err)
	}
	expect := func(what string, state mealsv1.MealDayState, bill int64, eat int32) {
		t.Helper()
		if m, total, n := s.meal(mirjam, fri), s.get(mirjam, s.leo).TotalRappen, s.count(fri); m.GetState() != state || total != bill || n != eat {
			t.Errorf("%s: %v, %d Rappen, %d eat", what, m, total, n)
		}
	}
	s.report(s.leo, wholeDay, fri)
	expect("absent", off, 950, 0)
	s.report(s.leo, nothing, fri)
	expect("back", on, 950, 1)
	s.clock.Set(at(2026, 11, 13, 9, 0))
	s.report(s.leo, wholeDay, fri)
	expect("absent after the cutoff", late, 950, 0)
	s.clock.Set(at(2026, 11, 14, 0, 5))
	s.settle()
	expect("the day after", late, 950, 0)
}

// Absent in time, she is not billed for a single meal: it leaves the bill once, when the day is over, also when the line was exported, and no
// waiver credits it a second time. A cancellation by hand on top keeps the instant of the absence.
func TestAbsence_aSingleMealInTime(t *testing.T) {
	for _, exported := range []bool{false, true} {
		s := newSchool(t)
		fri := day(2026, 11, 13)
		if _, err := s.svc.AddMeal(s.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: fri, Menu: veg}); err != nil {
			t.Fatal(err)
		}
		if exported {
			s.exec(`UPDATE billable_lines SET consumed_at = '2026-11-03'`)
		}
		s.report(s.leo, wholeDay, fri)
		s.clock.Set(at(2026, 11, 13, 9, 0))
		if err := s.cancel(s.as(mirjam), s.leo, fri); err != nil {
			t.Fatal(err)
		}
		m := s.meal(mirjam, fri)
		if m.State != off || m.CancelledAt.AsTime().Equal(s.clock.Now()) {
			t.Errorf("exported %v: cancelled by hand after the cutoff: %v", exported, m)
		}
		if x := s.meal(thomas, fri); x.CanWaive {
			t.Errorf("exported %v: finance is offered a waiver of a meal that is not billed", exported)
		}
		want(t, "a waiver", s.waive(s.as(thomas), fri, "x"), codes.FailedPrecondition, "not_billed")
		if bill := s.get(mirjam, s.leo).TotalRappen; bill != 950 {
			t.Errorf("exported %v: on the day the bill is %d", exported, bill)
		}
		for range 2 {
			s.clock.Set(at(2026, 11, 14, 0, 5))
			s.settle()
		}
		if bill := s.get(mirjam, s.leo).TotalRappen; bill != 0 {
			t.Errorf("exported %v: when the day is over the bill is %d", exported, bill)
		}
		want(t, "a waiver afterwards", s.waive(s.as(thomas), fri, "x"), codes.FailedPrecondition, "not_billed")
	}
}

// The kitchen cooks for whoever is expected: a lunch that is booked after the report does not count either.
func TestAbsence_bookedAfterTheReport(t *testing.T) {
	s := newSchool(t)
	tue := day(2026, 11, 10)
	s.report(s.leo, wholeDay, tue)
	s.subscribe(s.as(mirjam), s.leo, tueThu(christmas, day(2026, 11, 3)))
	if n := s.count(tue); n != 0 {
		t.Errorf("%d eat on the day of the absence", n)
	}
	if n := s.count(day(2026, 11, 12)); n != 1 {
		t.Errorf("%d eat on the day after it", n)
	}
	if m := s.meal(mirjam, tue); m.State != off {
		t.Errorf("the family reads %v", m)
	}
	// Taken back, she eats, and the kitchen hears of it.
	s.exec(`DELETE FROM domain_events`)
	s.report(s.leo, nothing, tue)
	if m, n := s.meal(mirjam, tue), s.count(tue); m.State != on || n != 1 {
		t.Errorf("expected again: %v, %d eat", m, n)
	}
	if n := s.one(`SELECT count(*)::text FROM domain_events WHERE type = $1`, meals.EventKitchen); n != "1" {
		t.Errorf("%s events for the kitchen", n)
	}
}

// What the family reads before the report: which lunches go, which stay, and that the cutoff has passed.
func TestAbsence_preview(t *testing.T) {
	s := newSchool(t)
	if got := s.preview(wholeDay, 10); got != nil {
		t.Errorf("without lunch: %v", got)
	}
	s.subscribe(s.as(mirjam), s.leo, tueThu(christmas, day(2026, 11, 3)))
	s.clock.Set(at(2026, 11, 10, 8, 30))
	for _, c := range []struct {
		halves presence.Halves
		days   []int
		text   string
		late   bool
	}{
		{wholeDay, []int{11, 12}, "Abgemeldet: Do 12.11.2026.", false},
		{wholeDay, []int{10, 11, 12}, "Abgemeldet: Di 10.11.2026, Do 12.11.2026.", true},
		{morning, []int{10}, "Bleibt angemeldet, weil nur ein Teil des Tages fehlt: Di 10.11.2026. Wer dann nicht isst, meldet das Essen unter Mittagstisch ab.", false},
		{wholeDay, []int{12, 17, 19, 24, 26, 30}, "Abgemeldet: Do 12.11.2026, Di 17.11.2026, Do 19.11.2026, Di 24.11.2026, Do 26.11.2026.", false},
		{wholeDay, []int{10, 12, 17, 19, 24, 26, 31}, "Abgemeldet: Di 10.11.2026, Do 12.11.2026, Di 17.11.2026, Do 19.11.2026, Di 24.11.2026 und 2 weitere Tage.", true},
		{wholeDay, []int{11}, "", false},
	} {
		want := []presence.Effect{{Title: "Mittagstisch", Text: c.text}}
		if c.late {
			want[0].Warning = "Der Annahmeschluss des Mittagstischs (08:00) ist vorbei."
		}
		if c.text == "" {
			want = nil
		}
		if got := s.preview(c.halves, c.days...); len(got) != len(want) || len(got) == 1 && got[0] != want[0] {
			t.Errorf("%v on %v: %v, want %v", c.halves, c.days, got, want)
		}
	}
}

func (s *school) quiet() {
	s.exec(`DELETE FROM domain_events`)
	s.exec(`DELETE FROM notifications`)
}

const sandra = "sandra@example.ch"

// heard is what a guardian got since the last quiet: live events and notices.
func (s *school) heard(address string) string {
	return s.one(`SELECT (SELECT count(*) FROM domain_events e WHERE 'user:' || u.user_id = ANY(e.scopes)) || ' ' || (SELECT count(*) FROM notifications n WHERE n.user_id = u.user_id)
		FROM users u WHERE email = $1`, address)
}
