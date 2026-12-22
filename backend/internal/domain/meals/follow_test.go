package meals_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// REQ-CUST-OPS-003: a child who changes to a class of another site eats there from that day on; the office is told, and also which weekday
// has no lunch there. A site that staff chose stays.
func TestFollow_theSiteOfTheClass(t *testing.T) {
	l := newLunch(t)
	spielhausen, lernwil := l.sites() // Spielhausen: Monday, Tuesday, Thursday; Lernwil: Monday, Tuesday, Friday
	rec := l.record(spielhausen, lernwil)
	l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	nora := l.student("Norah", "Keller")
	l.subscribe(l.as(thomas), nora, &mealsv1.MealPlan{Weekdays: []int32{friday}, Menu: veg, Period: month, FirstDay: day(2026, 11, 6), SiteId: lernwil})
	if err := l.add(mirjam, l.leo, 23, veg); err != nil {
		t.Fatal(err)
	}
	// Leo changes to the Basisstufe, at Lernwil, on Monday the 16th; the office enters it on the 10th.
	l.clock.Set(at(2026, 11, 10, 9, 0))
	l.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-16') WHERE student_id = $1::uuid`, l.leo)
	l.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2026-11-16,)', 4, class_id FROM classes WHERE name = 'Basisstufe' LIMIT 1`, l.leo)
	l.settle()
	l.balanced(rec, "after the move")
	kitchen := func(site string, d int) string {
		t.Helper()
		out, err := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 11, d), SiteId: site})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, g := range out.Guests {
			names = append(names, g.Name)
		}
		return strings.Join(names, ", ")
	}
	for _, c := range []struct {
		site string
		day  int
		want string
	}{{spielhausen, 12, "Leo Keller"}, {spielhausen, 17, ""}, {lernwil, 17, "Leo Keller"}, {lernwil, 23, "Leo Keller"}, {spielhausen, 19, ""}, {lernwil, 19, ""}, {lernwil, 20, "Norah Keller"}} {
		if got := kitchen(c.site, c.day); got != c.want {
			t.Errorf("the %d at %q: %q, want %q", c.day, c.site, got, c.want)
		}
	}
	if got := l.told(meals.KindMoved); !strings.Contains(got, "Andrea") || !strings.Contains(got, "Karin") {
		t.Errorf("told: %q", got)
	}
	text := meals.Renderers()[meals.KindMoved].Render(i18n.DeCH, notify.View{Kind: meals.KindMoved, Student: &notify.Student{FirstName: "Leo"},
		Params: notify.Params{After: "Lernwil", Subject: "2026-11-16", Before: "4"}}).What
	if text != "Leo isst ab Mo 16.11.2026 am Standort Lernwil, dem Standort der neuen Klasse. Dort gibt es an diesen Tagen kein Mittagessen: Donnerstag." {
		t.Errorf("the notice reads %q", text)
	}
	// The next night says nothing new.
	before := l.one(`SELECT count(*)::text FROM notifications`)
	l.settle()
	if after := l.one(`SELECT count(*)::text FROM notifications`); after != before {
		t.Errorf("%s notices, want %s", after, before)
	}
	list, err := l.svc.ListMealSubscriptions(l.as(thomas), &mealsv1.ListMealSubscriptionsRequest{})
	if err != nil || len(list.Rows) != 2 || len(list.Rows[0].Subscription.NotServedWeekdays) != 0 {
		t.Fatalf("the list while he eats at Spielhausen: %v, %v", list, err)
	}
	l.clock.Set(at(2026, 11, 16, 9, 0))
	if st := l.get(thomas, l.leo); len(abo(st, 0).NotServedWeekdays) != 1 || abo(st, 0).NotServedWeekdays[0] != thursday || abo(st, 0).SiteId != lernwil {
		t.Errorf("Leo for the office: %v", st)
	}
	if st := l.get(mirjam, l.leo); len(abo(st, 0).NotServedWeekdays) != 0 {
		t.Errorf("the office's hint for Mirjam: %v", abo(st, 0).NotServedWeekdays)
	}
	if st := l.get(thomas, nora); abo(st, 0).SiteId != lernwil {
		t.Errorf("the site that Thomas chose for Nora: %v", abo(st, 0))
	}
}

