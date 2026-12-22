package meals_test

import (
	"context"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The sites, the change of a subscription and the single meals (slice 3A.2; UJ-03.S12, S16, E12).

const (
	monday = int32(iota + 1)
	tuesday
	wednesday
	thursday
	friday
)

const (
	on   = mealsv1.MealDayState_MEAL_DAY_STATE_ON
	off  = mealsv1.MealDayState_MEAL_DAY_STATE_CANCELLED
	late = mealsv1.MealDayState_MEAL_DAY_STATE_CANCELLED_LATE
)

// sites gives the school two sites (the class Basisstufe at Lernwil) and saves the settings of UJ-03.S12 as Karin does.
func (l *lunch) sites() (spielhausen, lernwil string) {
	l.t.Helper()
	spielhausen = l.one(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	lernwil = l.one(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	l.exec(`UPDATE classes SET site_id = CASE WHEN name = 'Basisstufe' THEN $1 ELSE $2 END::uuid`, lernwil, spielhausen)
	l.save(func(s *mealsv1.MealSettings) {
		s.Periods = append(s.Periods, month)
		s.Sites = []*mealsv1.MealSite{{SiteId: spielhausen, Weekdays: []int32{monday, tuesday, thursday}}, {SiteId: lernwil, Weekdays: []int32{monday, tuesday, friday}}}
	})
	return spielhausen, lernwil
}

func (l *lunch) settings() *mealsv1.MealSettings {
	l.t.Helper()
	out, err := l.svc.GetMealSettings(l.as(karin), &mealsv1.GetMealSettingsRequest{})
	if err != nil {
		l.t.Fatal(err)
	}
	return out.Settings
}

func (l *lunch) trySave(change func(s *mealsv1.MealSettings)) error {
	l.t.Helper()
	s := l.settings()
	change(s)
	_, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: s})
	return err
}

func (l *lunch) save(change func(s *mealsv1.MealSettings)) {
	l.t.Helper()
	if err := l.trySave(change); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lunch) get(address, student string) *mealsv1.StudentMeals {
	l.t.Helper()
	out, err := l.svc.GetStudentMeals(l.as(address), &mealsv1.GetStudentMealsRequest{StudentId: student})
	if err != nil {
		l.t.Fatal(err)
	}
	return out.Student
}

func (l *lunch) change(address, student, subscription string, p *mealsv1.MealPlan) (*mealsv1.StudentMeals, error) {
	out, err := l.svc.ChangeMeals(l.as(address), &mealsv1.ChangeMealsRequest{IdempotencyKey: key(), StudentId: student, SubscriptionId: subscription, Plan: p})
	if err != nil {
		return nil, err
	}
	return out.Student, nil
}

func (l *lunch) add(address, student string, d int, menu mealsv1.MealMenu) error {
	_, err := l.svc.AddMeal(l.as(address), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: student, Day: day(2026, 11, d), Menu: menu})
	return err
}

// state is the meal of a November day in a child's list; ok is false when the day is not listed.
func state(s *mealsv1.StudentMeals, d int) (*mealsv1.MealDay, bool) {
	for _, x := range s.Days {
		if proto.Equal(x.Day, day(2026, 11, d)) {
			return x, true
		}
	}
	return nil, false
}

// lines are the texts and amounts of the child's lines in the order they were written.
func (l *lunch) lines() string {
	return l.one(`SELECT coalesce(string_agg(text || ' ' || quantity || ' ' || amount_rappen, ' / ' ORDER BY line_id), '') FROM billable_lines`)
}

