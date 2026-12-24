package meals_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/encoding/prototext"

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
	events := s.one(`SELECT count(*)::text FROM domain_events`)
	s.report(s.leo, morning, tue)
	expect("a morning", on, on, 1)
	if s.one(`SELECT count(*)::text FROM domain_events`) != events {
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

// restricted is Mael with lunch on Tuesday and Thursday, a single meal on Friday the 13th, and Reto, who pays and whom a pickup restriction names.
func restricted(t *testing.T) *school {
	s := newSchool(t)
	s.leo = s.student("Mael", "Wyss")
	s.subscribe(s.as(karin), s.leo, tueThu(christmas, day(2026, 11, 3)))
	if _, err := s.svc.AddMeal(s.as(karin), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: day(2026, 11, 13), Menu: veg}); err != nil {
		t.Fatal(err)
	}
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, g.guardian_id, 'Entscheid', '[2026-11-02,)', '2026-11-02' FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2`, s.leo, reto)
	s.quiet()
	return s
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

// view is the lunch as the guardian reads it, to compare before and after.
func (s *school) view(address string) string {
	s.t.Helper()
	out, err := prototext.MarshalOptions{}.Marshal(s.get(address, s.leo))
	if err != nil {
		s.t.Fatal(err)
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

// A guardian whom a pickup restriction names learns nothing of an absence of today or later, neither from the lunch and the bill nor from a waiver,
// a notice or a live event: all of it looks as planned. When the day is over he reads what is true, and what he does not pay (REQ-CUST-SAFE-012).
func TestAbsence_aRestrictedGuardian(t *testing.T) {
	for _, exported := range []bool{false, true} {
		s := restricted(t)
		if exported {
			s.exec(`UPDATE billable_lines SET consumed_at = '2026-11-03'`)
		}
		thu, fri := day(2026, 11, 12), day(2026, 11, 13)
		s.clock.Set(at(2026, 11, 12, 8, 30))
		planned := s.view(reto)
		same := func(what string) {
			t.Helper()
			if got := s.view(reto); got != planned {
				t.Errorf("exported %v, %s: Reto reads\n%s\nplanned was\n%s", exported, what, got, planned)
			}
			if got := s.heard(reto); got != "0 0" {
				t.Errorf("exported %v, %s: Reto heard %s", exported, what, got)
			}
		}
		s.report(s.leo, wholeDay, thu, fri)
		same("the absence")
		if m := s.meal(sandra, thu); m.State != late {
			t.Errorf("Sandra reads %v", m)
		}
		if _, err := s.svc.WaiveMeal(s.as(thomas), &mealsv1.WaiveMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: thu, Reason: "x", Message: "Bis bald."}); err != nil {
			t.Fatal(err)
		}
		same("the waiver")
		credits := func(want string) {
			t.Helper()
			if n := s.one(`SELECT count(*)::text FROM billable_lines WHERE kind = $1`, meals.LineGoodwill); n != want {
				t.Errorf("exported %v: %s credits of a waiver, want %s", exported, n, want)
			}
		}
		credits("0") // nothing of it can leave with an export
		_, err := s.svc.AddMeal(s.as(reto), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: thu, Menu: veg})
		if want(t, "signing in after the cutoff", err, codes.FailedPrecondition, "after_cutoff"); s.heard(reto) != "0 0" {
			t.Error("a refusal is heard")
		}
		if got := s.heard(sandra); got != "3 1" {
			t.Errorf("Sandra heard %s", got)
		}
		// He signs him in for a day on which he is planned already: nothing happens for anybody.
		rows := s.one(`SELECT string_agg(meal_date || ' ' || row_version || (absent_at IS NOT NULL), ',' ORDER BY meal_date) FROM meal_day_overrides`)
		if _, err := s.svc.AddMeal(s.as(reto), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: fri, Menu: veg}); err != nil {
			t.Errorf("signing in answers Reto %v", err)
		}
		same("signing in")
		if now := s.one(`SELECT string_agg(meal_date || ' ' || row_version || (absent_at IS NOT NULL), ',' ORDER BY meal_date) FROM meal_day_overrides`); now != rows || s.count(fri) != 0 {
			t.Errorf("the rows are %s, were %s", now, rows)
		}
		// The nightly run in between tells nothing either; it is Friday now, and Thursday is over.
		s.quiet()
		s.clock.Set(at(2026, 11, 13, 0, 10))
		s.settle()
		s.waivedLater()
		credits("1")
		if m := s.meal(reto, thu); m.State != late || !m.Waived {
			t.Errorf("exported %v: when Thursday is over Reto reads %v", exported, m)
		}
		if m := s.meal(reto, fri); m.State != on {
			t.Errorf("exported %v: Friday is still planned: %v", exported, m)
		}
		if got := s.get(reto, s.leo).TotalRappen; got != 13300 {
			t.Errorf("exported %v: without the waived meal, with the one of Friday, the bill is %d", exported, got)
		}
		if n := s.one(`SELECT count(*)::text FROM notifications WHERE position(convert_to('Bis bald.', 'UTF8') IN payload) > 0`); n != "1" {
			t.Errorf("exported %v: %s notices with the message", exported, n)
		}
		if n := s.one(`SELECT count(*)::text FROM meal_day_overrides WHERE waiver_message IS NOT NULL OR waiver_untold IS NOT NULL`); n != "0" {
			t.Errorf("exported %v: the message is kept in %s rows", exported, n)
		}
		if got := s.told(meals.KindWaived); got != "Reto" {
			t.Errorf("exported %v: told of the waiver when the day is over: %s", exported, got)
		}
		s.clock.Set(at(2026, 11, 14, 0, 10))
		s.settle()
		if m, bill := s.meal(reto, fri), s.get(reto, s.leo).TotalRappen; m.State != off || bill != 12350 {
			t.Errorf("exported %v: when Friday is over: %v, %d", exported, m, bill)
		}
	}
}

// What the restricted guardian cancels himself he reads as he did it, also when the absence is withdrawn; whoever may know reads the first of both
// instants. A single meal that he takes back in time is gone for everybody, as without an absence.
func TestAbsence_aRestrictedGuardianCancels(t *testing.T) {
	s := restricted(t)
	thu, fri := day(2026, 11, 12), day(2026, 11, 13)
	s.report(s.leo, wholeDay, thu, fri)
	s.clock.Set(at(2026, 11, 11, 18, 0))
	mine := s.clock.Now()
	for _, d := range []*commonv1.LocalDate{thu, fri} {
		if err := s.cancel(s.as(reto), s.leo, d); err != nil {
			t.Fatal(err)
		}
	}
	if m := s.meal(reto, thu); m.State != off || !m.CancelledAt.AsTime().Equal(mine) || !m.CanSignIn {
		t.Errorf("Reto reads %v", m)
	}
	if m := s.meal(sandra, thu); m.State != off || m.CancelledAt.AsTime().Equal(mine) || m.CanSignIn {
		t.Errorf("Sandra reads %v", m)
	}
	if a, b := s.meal(reto, fri), s.meal(sandra, fri); a != nil || b != nil {
		t.Errorf("the single meal: Reto reads %v, Sandra %v", a, b)
	}
	if bill := s.get(reto, s.leo).TotalRappen; bill != 13300 {
		t.Errorf("the bill is %d", bill)
	}
	s.report(s.leo, nothing, thu)
	for _, who := range []string{reto, sandra} {
		if m := s.meal(who, thu); m.State != off || !m.CancelledAt.AsTime().Equal(mine) {
			t.Errorf("expected again, %s reads %v", who, m)
		}
	}
	if _, err := s.svc.AddMeal(s.as(reto), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: thu, Menu: veg}); err != nil || s.count(thu) != 1 {
		t.Errorf("signed in again: %v, %d eat", err, s.count(thu))
	}
}

// Waived because of the absence, then cancelled by himself: he reads his own cancellation and nothing of the waiver, also when the absence is
// withdrawn.
func TestAbsence_aRestrictedGuardianCancelsAWaivedMeal(t *testing.T) {
	s := restricted(t)
	s.clock.Set(at(2026, 11, 11, 12, 0))
	thu := day(2026, 11, 12)
	s.report(s.leo, wholeDay, thu)
	if err := s.waive(s.as(thomas), thu, "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.cancel(s.as(reto), s.leo, thu); err != nil {
		t.Fatal(err)
	}
	for _, what := range []string{"while he is absent", "expected again"} {
		if m := s.meal(reto, thu); m.State != off || m.Waived || !m.CanSignIn {
			t.Errorf("%s Reto reads %v", what, m)
		}
		if m := s.meal(sandra, thu); m.State != off || !m.Waived {
			t.Errorf("%s Sandra reads %v", what, m)
		}
		s.report(s.leo, nothing, thu)
	}
}

// waivedLater runs the jobs that tell of a waiver when the day is over.
func (s *school) waivedLater() {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT payload FROM background_jobs WHERE kind = $1 AND run_at <= $2`, meals.JobWaived, s.clock.Now())
	if err != nil {
		s.t.Fatal(err)
	}
	payloads, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		s.t.Fatal(err)
	}
	for _, p := range payloads {
		if err := meals.WaivedNow(context.Background(), s.svc, p); err != nil {
			s.t.Fatal(err)
		}
	}
}
