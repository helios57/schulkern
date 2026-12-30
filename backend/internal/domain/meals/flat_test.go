package meals_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/billing"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// Who enters the weekdays and how the lunch is billed (slice 7B.6; REQ-CUST-OPS-003, REQ-CUST-OPS-004, REQ-CUST-OPS-014; UJ-03.S87, E87, E88).

// flat are the amounts of the flat rate of the story, with a single meal at the price.
func flat(single int64) *mealsv1.MealBilling {
	out := &mealsv1.MealBilling{}
	for n, p := range []int64{single, 4000, 7500, 10500, 13000, 15000} {
		staff := p / 2 / 5 * 5
		if n == 0 {
			staff = single
		}
		out.Rates = append(out.Rates, &mealsv1.MealFlatRate{Weekdays: int32(n), PriceRappen: p, StaffPriceRappen: staff})
	}
	return out
}

// nothingBilled are amounts of 0: the lunch costs nothing here.
func nothingBilled() *mealsv1.MealBilling {
	out := flat(0)
	for _, r := range out.Rates {
		r.PriceRappen, r.StaffPriceRappen = 0, 0
	}
	return out
}

const office = mealsv1.MealWeekdaysBy_MEAL_WEEKDAYS_BY_OFFICE

// bills saves the amounts from the month on.
func (l *lunch) bills(b *mealsv1.MealBilling, y, m int) error {
	l.t.Helper()
	set := l.settings()
	set.Billing = b
	_, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, BillingFrom: day(y, m, 1)})
	return err
}

// billed are the lines of a student: "FLAT:2027-02 7500" each, with the credits.
func (l *lunch) billed(student string) string {
	l.t.Helper()
	return l.one(`SELECT coalesce(string_agg(account_key || ' ' || amount_rappen, ', ' ORDER BY account_key, line_id), '') FROM billable_lines WHERE student_id = $1::uuid`, student)
}

func (l *lunch) leave(y, m int) {
	l.t.Helper()
	if err := pgx.BeginFunc(context.Background(), l.pool, func(tx pgx.Tx) error {
		_, err := billing.Take(context.Background(), tx, l.clock.Now(), billing.Selection{Feature: "meals", Month: time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)}, l.today())
		return err
	}); err != nil {
		l.t.Fatal(err)
	}
}

// goTo moves the clock to nine o'clock of the day and runs the night.
func (l *lunch) goTo(y, m, d int) {
	l.t.Helper()
	l.clock.Set(at(y, m, d, 9, 0))
	l.settle()
}

func (l *lunch) must(err error) {
	l.t.Helper()
	if err != nil {
		l.t.Fatal(err)
	}
}

