package meals_test

import (
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The reduction, the start inside a month and the end (slice 3A.3; UJ-03.S13, S15, E14).

const agreement = "Familienrabatt, Vereinbarung Schulleitung"

func (l *lunch) end(address, student string, y, m, d int) (*mealsv1.StudentMeals, error) {
	out, err := l.svc.EndMeals(l.as(address), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: student, LastDay: day(y, m, d)})
	if err != nil {
		return nil, err
	}
	return out.Student, nil
}

func TestReduction_onAStartInsideTheMonth(t *testing.T) {
	l := newLunch(t)
	spielhausen, _ := l.sites()
	nora := l.student("Norah", "Keller")
	p := tueThu(month, day(2026, 11, 17))
	p.SiteId = spielhausen
	try := func(address string, hundredths int32, reason string) error {
		p.DiscountHundredths, p.DiscountReason = hundredths, reason
		_, err := l.svc.SubscribeMeals(l.as(address), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: nora, Plan: p})
		return err
	}
	want(t, "120 % (E14)", try(thomas, 12000, agreement), codes.InvalidArgument, "discount")
	want(t, "below zero", try(thomas, -100, agreement), codes.InvalidArgument, "discount")
	want(t, "without a reason (E14)", try(thomas, 1200, " "), codes.InvalidArgument, "discount_reason_required")
	want(t, "a long reason", try(thomas, 1200, strings.Repeat("x", 501)), codes.InvalidArgument, "discount_reason")
	want(t, "Mirjam", try(mirjam, 1200, agreement), codes.PermissionDenied, "discount")
	want(t, "Andrea", try(andrea, 1200, agreement), codes.PermissionDenied, "discount")
	if n := l.one(`SELECT count(*)::text FROM meal_subscriptions`); n != "0" {
		t.Fatalf("%s subscriptions are stored", n)
	}
	if err := try(thomas, 1200, agreement); err != nil {
		t.Fatal(err)
	}
	st := l.get(thomas, nora)
	line := st.Lines[0]
	if line.Quantity != 4 || line.QuantityFull != 8 || line.AmountRappen != 3345 || line.DiscountRappen != -455 || line.DiscountHundredths != 1200 || abo(st, 0).DiscountReason != agreement {
		t.Errorf("four of eight meals at 12 %%: %v", st)
	}
	if got := l.one(`SELECT calculation FROM billable_lines`); got != "17.11.2026–26.11.2026 · 4 von 8 Mahlzeiten · 4 × CHF 9.50 · 12 % Ermässigung (−CHF 4.55)" {
		t.Errorf("the line reads %q", got)
	}
	if got := abo(l.get(mirjam, nora), 0); got.DiscountHundredths != 1200 || got.DiscountReason != "" {
		t.Errorf("Mirjam reads %v", got)
	}
	if got := l.one(`SELECT before_value || '|' || after_value || '|' || reason FROM admin_audit_log WHERE action = 'MEAL_REDUCTION_SET'`); got != "0|12|"+agreement {
		t.Errorf("audit: %s", got)
	}
	// One entry for one action: the plan with its reduction.
	if l.told(meals.KindReduced) != "" || l.told(meals.KindSubscribed) != "Mirjam" || l.one(`SELECT count(*)::text FROM notifications WHERE position('Familienrabatt' IN encode(payload, 'escape')) > 0`) != "0" {
		t.Errorf("told %q and %q, or the reason is in a notice", l.told(meals.KindReduced), l.told(meals.KindSubscribed))
	}
	for after, text := range map[string]string{"12": "Ermässigung beim Mittagstisch von Nora ab Di 17.11.2026: 12 %.", "0": "Der Mittagstisch von Nora hat ab Di 17.11.2026 keine Ermässigung mehr."} {
		v := notify.View{Kind: meals.KindReduced, Params: notify.Params{Before: "0", After: after, Subject: "2026-11-17"}, Student: &notify.Student{FirstName: "Nora"}}
		if got := meals.Renderers()[meals.KindReduced].Render(i18n.DeCH, v).What; got != text {
			t.Errorf("the notice reads %q", got)
		}
	}

	// Mirjam's own change keeps the reduction; the credit of an end uses the reduced price (two meals: 16.70).
	change := tueThu(month, day(2026, 12, 1))
	change.Menu = mealsv1.MealMenu_MEAL_MENU_VEGAN
	st, err := l.change(mirjam, nora, abo(st, 0).SubscriptionId, change)
	if err != nil || abo(st, 1).DiscountHundredths != 1200 {
		t.Fatalf("Mirjam changes the menu: %v, %v", st, err)
	}
	if st, err = l.end(thomas, nora, 2026, 11, 19); err != nil {
		t.Fatal(err)
	}
	// Two meals less 12 % are CHF 16.72: rounded once over November, not once per line.
	if st.TotalRappen != 1670 || abo(st, 1) != nil || !proto.Equal(abo(st, 0).LastDay, day(2026, 11, 19)) {
		t.Errorf("ended on the 19th: %v", st)
	}
	// Taking the reduction away is told and audited too.
	p.FirstDay, p.DiscountHundredths, p.DiscountReason = day(2026, 11, 24), 500, "x"
	if err := try(thomas, 500, "x"); err != nil {
		t.Fatal(err)
	}
	id := abo(l.get(thomas, nora), 1).SubscriptionId
	p.DiscountHundredths, p.DiscountReason = 0, "ignored"
	if _, err = l.change(thomas, nora, id, p); err != nil {
		t.Fatal(err)
	}
	if n := l.one(`SELECT string_agg(before_value || '>' || after_value, ' ' ORDER BY at, entry_id) FROM admin_audit_log WHERE action = 'MEAL_REDUCTION_SET'`); n != "0>12 0>5 5>0" {
		t.Errorf("the reductions in the trail: %s", n)
	}
	if meals.Percent(750) != "7.5" || meals.Percent(1205) != "12.05" || meals.Percent(10000) != "100" {
		t.Error("percentages")
	}
}

