package meals_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The weekly lunch of the staff (slice 7B.6; REQ-CUST-OPS-014; UJ-03.S90, E87).

func (l *lunch) user(address string) string {
	return l.one(`SELECT user_id::text FROM users WHERE email = $1`, address)
}

// weekly enters the weekly lunch of a person as the caller, with the subscriptions she has now.
func (l *lunch) weekly(address, person string, first *commonv1.LocalDate, weekdays ...int32) error {
	l.t.Helper()
	var seen []string
	for _, s := range l.own(address, person).Subscriptions {
		seen = append(seen, s.SubscriptionId)
	}
	_, err := l.staff().SaveStaffSubscription(l.as(address), &mealsv1.SaveStaffSubscriptionRequest{IdempotencyKey: key(), PersonId: person, Weekdays: weekdays, Menu: veg, FirstDay: first, SeenSubscriptionIds: seen})
	return err
}

func (l *lunch) own(address, person string) *mealsv1.GetMyStaffMealsResponse {
	l.t.Helper()
	out, err := l.staff().GetMyStaffMeals(l.as(address), &mealsv1.GetMyStaffMealsRequest{PersonId: person})
	if err != nil {
		l.t.Fatal(err)
	}
	return out
}

func (l *lunch) without(address, person string, d *commonv1.LocalDate) error {
	_, err := l.staff().CancelStaffMeal(l.as(address), &mealsv1.CancelStaffMealRequest{IdempotencyKey: key(), PersonId: person, Day: d})
	return err
}

func (l *lunch) eats(address, person string, d *commonv1.LocalDate) error {
	_, err := l.staff().BookStaffMeals(l.as(address), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), PersonId: person, Day: d, OwnMenu: veg})
	return err
}

func (l *lunch) grownups() string {
	return l.one(`SELECT coalesce(string_agg(account_key || ' ' || quantity || ' ' || amount_rappen, ', ' ORDER BY account_key, line_id), '') FROM billable_lines WHERE student_id IS NULL`)
}

// staffPlan is the staff plan as the app serves it, with the lunch following it.
func (l *lunch) staffPlan() *onsite.Service {
	hooks := onsite.NewHooks(&presence.Hooks{})
	hooks.AddFollower(l.svc.StaffAway)
	return onsite.NewService(l.pool, l.clock, quiet(), nil).WithHooks(hooks)
}

var allParts = []corev1.DayPart{corev1.DayPart_DAY_PART_MORNING, corev1.DayPart_DAY_PART_MIDDAY, corev1.DayPart_DAY_PART_AFTERNOON}