// @UJ-03.E87
func TestFlatRate_aMonthCostsWhatItsFirstMealDaySays(t *testing.T) {
	l := newLunch(t)
	l.goTo(2027, 1, 12)
	leo, nora, mael := l.leo, l.student("Norah", "Keller"), l.student("Mael", "Wyss")
	l.subscribe(l.as(andrea), leo, tueThu(day(2027, 2, 2)))
	l.goTo(2027, 2, 2)
	if got := l.one(`SELECT text || ' · ' || calculation FROM billable_lines WHERE account_key = 'FLAT:2027-02'`); got != "Mittagstisch Pauschale Februar 2027 · 2 Wochentage · 02.02.2027 · 1 × CHF 75.00" {
		t.Errorf("the line reads %q", got)
	}
	// An added weekday, a cancelled day and a single Monday change nothing in the month.
	p := tueThu(day(2027, 2, 15))
	p.Weekdays = []int32{1, 2, 4}
	if _, err := l.change(andrea, leo, abo(l.get(andrea, leo), 0).SubscriptionId, p); err != nil {
		t.Fatal(err)
	}
	l.must(l.cancel(l.as(mirjam), leo, day(2027, 2, 9)))
	if _, err := l.svc.AddMeal(l.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: leo, Day: day(2027, 2, 8), Menu: veg}); err != nil {
		t.Fatal(err)
	}
	// She begins on the last meal day of February (then come holidays), he ends in the middle.
	l.subscribe(l.as(thomas), nora, tueThu(day(2027, 2, 18)))
	l.subscribe(l.as(thomas), mael, tueThu(day(2027, 2, 4)))
	if _, err := l.end(thomas, mael, 2027, 2, 4); err != nil {
		t.Fatal(err)
	}
	l.settle()
	if got := l.billed(nora) + "; " + l.billed(mael); got != "FLAT:2027-02 7500; FLAT:2027-02 7500" {
		t.Errorf("a month begun late and one ended early: %s", got)
	}
	// Absent for all of March: the month costs the same; the exported one is never changed.
	l.goTo(2027, 3, 1)
	for d := 1; d <= 31; d++ {
		_ = l.cancel(l.as(mirjam), leo, day(2027, 3, d))
	}
	if got := l.billed(leo); got != "FLAT:2027-02 7500, FLAT:2027-03 10500" {
		t.Errorf("February and March: %s", got)
	}
	l.leave(2027, 3)
	if _, err := l.end(thomas, leo, 2027, 2, 28); err != nil {
		t.Fatal(err)
	}
	l.settle()
	if got := l.billed(leo); got != "FLAT:2027-02 7500, FLAT:2027-03 10500" {
		t.Errorf("an exported month changed: %s", got)
	}
	// Only *Kulanz* takes it back, whole, once, with a reason; the family who pays is told.
	want(t, "without a reason", l.waive(l.as(thomas), day(2027, 3, 9), " "), codes.InvalidArgument, "reason_required")
	want(t, "the office", l.waive(l.as(andrea), day(2027, 3, 9), "x"), codes.PermissionDenied, "goodwill")
	l.must(l.waive(l.as(thomas), day(2027, 3, 9), "im Spital"))
	if got := l.billed(leo); got != "FLAT:2027-02 7500, FLAT:2027-03 10500, FLAT:2027-03 -10500" {
		t.Errorf("a month taken back: %s", got)
	}
	want(t, "twice", l.waive(l.as(thomas), day(2027, 3, 9), "x"), codes.FailedPrecondition, "not_billed")
	if got := l.told(meals.KindWaivedMonth); got != "Mirjam" {
		t.Errorf("told of the month: %s", got)
	}
	l.settle()
	if got := l.billed(leo); strings.Count(got, "FLAT:2027-03") != 2 {
		t.Errorf("the night billed the month again: %s", got)
	}

	// With amounts of 0 nothing is billed from the month on; the months before stay.
	l.must(l.bills(nothingBilled(), 2027, 4))
	before := l.billed(nora)
	l.goTo(2027, 4, 1)
	if after := l.billed(nora); after != before || before != "FLAT:2027-02 7500, FLAT:2027-03 7500" {
		t.Errorf("without amounts: %s, before %s", after, before)
	}
}

func (l *lunch) rules(address string) *mealsv1.MealRules {
	l.t.Helper()
	got, err := l.svc.GetFamilyMeals(l.as(address), &mealsv1.GetFamilyMealsRequest{})
	if err != nil {
		l.t.Fatal(err)
	}
	return got.Rules
}