// UJ-03.S12: the subscription belongs to the site of the class, the month is one line with the site, each kitchen has its own list.
func TestSites_theSubscriptionBelongsToTheSiteOfTheClass(t *testing.T) {
	l := newLunch(t)
	spielhausen, lernwil := l.sites()
	st := l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	if abo(st, 0).SiteId != spielhausen || st.SiteId != spielhausen || st.TotalRappen != 7600 || len(st.Lines) != 1 || st.Lines[0].Quantity != 8 {
		t.Errorf("subscribed: %v", st)
	}
	if got := l.one(`SELECT site_id::text FROM billable_lines`); got != spielhausen {
		t.Errorf("the line has the site %s", got)
	}
	kitchen := func(site string, d int) *mealsv1.GetKitchenDayResponse {
		out, err := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 11, d), SiteId: site})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, c := range []struct {
		site   string
		day    int
		served bool
		guests int
	}{{spielhausen, 3, true, 1}, {lernwil, 3, true, 0}, {"", 3, true, 1}, {"", 4, false, 0}, {spielhausen, 5, true, 1}, {lernwil, 5, false, 0}, {spielhausen, 6, false, 0}, {"", 6, true, 0}} {
		if got := kitchen(c.site, c.day); got.Served != c.served || len(got.Guests) != c.guests || len(got.Sites) != 2 {
			t.Errorf("%v: %v", c, got)
		}
	}
	_, err := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{SiteId: key()})
	want(t, "an unknown site", err, codes.InvalidArgument, "site_id")

	// Staff may choose another site; a guardian's choice is ignored. A site with a subscription is not removed.
	nora := l.student("Norah", "Keller")
	p := &mealsv1.MealPlan{Weekdays: []int32{friday}, Menu: veg, Period: month, FirstDay: day(2026, 11, 6), SiteId: lernwil}
	_, err = l.svc.SubscribeMeals(l.as(mirjam), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: nora, Plan: p})
	want(t, "Friday at Spielhausen", err, codes.FailedPrecondition, "weekday_not_served")
	if st := l.subscribe(l.as(thomas), nora, p); abo(st, 0).SiteId != lernwil {
		t.Errorf("by staff at Lernwil: %v", abo(st, 0))
	}
	p.SiteId = key()
	_, err = l.change(thomas, nora, abo(l.get(thomas, nora), 0).SubscriptionId, p)
	want(t, "an unknown site by staff", err, codes.InvalidArgument, "site_id")
}

// A subscription from before the school had sites belongs to its first site, with the weekdays the school had set.
func TestSites_arriveLater(t *testing.T) {
	l := newLunch(t)
	l.save(func(s *mealsv1.MealSettings) {
		s.Sites = []*mealsv1.MealSite{{Weekdays: []int32{monday, tuesday, thursday}}}
	})
	if s := l.settings().Sites; len(s) != 1 || s[0].SiteId != "" || len(s[0].Weekdays) != 3 {
		t.Fatalf("without sites: %v", s)
	}
	l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
	first := l.one(`INSERT INTO sites (name) VALUES ('Zur Schule') RETURNING site_id::text`)
	l.exec(`INSERT INTO sites (name) VALUES ('Am Bach')`)
	if st := l.get(mirjam, l.leo); abo(st, 0).SiteId != first || st.SiteId != first {
		t.Errorf("after the sites: %v", abo(st, 0))
	}
	if s := l.settings().Sites; len(s) != 2 || len(s[0].Weekdays) != 3 {
		t.Errorf("the weekdays of the new sites: %v", s)
	}
	if n := l.count(day(2026, 11, 3)); n != 1 {
		t.Errorf("%d in the kitchen", n)
	}
}

// UJ-03.E12: Wednesday is refused as a single meal and as a weekday; the setting adds it, and the subscription stays as it is.
func TestWeekday_theSiteDoesNotServe(t *testing.T) {
	l := newLunch(t)
	spielhausen, _ := l.sites()
	st := l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	want(t, "a single Wednesday", l.add(mirjam, l.leo, 11, veg), codes.FailedPrecondition, "weekday_not_served")
	with := &mealsv1.MealPlan{Weekdays: []int32{tuesday, wednesday, thursday}, Menu: veg, Period: month, FirstDay: day(2026, 11, 3)}
	_, err := l.change(mirjam, l.leo, abo(st, 0).SubscriptionId, with)
	want(t, "Wednesday in the subscription", err, codes.FailedPrecondition, "weekday_not_served")
	l.save(func(s *mealsv1.MealSettings) {
		s.Sites = []*mealsv1.MealSite{{SiteId: spielhausen, Weekdays: []int32{monday, tuesday, wednesday, thursday}}}
	})
	l.settle()
	if got := l.get(mirjam, l.leo); len(abo(got, 0).Weekdays) != 2 || got.TotalRappen != 7600 {
		t.Errorf("after the setting: %v", got)
	}
	if err := l.add(mirjam, l.leo, 11, veg); err != nil {
		t.Errorf("Wednesday is served now: %v", err)
	}
	// A site that stops serving Thursday: the meals fall away from the kitchen and the bill, the subscription stays.
	l.save(func(s *mealsv1.MealSettings) {
		s.Sites = []*mealsv1.MealSite{{SiteId: spielhausen, Weekdays: []int32{monday, tuesday}}}
	})
	l.settle()
	got := l.get(mirjam, l.leo)
	if len(abo(got, 0).Weekdays) != 2 || got.TotalRappen != 3800 || l.count(day(2026, 11, 5)) != 0 {
		t.Errorf("without Thursday: %v", got)
	}
	if _, listed := state(got, 11); listed {
		t.Error("the single Wednesday is still there")
	}
}