func TestWeekly_theOfficeEntersHeCancelsAndIsAway(t *testing.T) {
	l := newLunch(t)
	l.save(func(s *mealsv1.MealSettings) { s.WeekdaysBy = office })
	his := l.user(lukas)
	want(t, "his own weekdays", l.weekly(lukas, "", day(2026, 11, 10), 2, 4), codes.FailedPrecondition, "weekdays_office")
	want(t, "the weekdays of a colleague", func() error {
		_, err := l.staff().SaveStaffSubscription(l.as(lukas), &mealsv1.SaveStaffSubscriptionRequest{IdempotencyKey: key(), PersonId: l.user(elena), Weekdays: []int32{2}, Menu: veg, FirstDay: day(2026, 11, 10)})
		return err
	}(), codes.PermissionDenied, "person")
	l.must(l.weekly(andrea, his, day(2026, 11, 10), 2, 4))
	if l.told(meals.KindWeekly) != "Lukas" || l.one(`SELECT after_value FROM admin_audit_log WHERE action = 'STAFF_LUNCH_SAVED'`) != "days=2,4; from=2026-11-10" {
		t.Error("he and the audit trail hear of it")
	}
	// The month in advance, one line at the staff price: 10, 12, 17, 19, 24 and 26 November.
	if got := l.grownups(); got != "MONTH:2026-11 6 2850" {
		t.Errorf("November: %s", got)
	}
	mine := l.own(lukas, "")
	if mine.MayWeekdays || len(mine.Subscriptions) != 1 || len(mine.Days) == 0 || !mine.Days[0].Weekly || !mine.Days[0].Open || mine.Days[0].AmountRappen != 475 {
		t.Errorf("his page: %v", mine)
	}

	// He takes Thursday out himself and adds the Friday, before the cutoff.
	l.must(l.without(lukas, "", day(2026, 11, 12)))
	l.must(l.without(lukas, "", day(2026, 11, 12)))
	l.must(l.eats(lukas, "", day(2026, 11, 13)))
	if a, b, c := l.count(day(2026, 11, 10)), l.count(day(2026, 11, 12)), l.count(day(2026, 11, 13)); a != 1 || b != 0 || c != 1 {
		t.Errorf("the kitchen counts %d, %d, %d", a, b, c)
	}
	if got := l.grownups(); got != "DAY:2026-11-13 1 475, MONTH:2026-11 5 2375" {
		t.Errorf("a day out and a day more: %s", got)
	}
	want(t, "a day without lunch", l.without(lukas, "", day(2026, 11, 11)), codes.FailedPrecondition, "no_meal")
	want(t, "twice", l.eats(lukas, "", day(2026, 11, 10)), codes.FailedPrecondition, "already_booked")

	// Away in the staff plan for a week: the kitchen does not count him, nothing is billed, and he cannot be signed in; without the absence all is back.
	plan := l.staffPlan()
	away, err := plan.SaveStaffAbsence(l.as(andrea), &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), PersonId: his, FirstDay: day(2026, 11, 16), LastDay: day(2026, 11, 20), Parts: allParts})
	if err != nil {
		t.Fatal(err)
	}
	if l.count(day(2026, 11, 17))+l.count(day(2026, 11, 19)) != 0 || l.grownups() != "DAY:2026-11-13 1 475, MONTH:2026-11 3 1425" {
		t.Errorf("away: %s", l.grownups())
	}
	want(t, "a meal while away", l.eats(lukas, "", day(2026, 11, 18)), codes.FailedPrecondition, "away")
	if _, err := plan.RemoveStaffAbsence(l.as(andrea), &corev1.RemoveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: away.Id, ExpectedVersion: away.Version}); err != nil {
		t.Fatal(err)
	}
	if l.count(day(2026, 11, 17)) != 1 || l.grownups() != "DAY:2026-11-13 1 475, MONTH:2026-11 5 2375" {
		t.Errorf("back: %s", l.grownups())
	}

	// After the cutoff the day leaves the count and stays billed; the office signs him in again all the same.
	l.clock.Set(at(2026, 11, 17, 8, 30))
	l.must(l.without(lukas, "", day(2026, 11, 17)))
	want(t, "after the cutoff", l.eats(lukas, "", day(2026, 11, 17)), codes.FailedPrecondition, "after_cutoff")
	if l.count(day(2026, 11, 17)) != 0 || l.grownups() != "DAY:2026-11-13 1 475, MONTH:2026-11 5 2375" {
		t.Errorf("cancelled late: %s", l.grownups())
	}
	l.must(l.eats(andrea, his, day(2026, 11, 17)))
	if l.count(day(2026, 11, 17)) != 1 {
		t.Error("the office signed him in")
	}

	// Another plan from a day on; a form that was opened before it is refused.
	want(t, "a stale form", func() error {
		_, err := l.staff().SaveStaffSubscription(l.as(andrea), &mealsv1.SaveStaffSubscriptionRequest{IdempotencyKey: key(), PersonId: his, Weekdays: []int32{1}, Menu: veg, FirstDay: day(2026, 11, 24)})
		return err
	}(), codes.Aborted, "stale")
	l.must(l.weekly(andrea, his, day(2026, 11, 24), 5))
	if s := l.own(andrea, his).Subscriptions; len(s) != 2 || s[0].LastDay.GetDay() != 23 || s[1].Weekdays[0] != 5 {
		t.Errorf("a planned change: %v", s)
	}
	l.must(l.weekly(andrea, his, day(2026, 11, 24)))
	if s := l.own(andrea, his).Subscriptions; len(s) != 1 || l.count(day(2026, 11, 27)) != 0 {
		t.Errorf("ended: %v", s)
	}
	for _, x := range []struct{ before, after, text string }{
		{"", "2,4", "Du bist ab Di 10.11.2026 jede Woche für das Mittagessen angemeldet: Dienstag, Donnerstag."},
		{"2,4", "5", "Dein Mittagessen ändert ab Di 10.11.2026: Freitag statt Dienstag, Donnerstag."},
		{"5", "", "Dein wöchentliches Mittagessen endet, ab Di 10.11.2026 bist du nicht mehr angemeldet."},
	} {
		got := meals.Renderers()[meals.KindWeekly].Render(i18n.DeCH, notify.View{Kind: meals.KindWeekly, Params: notify.Params{Before: x.before, After: x.after, Subject: "2026-11-10"}})
		if got.What != x.text || got.Link != "/meals/staff" {
			t.Errorf("the notice: %+v", got)
		}
	}
}