// The change is planned: what is billed in advance for a month behind it follows, exported or not, and a change that is moved moves (UJ-03.E87).
func TestFlatRate_theChangeOfTheSetting(t *testing.T) {
	l := newLunch(t)
	l.goTo(2027, 1, 12)
	for name, err := range map[string]error{
		"a month that has begun": l.bills(flat(0), 2027, 1),
		"the day inside a month": func() error {
			set := l.settings()
			_, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, BillingFrom: day(2027, 3, 2)})
			return err
		}(),
		"a missing amount": func() error {
			b := flat(0)
			b.Rates = b.Rates[1:]
			return l.bills(b, 2027, 2)
		}(),
		"an odd amount": func() error {
			b := flat(0)
			b.Rates[2].PriceRappen = 7501
			return l.bills(b, 2027, 2)
		}(),
	} {
		code, message := map[string]codes.Code{"a month that has begun": codes.FailedPrecondition}[name], map[string]string{
			"a month that has begun": "first_month_past", "the day inside a month": "billing_from", "a missing amount": "rates", "an odd amount": "rates"}[name]
		if code == codes.OK {
			code = codes.InvalidArgument
		}
		want(t, name, err, code, message)
	}
	nora := l.student("Norah", "Keller")
	// A lunch that begins in March is billed in advance; what has not left follows the amounts.
	l.subscribe(l.as(thomas), nora, tueThu(day(2027, 3, 2)))
	more := flat(0)
	more.Rates[2].PriceRappen = 8000
	l.must(l.bills(more, 2027, 3))
	l.settle()
	if got := l.billed(nora); got != "FLAT:2027-03 8000" {
		t.Errorf("another amount from March: %s", got)
	}
	// Later by a month: March costs what it did before.
	set := l.settings()
	if set.Billing.ValidFrom.GetMonth() != 3 {
		t.Errorf("the form shows the change from %v", set.Billing.ValidFrom)
	}
	l.must(l.bills(set.Billing, 2027, 4))
	l.settle()
	if got := l.billed(nora); got != "FLAT:2027-03 7500" {
		t.Errorf("March after the change was moved: %s", got)
	}
	// A month that has left stays as it is.
	l.leave(2027, 3)
	l.must(l.bills(more, 2027, 3))
	l.settle()
	if got := l.billed(nora); got != "FLAT:2027-03 7500" {
		t.Errorf("March after it has left: %s", got)
	}
	// Saving the form as it stands moves nothing.
	l.save(func(*mealsv1.MealSettings) {})
	if set := l.settings(); set.Billing.ValidFrom.GetMonth() != 3 || len(set.Billing.Rates) != 6 {
		t.Errorf("after a save without a change: %v", set.Billing)
	}
	// The form of a plan says what a month costs, to who pays.
	q, err := l.svc.QuoteMeals(l.as(mirjam), &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: tueThu(day(2027, 1, 19))})
	if err != nil || q.FlatRappen != 7500 || q.FlatFrom.GetMonth() != 1 {
		t.Errorf("the quote: %v, %v", q, err)
	}
}

// A single meal is included for whoever has a subscription in the month; for others it costs the single price, and nothing at 0 (UJ-03.E88).
func TestFlatRate_singleMeals(t *testing.T) {
	l := newLunch(t)
	l.goTo(2027, 1, 12)
	l.must(l.bills(flat(950), 2027, 2))
	l.goTo(2027, 2, 1)
	nora := l.student("Norah", "Keller")
	l.subscribe(l.as(andrea), l.leo, tueThu(day(2027, 2, 2)))
	add := func(student string, d int) {
		t.Helper()
		if _, err := l.svc.AddMeal(l.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: student, Day: day(2027, 2, d), Menu: veg}); err != nil {
			t.Fatal(err)
		}
	}
	add(l.leo, 5)
	add(nora, 5)
	eats := func(address string, d int, guest mealsv1.MealMenu) {
		t.Helper()
		if _, err := l.staff().BookStaffMeals(l.as(address), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), Day: day(2027, 2, d), OwnMenu: veg, GuestMenu: guest, Guest: "Gast"}); err != nil {
			t.Fatal(err)
		}
	}
	eats(andrea, 5, veg)
	if got := l.billed(l.leo) + "; " + l.billed(nora); got != "FLAT:2027-02 7500; DAY:2027-02-05 950" {
		t.Errorf("the pupils: %s", got)
	}
	grownups := func() string {
		return l.one(`SELECT coalesce(string_agg(kind || ' ' || amount_rappen, ', ' ORDER BY kind, line_id), '') FROM billable_lines WHERE student_id IS NULL`)
	}
	if got := grownups(); got != "meals.guest 950, meals.staff 950" {
		t.Errorf("the staff and the guest: %s", got)
	}
	// With a subscription of its own later in the month the single meal is included after all.
	l.subscribe(l.as(andrea), nora, tueThu(day(2027, 2, 18)))
	if got := l.billed(nora); got != "FLAT:2027-02 7500" {
		t.Errorf("a subscription after the single meal: %s", got)
	}
	// Free from March on: no line, and a subscription is a lunch like any other.
	l.must(l.bills(nothingBilled(), 2027, 3))
	l.goTo(2027, 3, 1)
	eatsInMarch := func(d int) {
		t.Helper()
		if _, err := l.staff().BookStaffMeals(l.as(andrea), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), Day: day(2027, 3, d), OwnMenu: veg, GuestMenu: veg, Guest: "Gast"}); err != nil {
			t.Fatal(err)
		}
	}
	eatsInMarch(11)
	if got := grownups(); got != "meals.guest 950, meals.staff 950" {
		t.Errorf("free meals: %s", got)
	}
	mael := l.student("Mael", "Wyss")
	l.subscribe(l.as(andrea), mael, tueThu(day(2027, 3, 2)))
	if got := l.billed(mael); got != "" {
		t.Errorf("without amounts: %s", got)
	}
	if s := l.get(mirjam, l.leo); len(s.Subscriptions) != 1 {
		t.Errorf("the lunch goes on: %v", s)
	}
}