// UJ-03.S16: a single meal joins the count and the bill; taken back before the cutoff it leaves both, after it the line stays.
func TestSingleMeal(t *testing.T) {
	l := newLunch(t)
	l.sites()
	l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	if err := l.add(mirjam, l.leo, 9, veg); err != nil {
		t.Fatal(err)
	}
	if err := l.add(mirjam, l.leo, 9, veg); err != nil || l.count(day(2026, 11, 9)) != 1 {
		t.Errorf("adding it again changes nothing: %v", err)
	}
	st := l.get(mirjam, l.leo)
	if x, _ := state(st, 9); x == nil || !x.Extra || x.State != on || st.TotalRappen != 8550 || st.Lines[1].Kind != mealsv1.MealLineKind_MEAL_LINE_KIND_SINGLE {
		t.Errorf("Monday added: %v", st)
	}
	// Tuesday 17 off and on again: the bill does not change.
	if err := l.cancel(l.as(mirjam), l.leo, day(2026, 11, 17)); err != nil {
		t.Fatal(err)
	}
	if x, _ := state(l.get(mirjam, l.leo), 17); !x.CanSignIn || l.count(day(2026, 11, 17)) != 0 {
		t.Errorf("Tuesday cancelled: %v", x)
	}
	if err := l.add(mirjam, l.leo, 17, 0); err != nil || l.count(day(2026, 11, 17)) != 1 {
		t.Errorf("Tuesday again: %v", err)
	}
	l.clock.Set(at(2026, 11, 9, 7, 30))
	if err := l.cancel(l.as(mirjam), l.leo, day(2026, 11, 9)); err != nil {
		t.Fatal(err)
	}
	if got := l.lines(); got != "Mittagstisch November 2026 8 7600" || l.count(day(2026, 11, 9)) != 0 {
		t.Errorf("taken back before the cutoff: %s", got)
	}

	// The next Monday is taken back after the cutoff: the line stays, only staff sign in again, and finance may waive it.
	if err := l.add(thomas, l.leo, 16, veg); err != nil {
		t.Fatal(err)
	}
	l.clock.Set(at(2026, 11, 16, 8, 0))
	if err := l.cancel(l.as(mirjam), l.leo, day(2026, 11, 16)); err != nil {
		t.Fatal(err)
	}
	st = l.get(mirjam, l.leo)
	if x, _ := state(st, 16); x.State != late || x.CanSignIn || st.TotalRappen != 8550 {
		t.Errorf("taken back after the cutoff: %v", st)
	}
	want(t, "Mirjam after the cutoff", l.add(mirjam, l.leo, 16, veg), codes.FailedPrecondition, "after_cutoff")
	if err := l.add(thomas, l.leo, 16, veg); err != nil || l.count(day(2026, 11, 16)) != 1 {
		t.Errorf("Thomas signs him in again: %v", err)
	}
	if err := l.cancel(l.as(thomas), l.leo, day(2026, 11, 16)); err != nil {
		t.Fatal(err)
	}
	if err := l.waive(l.as(thomas), day(2026, 11, 16), "x"); err != nil {
		t.Fatal(err)
	}
	want(t, "a waived meal", l.add(thomas, l.leo, 16, veg), codes.FailedPrecondition, "already_waived")
	if st = l.get(mirjam, l.leo); st.TotalRappen != 7600 {
		t.Errorf("after the waiver: %v", st)
	}
	if l.told(meals.KindAdded) != "Mirjam,Mirjam" {
		t.Errorf("told: %s", l.told(meals.KindAdded))
	}
	want(t, "a past day", l.add(thomas, l.leo, 12, veg), codes.FailedPrecondition, "day_past")
	want(t, "no menu", l.add(thomas, l.leo, 23, 0), codes.InvalidArgument, "menu")
	want(t, "a Saturday", l.add(thomas, l.leo, 21, veg), codes.FailedPrecondition, "no_lunch_day")
	want(t, "Reto", l.add(reto, l.leo, 23, veg), codes.PermissionDenied, "student")
	_, err := l.svc.AddMeal(l.as(thomas), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: l.leo})
	want(t, "no day", err, codes.InvalidArgument, "day")

	// A child without a subscription eats once; an exported line gets its credit.
	nora := l.student("Norah", "Keller")
	if err := l.add(mirjam, nora, 23, veg); err != nil {
		t.Fatal(err)
	}
	l.exec(`UPDATE billable_lines SET consumed_at = '2026-11-16T09:00:00Z' WHERE student_id = $1::uuid`, nora)
	if err := l.cancel(l.as(mirjam), nora, day(2026, 11, 23)); err != nil {
		t.Fatal(err)
	}
	if st := l.get(mirjam, nora); st.TotalRappen != 0 || len(st.Lines) != 2 || len(st.Days) != 0 {
		t.Errorf("an exported single meal taken back: %v", st)
	}
}