// Somebody of the staff plan without a login: only the office keeps her lunch, and the cost centre pays it (REQ-CUST-OPS-014).
func TestWeekly_withoutALogin(t *testing.T) {
	l := newLunch(t)
	mia := l.one(`INSERT INTO staff_members (first_name, last_name, last_day, updated_at) VALUES ('Mia', 'Praktikum', '2026-11-30', '2026-11-02') RETURNING member_id::text`)
	l.must(l.weekly(andrea, mia, day(2026, 11, 9), 1, 2))
	if got := l.own(andrea, mia); !got.WithoutLogin || got.Name != "Mia Praktikum" {
		t.Errorf("her lunch: %v", got)
	}
	want(t, "read by a colleague", func() error {
		_, err := l.staff().GetMyStaffMeals(l.as(lukas), &mealsv1.GetMyStaffMealsRequest{PersonId: mia})
		return err
	}(), codes.PermissionDenied, "person")
	want(t, "nobody of the staff", func() error {
		_, err := l.staff().GetMyStaffMeals(l.as(andrea), &mealsv1.GetMyStaffMealsRequest{PersonId: l.leo})
		return err
	}(), codes.NotFound, "person")
	l.must(l.without(andrea, mia, day(2026, 11, 9)))
	l.must(l.eats(andrea, mia, day(2026, 11, 13)))
	if got := l.grownups(); got != "DAY:2026-11-13 1 475, MONTH:2026-11 6 2850" {
		t.Errorf("billed: %s", got)
	}
	if got := l.one(`SELECT string_agg(DISTINCT cost_centre || ' ' || (debtor_user_id IS NULL) || ' ' || (source_id = $1::uuid), ',') FROM billable_lines`, mia); got != "Verpflegung true true" {
		t.Errorf("who pays: %s", got)
	}
	over, err := l.staff().GetStaffMealOverview(l.as(thomas), &mealsv1.GetStaffMealOverviewRequest{})
	if err != nil || over.MayEnter || len(over.Meals) != 1 || over.Meals[0].CostCentre != "Verpflegung" || over.Meals[0].AmountRappen != 475 {
		t.Fatalf("the overview: %v, %v", over, err)
	}
	for _, p := range over.People {
		if p.PersonId == mia && (!p.WithoutLogin || p.AmountRappen != 2850 || len(p.Subscriptions) != 1) {
			t.Errorf("her row: %v", p)
		}
	}
	// After her last day nobody counts her, and the night ends the lunch.
	if l.count(day(2026, 11, 30)) != 1 || l.count(day(2026, 12, 1)) != 0 {
		t.Error("the kitchen counts her until her last day")
	}
	l.goTo(2026, 12, 1)
	if got := l.one(`SELECT last_day::text FROM staff_subscriptions`); got != "2026-11-30" {
		t.Errorf("her lunch ends on %s", got)
	}
}

// With the flat rate a member of the staff pays her own amount for the month, whatever she cancels, and a colleague who enters her weekdays herself may.
func TestWeekly_flatRate(t *testing.T) {
	l := newLunch(t)
	l.must(l.bills(flat(950), 2026, 12))
	want(t, "a first day that is over", l.weekly(lukas, "", day(2026, 11, 2), 2, 4), codes.FailedPrecondition, "first_day_past")
	l.must(l.weekly(lukas, "", day(2026, 11, 24), 2, 4))
	if l.told(meals.KindWeekly) != "" {
		t.Error("what she enters herself is told to nobody")
	}
	l.goTo(2026, 12, 1)
	l.must(l.without(lukas, "", day(2026, 12, 8)))
	if got := l.grownups(); got != "FLAT:2026-12 1 3750, MONTH:2026-11 2 950" {
		t.Errorf("December: %s", got)
	}
	if got := l.own(lukas, ""); got.StaffPriceRappen != 0 || got.Days[0].AmountRappen != 0 || got.GuestPriceRappen != 950 {
		t.Errorf("what a single meal costs him: %v", got)
	}
	// The month has left: what changes in it later changes no line.
	l.exec(`UPDATE billable_lines SET consumed_at = now() WHERE account_key = 'FLAT:2026-12'`)
	l.must(l.weekly(lukas, "", day(2026, 12, 7), 1))
	l.settle()
	if got := l.grownups(); !strings.HasPrefix(got, "FLAT:2026-12 1 3750, MONTH") {
		t.Errorf("an exported month: %s", got)
	}
	if n := len(must(onsite.Workers(context.Background(), l.pool, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)))); n < 5 {
		t.Errorf("%d people work here", n)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