// UJ-03.S15: a guardian ends with a billing period, staff on any day, pro rata.
func TestEnd(t *testing.T) {
	l := newLunch(t)
	l.sites()
	st := l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	if len(st.EndDays) != 2 || !proto.Equal(st.EndDays[0], day(2026, 11, 30)) || !proto.Equal(st.EndDays[1], day(2026, 12, 31)) {
		t.Errorf("the ends to choose from: %v", st.EndDays)
	}
	_, err := l.end(mirjam, l.leo, 2026, 11, 19)
	want(t, "Mirjam inside the month", err, codes.FailedPrecondition, "not_period_end")
	_, err = l.end(reto, l.leo, 2026, 11, 30)
	want(t, "Reto", err, codes.PermissionDenied, "student")
	_, err = l.end(thomas, l.leo, 2026, 10, 30)
	want(t, "before it starts", err, codes.FailedPrecondition, "no_subscription")
	_, err = l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo})
	want(t, "no day", err, codes.InvalidArgument, "last_day")
	_, err = l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: day(2026, 11, 19), Message: strings.Repeat("x", 501)})
	want(t, "a long message", err, codes.InvalidArgument, "message")

	l.clock.Set(at(2026, 11, 18, 10, 0))
	if st, err = l.end(thomas, l.leo, 2026, 11, 19); err != nil {
		t.Fatal(err)
	}
	credit := st.Lines[1]
	if st.TotalRappen != 5700 || credit.Quantity != 2 || credit.QuantityFull != 8 || credit.AmountRappen != -1900 || !proto.Equal(credit.EndsOn, day(2026, 11, 19)) || len(st.EndDays) != 0 {
		t.Errorf("ended on the 19th: %v", st)
	}
	if got := l.one(`SELECT calculation FROM billable_lines WHERE kind = 'meals.adjustment'`); !strings.Contains(got, "6 von 8 Mahlzeiten · 2 × −CHF 9.50") {
		t.Errorf("the credit reads %q", got)
	}
	if l.count(day(2026, 11, 19)) != 1 || l.count(day(2026, 11, 24)) != 0 {
		t.Error("the kitchen does not follow the end")
	}
	if l.told(meals.KindEnded) != "Mirjam" || l.one(`SELECT after_value FROM admin_audit_log WHERE action = 'MEAL_SUBSCRIPTION_ENDED'`) != "2026-11-19" {
		t.Error("the end is not told or not audited")
	}
	_, err = l.end(thomas, l.leo, 2026, 11, 26)
	want(t, "a second, later end", err, codes.FailedPrecondition, "no_subscription")
	l.settle()
	if got := l.get(mirjam, l.leo).TotalRappen; got != 5700 {
		t.Errorf("after the night %d", got)
	}

	// Until Christmas ends by itself: a guardian has no end to choose, staff end it any day.
	nora := l.student("Norah", "Keller")
	p := tueThu(christmas, day(2026, 11, 20))
	p.Weekdays = []int32{monday, tuesday}
	if st := l.subscribe(l.as(mirjam), nora, p); len(st.EndDays) != 0 {
		t.Errorf("until Christmas: %v", st.EndDays)
	}
	_, err = l.end(mirjam, nora, 2026, 11, 30)
	want(t, "Mirjam, until Christmas", err, codes.FailedPrecondition, "not_period_end")
	// Mirjam ends Leo's next subscription with a month herself: nobody is told.
	l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 12, 1)))
	if _, err := l.end(mirjam, l.leo, 2026, 12, 31); err != nil || l.told(meals.KindEnded) != "Mirjam" {
		t.Errorf("Mirjam ends with December: %v, told %q", err, l.told(meals.KindEnded))
	}
	if list, err := l.svc.ListMealStudents(l.as(thomas), nil); err != nil || len(list.Students) != 55 || list.Students[0].LastName != "Aebi" || list.Students[0].ClassName == "" {
		t.Errorf("the students: %v, %v", list.GetStudents(), err)
	}
}