// A change ends the subscription the day before and starts the next one; the difference is billed and credited pro rata.
func TestChange(t *testing.T) {
	l := newLunch(t)
	l.sites()
	st := l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	id := abo(st, 0).SubscriptionId
	plan := func(d int, days ...int32) *mealsv1.MealPlan {
		return &mealsv1.MealPlan{Weekdays: days, Menu: veg, Period: month, FirstDay: day(2026, 11, d)}
	}
	if err := l.add(mirjam, l.leo, 23, veg); err != nil {
		t.Fatal(err)
	}
	l.clock.Set(at(2026, 11, 10, 9, 0))
	_, err := l.change(mirjam, l.leo, id, plan(16, tuesday))
	want(t, "fewer meals in the middle of the month", err, codes.FailedPrecondition, "mid_period:2026-12-01")
	other := plan(16, monday, tuesday)
	other.Period = christmas
	_, err = l.change(mirjam, l.leo, id, other)
	want(t, "another period in the middle of the month", err, codes.FailedPrecondition, "mid_period:2026-12-01")
	_, err = l.change(mirjam, l.leo, id, plan(10, monday, tuesday))
	want(t, "today after the cutoff", err, codes.FailedPrecondition, "first_day_past")
	_, err = l.change(mirjam, l.leo, key(), plan(16, monday, tuesday))
	want(t, "an unknown subscription", err, codes.NotFound, "subscription")

	// Monday instead of Thursday from the 16th on: Tuesday and Thursday until the 12th (4), Monday and Tuesday after it (4 of the
	// 16th, 17th, 23rd, 24th and the 30th: 5); the single meal of the 23rd becomes one of them.
	if st, err = l.change(mirjam, l.leo, id, plan(16, monday, tuesday)); err != nil {
		t.Fatal(err)
	}
	if st.TotalRappen != 9*950 || !proto.Equal(abo(st, 0).LastDay, day(2026, 11, 15)) || !proto.Equal(abo(st, 1).FirstDay, day(2026, 11, 16)) {
		t.Errorf("changed: %v", st)
	}
	if x, _ := state(st, 23); x == nil || x.Extra {
		t.Errorf("the 23rd: %v", x)
	}
	if l.count(day(2026, 11, 10)) != 1 || l.count(day(2026, 11, 12)) != 1 || l.count(day(2026, 11, 16)) != 1 || l.count(day(2026, 11, 19)) != 0 {
		t.Error("the kitchen does not follow the change from its day on")
	}
	if l.told(meals.KindChanged) != "" {
		t.Error("a guardian's own change tells nobody")
	}

	// From the next month on fewer meals are fine; the row that has not started is replaced and its lines go.
	second := abo(st, 1).SubscriptionId
	next := plan(16, tuesday)
	next.FirstDay = day(2026, 12, 1)
	if st, err = l.change(mirjam, l.leo, second, next); err != nil || !proto.Equal(abo(st, 1).LastDay, day(2026, 11, 30)) {
		t.Fatalf("fewer from December: %v, %v", st, err)
	}
	_, err = l.change(thomas, l.leo, second, next)
	want(t, "after its end", err, codes.FailedPrecondition, "subscription_over")
	third := l.one(`SELECT subscription_id::text FROM meal_subscriptions WHERE last_day IS NULL`)
	next.Weekdays = []int32{monday, thursday}
	if _, err = l.change(andrea, l.leo, third, next); err != nil {
		t.Fatal(err)
	}
	if n := l.one(`SELECT count(*)::text FROM meal_subscriptions`); n != "3" || l.told(meals.KindChanged) != "Mirjam" {
		t.Errorf("%s rows, told %q", n, l.told(meals.KindChanged))
	}
	if got := l.one(`SELECT before_value || ' > ' || after_value FROM admin_audit_log WHERE action = 'MEAL_SUBSCRIPTION_CHANGED'`); got !=
		"days=2; menu=VEGETARIAN; period=MONTH; from=2026-12-01 > days=1,4; menu=VEGETARIAN; period=MONTH; from=2026-12-01" {
		t.Errorf("audit: %s", got)
	}
	// Two people change at once: one after the other, never two subscriptions for one day.
	last := l.one(`SELECT subscription_id::text FROM meal_subscriptions WHERE last_day IS NULL`)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { _, errs[i] = l.change([]string{thomas, karin}[i%2], l.leo, last, next) })
	}
	wg.Wait()
	done := 0
	for _, err := range errs {
		if err == nil {
			done++
		} else if status.Code(err) != codes.NotFound {
			t.Errorf("a loser got %v", err)
		}
	}
	if done != 1 {
		t.Errorf("%d changes of the same subscription", done)
	}
	l.settle()
	if st = l.get(mirjam, l.leo); st.TotalRappen != 9*950+5*950 {
		t.Errorf("November and December (Monday, Thursday): %v", st.Lines)
	}
}