// A move that is planned with the class is no booking of its own: nobody takes it back, and the end goes with it.
func TestFollow_aComingMoveIsNoPlannedChange(t *testing.T) {
	l := newLunch(t)
	_, lernwil := l.sites()
	first := abo(l.subscribe(l.as(mirjam), l.leo, &mealsv1.MealPlan{Weekdays: []int32{monday, tuesday}, Menu: veg, Period: month, FirstDay: day(2026, 11, 3)}), 0).SubscriptionId
	l.clock.Set(at(2026, 11, 10, 9, 0))
	l.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-01') WHERE student_id = $1::uuid`, l.leo)
	l.exec(`INSERT INTO student_enrollments (student_id, class_id, coach_user_id, grade, active_period)
		SELECT e.student_id, (SELECT class_id FROM classes WHERE site_id = $2::uuid LIMIT 1), e.coach_user_id, e.grade, daterange('2027-01-01', '2027-07-03')
		FROM student_enrollments e WHERE e.student_id = $1::uuid`, l.leo, lernwil)
	l.settle()
	for _, who := range []string{mirjam, thomas} {
		st := l.get(who, l.leo)
		if len(st.Subscriptions) != 2 || st.Subscriptions[1].SiteId != lernwil || st.Subscriptions[1].CanWithdraw {
			t.Errorf("%s: the move: %v", who, st.Subscriptions)
		}
	}
	// A change of the menu from January on is one, and it is taken back alone.
	plan := &mealsv1.MealPlan{Weekdays: []int32{monday, tuesday}, Menu: mealsv1.MealMenu_MEAL_MENU_VEGAN, Period: month, FirstDay: day(2027, 1, 1)}
	st, err := l.change(mirjam, l.leo, abo(l.get(mirjam, l.leo), 1).SubscriptionId, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Subscriptions) != 2 || !st.Subscriptions[1].CanWithdraw {
		t.Fatalf("vegan from January on: %v", st.Subscriptions)
	}
	if err := l.withdraw(mirjam, st.Subscriptions[1].SubscriptionId); err != nil {
		t.Fatal(err)
	}
	if st = l.get(mirjam, l.leo); len(st.Subscriptions) != 2 || st.Subscriptions[0].SubscriptionId != first || st.Subscriptions[1].SiteId != lernwil || st.Subscriptions[1].Menu != veg {
		t.Errorf("taken back: %v", st.Subscriptions)
	}
}

// A subscription that has not begun can be taken back: by a guardian until a meal of its period is past or billed out, by staff until it begins.
func TestWithdraw_beforeTheFirstDay(t *testing.T) {
	l := newLunch(t)
	end := func(who string, d int) error {
		_, err := l.svc.EndMeals(l.as(who), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: day(2026, 11, d)})
		return err
	}
	l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 10)))
	if !abo(l.get(mirjam, l.leo), 0).CanWithdraw {
		t.Error("Mirjam cannot take it back")
	}
	want(t, "a day before it", end(mirjam, 9), codes.FailedPrecondition, "no_subscription")
	want(t, "an unknown one", l.withdraw(mirjam, key()), codes.NotFound, "subscription")
	if err := l.withdraw(mirjam, abo(l.get(mirjam, l.leo), 0).SubscriptionId); err != nil {
		t.Fatal(err)
	}
	if n := l.one(`SELECT (SELECT count(*) FROM meal_subscriptions) || ' ' || (SELECT count(*) FROM billable_lines)`); n != "0 0" {
		t.Errorf("subscriptions and lines are left: %s", n)
	}
	// An exported line holds it for the guardian; the office takes it back with a credit and tells her.
	l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 10)))
	if _, err := l.export(thomas, key(), ""); err != nil {
		t.Fatal(err)
	}
	if abo(l.get(mirjam, l.leo), 0).CanWithdraw {
		t.Error("Mirjam takes back what was exported")
	}
	want(t, "after the export", l.withdraw(mirjam, abo(l.get(mirjam, l.leo), 0).SubscriptionId), codes.FailedPrecondition, "subscription_begun")
	if err := l.withdraw(thomas, abo(l.get(thomas, l.leo), 0).SubscriptionId); err != nil {
		t.Fatal(err)
	}
	l.balanced(newRecord(), "taken back after the export")
	if l.told(meals.KindWithdrawn) != "Mirjam" || l.told(meals.KindEnded) != "" {
		t.Errorf("told %q and %q", l.told(meals.KindWithdrawn), l.told(meals.KindEnded))
	}
	if got := l.one(`SELECT coalesce(after_value, '-') FROM admin_audit_log WHERE action = 'MEAL_SUBSCRIPTION_ENDED'`); got != "-" && got != "" {
		t.Errorf("the trail ends it on %q", got)
	}
	l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
	l.clock.Set(at(2026, 11, 3, 9, 0))
	if abo(l.get(thomas, l.leo), 0).CanWithdraw {
		t.Error("a subscription that has begun is taken back")
	}
}