// A renderer is registered once and serves every family: what it renders for one says nothing about the next.
func TestNotices_keepNothingBetweenEntries(t *testing.T) {
	render := meals.Renderers()[meals.KindReduced].Render
	of := func(after string) string {
		return render(i18n.DeCH, notify.View{Kind: meals.KindReduced, Params: notify.Params{After: after, Subject: "2026-11-03"}}).What
	}
	set := of("12")
	if removed := of("0"); removed == set {
		t.Fatalf("a removed reduction reads %q", removed)
	}
	if again := of("12"); again != set {
		t.Errorf("after a removed one: %q, want %q", again, set)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if got := of("12"); i%2 == 0 && got != set {
				t.Errorf("at the same time: %q", got)
			}
			of("0")
		})
	}
	wg.Wait()
}

// A guardian without the right billing keeps the lunch and learns nothing about what it costs: no line, no quote, no reduction, no waiver.
func TestAmounts_onlyForWhoPays(t *testing.T) {
	l := newLunch(t)
	plan := tueThu(christmas, day(2026, 11, 3))
	plan.DiscountHundredths, plan.DiscountReason = 1200, "Familienrabatt"
	l.subscribe(l.as(thomas), l.leo, plan)
	if err := l.cancel(l.as(mirjam), l.leo, day(2026, 11, 5)); err != nil {
		t.Fatal(err)
	}
	if err := l.waive(l.as(thomas), day(2026, 11, 5), "Test"); err != nil {
		t.Fatal(err)
	}
	quote := func() *mealsv1.QuoteMealsResponse {
		t.Helper()
		out, err := l.svc.QuoteMeals(l.as(mirjam), &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: tueThu(christmas, day(2026, 11, 10))})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if s := l.get(mirjam, l.leo); abo(s, 0).DiscountHundredths != 1200 || !s.Days[1].Waived || len(s.Lines) == 0 || abo(s, 0).DiscountReason != "" {
		t.Errorf("who pays: %v", s)
	}
	if q := quote(); q.TotalRappen == 0 || len(q.Lines) != 2 {
		t.Errorf("a quote for who pays: %v", q)
	}
	l.exec(`UPDATE student_guardians SET billing = false WHERE student_id = $1::uuid`, l.leo)
	s := l.get(mirjam, l.leo)
	if s.ShowsBilling || abo(s, 0).DiscountHundredths != 0 || s.TotalRappen != 0 || len(s.Lines) != 0 {
		t.Errorf("who does not pay: %v", s)
	}
	for _, d := range s.Days {
		if d.Waived || d.CreditRappen != 0 || d.CanWaive {
			t.Errorf("who does not pay sees a waiver: %v", d)
		}
	}
	if q := quote(); q.TotalRappen != 0 || len(q.Lines) != 0 || q.Meals != 12 {
		t.Errorf("a quote for who does not pay: %v", q)
	}
}