// A subscription whose line is exported is replaced on its first day by one with as many meals in the month: the line stands, and
// the Thursdays that fall away and the Mondays that are new are a credit and a charge of the same amount.
func TestChange_onTheFirstDayAfterTheExport(t *testing.T) {
	l := newLunch(t)
	l.sites()
	st := l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	l.exec(`UPDATE billable_lines SET consumed_at = '2026-11-02T09:00:00Z'`)
	p := tueThu(month, day(2026, 11, 3))
	p.Weekdays = []int32{monday, tuesday}
	_, err := l.change(mirjam, l.leo, abo(st, 0).SubscriptionId, p)
	want(t, "a guardian from a Tuesday", err, codes.FailedPrecondition, "mid_period:2026-12-01")
	if st, err = l.change(thomas, l.leo, abo(st, 0).SubscriptionId, p); err != nil {
		t.Fatal(err)
	}
	if st.TotalRappen != 8*950 || len(st.Lines) != 3 || st.Lines[0].Period != month || st.Lines[1].AmountRappen != -4*950 || st.Lines[2].AmountRappen != 4*950 {
		t.Errorf("replaced: %v", st.Lines)
	}
}

func TestSettings_checkedAuditedAndVersioned(t *testing.T) {
	l := newLunch(t)
	for field, change := range map[string]func(s *mealsv1.MealSettings){
		"price":       func(s *mealsv1.MealSettings) { s.PriceRappen = 951 },
		"staff_price": func(s *mealsv1.MealSettings) { s.StaffPriceRappen = -5 },
		"cutoff":      func(s *mealsv1.MealSettings) { s.Cutoff = "8:00" },
		"periods":     func(s *mealsv1.MealSettings) { s.Periods = nil },
		"cost_centre": func(s *mealsv1.MealSettings) { s.CostCentre = " " },
		"sites":       func(s *mealsv1.MealSettings) { s.Sites = []*mealsv1.MealSite{{SiteId: key()}} },
	} {
		want(t, field, l.trySave(change), codes.InvalidArgument, field)
	}
	want(t, "a period twice", l.trySave(func(s *mealsv1.MealSettings) { s.Periods = append(s.Periods, christmas) }), codes.InvalidArgument, "periods")
	want(t, "a weekday twice", l.trySave(func(s *mealsv1.MealSettings) { s.Sites[0].Weekdays = []int32{1, 1} }), codes.InvalidArgument, "sites")
	opened := l.settings()
	l.save(func(s *mealsv1.MealSettings) { s.PriceRappen, s.CostCentre = 1000, " Küche " })
	_, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: opened})
	want(t, "a form opened before", err, codes.Aborted, "stale")
	if got := l.settings(); got.PriceRappen != 1000 || got.CostCentre != "Küche" || got.StaffPriceRappen != 475 || got.Version != opened.Version+1 {
		t.Errorf("saved: %v", got)
	}
	l.save(func(*mealsv1.MealSettings) {}) // nothing changed: no audit row
	if n := l.one(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'meals'`); n != "1" {
		t.Errorf("%s audit rows", n)
	}
	// A site may serve no lunch at all.
	l.save(func(s *mealsv1.MealSettings) { s.Sites[0].Weekdays = nil })
	if d, _ := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 11, 3)}); d.Served {
		t.Error("lunch is served at a school that serves none")
	}
	if _, err := l.svc.SaveMealSettings(context.Background(), &mealsv1.SaveMealSettingsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("nobody: %v", err)
	}
}

// A kitchen list that stays open over night shows the new day: the job of the night says so.
func TestSettle_turnsThePageOfTheKitchen(t *testing.T) {
	l := newLunch(t)
	l.clock.Set(at(2026, 11, 3, 0, 5))
	before := l.one(`SELECT count(*)::text FROM domain_events WHERE type = $1`, meals.EventKitchen)
	l.settle()
	if before != "0" || l.one(`SELECT count(*)::text FROM domain_events WHERE type = $1 AND 'kitchen' = ANY(scopes)`, meals.EventKitchen) != "1" {
		t.Errorf("the kitchen hears nothing of the new day (before: %s)", before)
	}
}