// What staff change is told once per person, and nothing when nothing changed; the trail has every change, also of a reason alone.
func TestStaffChange_noticesAndTrail(t *testing.T) {
	l := newLunch(t)
	l.sites()
	plan := func(percent int32, reason string, weekdays ...int32) *mealsv1.MealPlan {
		return &mealsv1.MealPlan{Weekdays: weekdays, Menu: veg, Period: month, FirstDay: day(2026, 11, 10), DiscountHundredths: percent, DiscountReason: reason}
	}
	st := l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	id := abo(st, 0).SubscriptionId
	change := func(p *mealsv1.MealPlan) {
		t.Helper()
		got, err := l.change(thomas, l.leo, id, p)
		if err != nil {
			t.Fatal(err)
		}
		if id = abo(got, 0).SubscriptionId; abo(got, 1) != nil {
			id = abo(got, 1).SubscriptionId
		}
	}
	kinds := func() string {
		return l.one(`SELECT coalesce(string_agg(kind, ' ' ORDER BY notification_id), '') FROM notifications`)
	}
	change(plan(1200, "Familienrabatt", tuesday, thursday)) // the reduction alone
	change(plan(1200, "Beschluss des Vorstands", tuesday, thursday))
	if got := kinds(); got != "meals.reduced" {
		t.Errorf("the reduction, then another reason for it: %q", got)
	}
	change(plan(0, "", monday)) // the plan and the end of the reduction
	if got := kinds(); got != "meals.reduced meals.changed" {
		t.Errorf("one entry for the plan and its reduction: %q", got)
	}
	if got := l.one(`SELECT string_agg(before_value || '>' || after_value || ' ' || coalesce(reason, ''), ', ' ORDER BY entry_id) FROM admin_audit_log WHERE action = 'MEAL_REDUCTION_SET'`); got != "0>12 Familienrabatt, 12>12 Beschluss des Vorstands, 12>0 " {
		t.Errorf("the trail of the reduction: %q", got)
	}
	render := func(after string) string {
		return meals.Renderers()[meals.KindChanged].Render(i18n.DeCH, notify.View{Kind: meals.KindChanged, Student: &notify.Student{FirstName: "Leo", Keeps: true}, Params: notify.Params{After: after, Subject: "2026-11-10"}}).What
	}
	if got := render("1;0"); !strings.HasSuffix(got, " Es gilt keine Ermässigung mehr.") || !strings.Contains(got, "Montag") {
		t.Errorf("the notice reads %q", got)
	}
	if got := render("1;12.5"); !strings.HasSuffix(got, " Ermässigung: 12.5 %.") {
		t.Errorf("the notice reads %q", got)
	}

	// Single days by staff are in the trail, those of a guardian are not.
	for _, who := range []string{thomas, mirjam} {
		for _, err := range []error{l.cancel(l.as(who), l.leo, day(2026, 11, 16)), l.add(who, l.leo, 16, veg)} {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := l.one(`SELECT string_agg(action || ' ' || after_value, ', ' ORDER BY entry_id) FROM admin_audit_log WHERE action LIKE 'MEAL_DAY%'`); got != "MEAL_DAY_CANCELLED 2026-11-16, MEAL_DAY_ADDED 2026-11-16" {
		t.Errorf("the trail of the days: %q", got)
	}

	// A guardian who only pays keeps no lunch: no link to a page that shows her nothing.
	v := notify.View{Kind: meals.KindWaived, Student: &notify.Student{FirstName: "Leo"}, Params: notify.Params{After: "2026-11-12"}}
	if got := meals.Renderers()[meals.KindWaived].Render(i18n.DeCH, v).Link; got == meals.Path {
		t.Errorf("the link of who only pays: %s", got)
	}
}