// Only the office enters the weekdays: a guardian chooses the menu, and cancels and adds single days (UJ-03.S87, E87).
func TestWeekdaysByTheOffice(t *testing.T) {
	l := newLunch(t)
	l.exec(`UPDATE school_settings SET phone = '+41260000100'`)
	l.goTo(2027, 1, 12)
	l.save(func(s *mealsv1.MealSettings) { s.WeekdaysBy = office })
	if r := l.rules(mirjam); !r.WeekdaysByOffice || r.OfficePhone != "+41260000100" {
		t.Errorf("the rules: %v", r)
	}
	plan := tueThu(day(2027, 1, 19))
	_, err := l.svc.SubscribeMeals(l.as(mirjam), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: plan})
	want(t, "a subscription", err, codes.FailedPrecondition, "weekdays_office")
	_, err = l.svc.QuoteMeals(l.as(mirjam), &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: plan})
	want(t, "its quote", err, codes.FailedPrecondition, "weekdays_office")
	l.subscribe(l.as(andrea), l.leo, plan)
	s := l.get(mirjam, l.leo)
	id := abo(s, 0).SubscriptionId
	if s.MayWeekdays || len(s.EndDays) != 0 {
		t.Errorf("what the page offers: %v", s)
	}
	other := tueThu(day(2027, 1, 25))
	other.Weekdays = []int32{1, 2, 4}
	_, err = l.change(mirjam, l.leo, id, other)
	want(t, "a weekday more", err, codes.FailedPrecondition, "weekdays_office")
	_, err = l.end(mirjam, l.leo, 2027, 1, 31)
	want(t, "the end", err, codes.FailedPrecondition, "weekdays_office")
	want(t, "taking it back", l.withdraw(mirjam, id), codes.FailedPrecondition, "weekdays_office")

	// The menu is hers, also taking that change back, and so are the single days.
	menu := tueThu(day(2027, 1, 26))
	menu.Menu = mealsv1.MealMenu_MEAL_MENU_STANDARD
	changed, err := l.change(mirjam, l.leo, id, menu)
	if err != nil || len(changed.Subscriptions) != 2 || !abo(changed, 1).CanWithdraw || abo(changed, 0).CanWithdraw {
		t.Fatalf("another menu: %v, %v", changed, err)
	}
	l.must(l.withdraw(mirjam, abo(changed, 1).SubscriptionId))
	l.must(l.cancel(l.as(mirjam), l.leo, day(2027, 1, 19)))
	_, err = l.svc.AddMeal(l.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: l.leo, Day: day(2027, 1, 19), Menu: veg})
	l.must(err)
}
