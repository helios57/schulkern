package meals_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/billing"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// taken are the lines that left with an export: they never change again.
func (l *lunch) taken() string {
	l.t.Helper()
	return l.one(`SELECT coalesce(string_agg(line_id::text || quantity || unit_rappen || amount_rappen || calculation, ' ' ORDER BY line_id), '') FROM billable_lines WHERE consumed_at IS NOT NULL`)
}

// Whatever happens to a child's lunch, and in whatever order: what is billed is what the days cost, a line that was exported stays, and no
// account credits more than it billed (REQ-CUST-OPS-004). Each seed is another story of 120 events from November into the next school year, with
// children who leave and come back, and a school that gets its sites in the middle of it.
func TestLedger_anyOrderOfEvents(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			l := newLunch(t)
			rec, sites := newRecord(), []string{}
			addSite := func(name string) {
				id := l.one(`INSERT INTO sites (name) VALUES ($1) RETURNING site_id::text`, name)
				sites = append(sites, id)
				rec.addSite(id)
			}
			// Half of the schools begin without a site.
			if seed%2 == 0 {
				addSite("Spielhausen")
				addSite("Lernwil")
			}
			l.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28 Test', '[2027-08-16,2028-07-01)', '2026-08-17')`)
			l.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), NULL) WHERE student_id = $1::uuid`, l.leo)
			dice := rand.New(rand.NewPCG(seed, 20))
			in := func(from, to int) time.Time { return l.today().AddDate(0, 0, from+dice.IntN(to-from+1)) }
			week := func() (out []int32) {
				for d := range int32(5) {
					if dice.IntN(2) == 0 {
						out = append(out, d+1)
					}
				}
				if out == nil {
					out = []int32{2}
				}
				return out
			}
			plan := func() *mealsv1.MealPlan {
				d := in(0, 40)
				p := &mealsv1.MealPlan{Weekdays: week(), Menu: mealsv1.MealMenu(1 + dice.IntN(3)), FirstDay: day(d.Year(), int(d.Month()), d.Day())}
				if len(sites) > 0 {
					p.SiteId = sites[dice.IntN(len(sites))]
				}
				return p
			}
			wire := func(d time.Time) *mealsv1.CancelMealRequest {
				return &mealsv1.CancelMealRequest{IdempotencyKey: key(), StudentId: l.leo, Day: day(d.Year(), int(d.Month()), d.Day())}
			}
			by := func() context.Context { return l.as([]string{thomas, mirjam}[dice.IntN(2)]) }
			story, bills, last := "", 0, ""
			events := []struct {
				name string
				do   func() error
			}{
				{"subscribed", func() error {
					_, err := l.svc.SubscribeMeals(l.as(thomas), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: plan()})
					return err
				}},
				{"subscribed anew", func() error {
					_, err := l.svc.SubscribeMeals(l.as(thomas), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: plan()})
					return err
				}},
				{"changed", func() error {
					s := l.get(thomas, l.leo)
					if len(s.Subscriptions) == 0 {
						return status.Error(codes.NotFound, "none")
					}
					sub := abo(s, dice.IntN(len(s.Subscriptions)))
					p := plan()
					who := thomas
					if dice.IntN(2) == 0 {
						who, p.SiteId = mirjam, ""
					}
					_, err := l.svc.ChangeMeals(l.as(who), &mealsv1.ChangeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, SubscriptionId: sub.GetSubscriptionId(), Plan: p})
					return err
				}},
				{"took back a planned one", func() error {
					s := l.get(thomas, l.leo)
					if len(s.Subscriptions) == 0 {
						return status.Error(codes.NotFound, "none")
					}
					return l.withdraw([]string{thomas, mirjam}[dice.IntN(2)], abo(s, len(s.Subscriptions)-1).SubscriptionId)
				}},
				{"ended", func() error {
					d := in(-20, 60)
					_, err := l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: day(d.Year(), int(d.Month()), d.Day())})
					return err
				}},
				{"cancelled", func() error { _, err := l.svc.CancelMeal(by(), wire(in(0, 20))); return err }},
				{"cancelled another", func() error { _, err := l.svc.CancelMeal(by(), wire(in(0, 5))); return err }},
				{"signed in for a day", func() error {
					r := wire(in(0, 20))
					_, err := l.svc.AddMeal(by(), &mealsv1.AddMealRequest{IdempotencyKey: r.IdempotencyKey, StudentId: l.leo, Day: r.Day, Menu: veg})
					return err
				}},
				{"waived a month", func() error {
					if dice.IntN(3) > 0 {
						return status.Error(codes.NotFound, "not now")
					}
					d := l.today()
					return l.waive(l.as(thomas), day(d.Year(), int(d.Month()), d.Day()), "Test")
				}},
				{"other weekdays of the sites", func() error {
					d := in(1, 50)
					set := l.settings()
					if shown, planned := set.ValidFrom, rec.planned(l.today()); (shown == nil) != (planned < 0) || (shown != nil && horizon.AddDate(0, 0, planned).Format(time.DateOnly) != fmt.Sprintf("%d-%02d-%02d", shown.Year, shown.Month, shown.Day)) {
						t.Fatalf("the form shows a change from %v, want day %d", shown, planned)
					}
					// The weekdays, or the date alone.
					if dice.IntN(3) > 0 {
						set.Sites[dice.IntN(len(set.Sites))].Weekdays = week()
					}
					_, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, ValidFrom: day(d.Year(), int(d.Month()), d.Day())})
					if err == nil {
						rec.save(set, d, l.today())
					}
					return err
				}},
				{"another site", func() error {
					if len(sites) == 3 {
						return status.Error(codes.NotFound, "enough sites")
					}
					addSite([]string{"Spielhausen", "Lernwil", "Seedorf"}[len(sites)])
					return nil
				}},
				{"her class moved to another site", func() error {
					if len(sites) == 0 {
						return status.Error(codes.NotFound, "no site")
					}
					l.exec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, l.leo, sites[dice.IntN(len(sites))])
					return nil
				}},
				{"left or came back", func() error {
					if l.one(`SELECT upper_inf(active_period)::text FROM student_enrollments WHERE student_id = $1::uuid`, l.leo) == "true" && dice.IntN(4) > 0 {
						return status.Error(codes.NotFound, "she stays")
					}
					d := in(-10, 40)
					l.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), CASE WHEN upper_inf(active_period) AND lower(active_period) < $2::date THEN $2::date END) WHERE student_id = $1::uuid`, l.leo, d)
					return nil
				}},
				{"exported", func() error {
					return pgx.BeginFunc(context.Background(), l.pool, func(tx pgx.Tx) error {
						_, err := billing.Take(context.Background(), tx, l.clock.Now(), billing.Selection{Feature: "meals", Month: in(-60, 60)}, l.today())
						return err
					})
				}},
				{"a holiday", func() error {
					if dice.IntN(3) > 0 {
						return status.Error(codes.NotFound, "no holiday")
					}
					d := in(1, 60)
					l.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Test', $1::date, $1::date FROM academic_years WHERE period @> $1::date AND NOT EXISTS (SELECT 1 FROM school_holidays WHERE $1::date BETWEEN first_day AND last_day)`, d)
					return nil
				}},
				{"some days pass", func() error { l.clock.Advance(time.Duration(dice.IntN(12*24)) * time.Hour); return nil }},
				{"a week passes", func() error { l.clock.Advance(7 * 24 * time.Hour); return nil }},
				{"days pass", func() error {
					l.clock.Advance(time.Duration(dice.IntN([]int{3, 9, 45}[dice.IntN(3)]*24)) * time.Hour)
					return nil
				}},
			}
			// The last schools change their amounts, too.
			if seed >= 4 {
				bill := func() error {
					n := l.today()
					from := time.Date(n.Year(), n.Month()+time.Month(1+dice.IntN(3)), 1, 0, 0, 0, 0, time.UTC)
					is, w := amounts{from: from}, &mealsv1.MealBilling{}
					for n := range is.rates {
						is.rates[n] = int64(5 * dice.IntN(3000) * min(1, dice.IntN(6)))
						w.Rates = append(w.Rates, &mealsv1.MealFlatRate{Weekdays: int32(n), PriceRappen: is.rates[n]})
					}
					set := l.settings()
					// Whatever is planned for later than this month goes with it.
					set.Billing = w
					planned := set.ValidFrom
					_, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, ValidFrom: planned, BillingFrom: day(from.Year(), int(from.Month()), 1)})
					if err == nil {
						// A planned change is moved, whichever of the two days is the later one.
						if rec.rates[0].from.After(l.today()) {
							rec.rates = rec.rates[1:]
						}
						rec.bill(is)
					}
					return err
				}
				for _, name := range []string{"other amounts", "other amounts again"} {
					events = append(events, struct {
						name string
						do   func() error
					}{name, bill})
				}
				back := struct {
					name string
					do   func() error
				}{"planned a change for later and took it back", func() error {
					s := l.get(thomas, l.leo)
					if len(s.Subscriptions) == 0 {
						out, err := l.svc.SubscribeMeals(l.as(thomas), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: plan()})
						if err != nil {
							return err
						}
						s = out.Student
					}
					if len(s.Subscriptions) != 1 {
						return status.Error(codes.NotFound, "no single one")
					}
					id, p, d := s.Subscriptions[0].SubscriptionId, plan(), in(35, 80)
					p.FirstDay = day(d.Year(), int(d.Month()), d.Day())
					if _, err := l.svc.ChangeMeals(l.as(thomas), &mealsv1.ChangeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, SubscriptionId: id, Plan: p}); err != nil {
						return err
					}
					l.settle()
					if s = l.get(thomas, l.leo); len(s.Subscriptions) != 2 {
						return nil
					}
					// The amounts change meanwhile, and she takes it back before the bill has followed them.
					if err := bill(); err != nil {
						return err
					}
					if err := l.withdraw(thomas, s.Subscriptions[1].SubscriptionId); err != nil {
						return err
					}
					// At once, not after the night, which would tidy up.
					if l.balanced(rec, "taken back after"+story); dice.IntN(2) == 0 {
						return nil
					}
					return l.goOn(thomas, id)
				}}
				events = append(events, back, back)
			}
			for i := range 120 {
				// Half of the story plays before the summer, the end in the next school year.
				if from, ok := map[int]time.Time{60: at(2027, 6, 14, 9, 0), 90: at(2027, 8, 20, 9, 0)}[i]; ok && l.clock.Now().Before(from) {
					l.clock.Set(from)
				}
				e := events[dice.IntN(len(events))]
				before := l.taken()
				err := e.do()
				if status.Code(err) == codes.Internal || status.Code(err) == codes.Unknown {
					t.Fatalf("%s: %v after%s", e.name, err, story)
				}
				if err != nil {
					continue
				}
				story += " " + e.name + ","
				l.settle()
				l.balanced(rec, "after"+story)
				if now := l.billed(l.leo); now != last {
					last, bills = now, bills+1
				}
				if after := l.taken(); len(after) < len(before) || (e.name != "exported" && after != before) {
					t.Fatalf("an exported line changed after%s", story)
				}
			}
			if bills < 5 || l.today().Before(time.Date(2027, 8, 20, 0, 0, 0, 0, time.UTC)) {
				t.Errorf("on %s, with %d other bills: the story tests nothing", l.today().Format(time.DateOnly), bills)
			}
		})
	}
}

// The cases of the review that a line of its own per change got wrong, each on its own.
func TestLedger_whatAPatchPerLineGotWrong(t *testing.T) {
	t.Run("a month that has left is waived as a whole and never billed again", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3)))
		l.leave(2026, 11)
		sub := abo(l.get(mirjam, l.leo), 0).SubscriptionId
		if err := l.withdraw(mirjam, sub); err != nil {
			t.Fatal(err)
		}
		if got := l.billed(l.leo); got != "FLAT:2026-11 7500" {
			t.Errorf("a planned subscription whose month has left: %s", got)
		}
		l.must(l.waive(l.as(thomas), day(2026, 11, 19), "Test"))
		l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 10)))
		l.settle()
		if got := l.billed(l.leo); got != "FLAT:2026-11 7500, FLAT:2026-11 -7500" {
			t.Errorf("waived, and subscribed again: %s", got)
		}
		l.balanced(rec, "waived")
	})
	t.Run("a waiver after the year change", func(t *testing.T) {
		l := newLunch(t)
		l.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28 Test', '[2027-08-16,2028-07-01)', '2026-08-17')`)
		l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3)))
		l.goTo(2027, 6, 24)
		l.goTo(2027, 8, 20)
		l.must(l.waive(l.as(thomas), day(2027, 6, 29), "Test"))
		if got := l.one(`SELECT coalesce(string_agg(service_from || ' ' || amount_rappen, ','), '') FROM billable_lines WHERE kind = 'meals.goodwill'`); got != "2027-06-01 -7500" {
			t.Errorf("the waiver was announced, and its lines are: %q", got)
		}
	})
	t.Run("a credit of a single meal goes to who paid", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.must(l.add(mirjam, l.leo, 17, veg))
		if _, err := l.export(thomas, key(), ""); err != nil {
			t.Fatal(err)
		}
		// The right billing moves on; the credit of what Mirjam paid still goes to her.
		l.exec(`UPDATE student_guardians SET billing = false WHERE student_id = $1::uuid`, l.leo)
		l.must(l.cancel(l.as(thomas), l.leo, day(2026, 11, 17)))
		l.balanced(rec, "taken back")
		if got := l.one(`SELECT string_agg(amount_rappen || ' ' || array_to_string(service_days, ' ') || ' ' || coalesce(payer_emails, '-') || ' ' || text, ', ' ORDER BY line_id) FROM billable_lines WHERE kind = 'meals.adjustment'`); got !=
			"-950 2026-11-17 mirjam@example.ch Mittagstisch, einzelne Mahlzeit, Gutschrift" {
			t.Errorf("the credit: %s", got)
		}
	})
	t.Run("another site moves a month whose first meal day is there", func(t *testing.T) {
		l := newLunch(t)
		spielhausen, lernwil := l.sites()
		rec := l.record(spielhausen, lernwil)
		plan := &mealsv1.MealPlan{Weekdays: []int32{monday, tuesday}, Menu: veg, FirstDay: day(2026, 11, 3), SiteId: spielhausen}
		l.subscribe(l.as(thomas), l.leo, plan)
		at := func() string {
			return l.one(`SELECT string_agg(s.name || ' ' || amount_rappen, ', ' ORDER BY line_id) FROM billable_lines JOIN sites s USING (site_id)`)
		}
		for _, x := range []struct {
			from int
			want string
		}{{17, "Spielhausen 7500"}, {3, "Lernwil 7500"}} {
			plan.FirstDay, plan.SiteId = day(2026, 11, x.from), lernwil
			if _, err := l.change(thomas, l.leo, abo(l.get(thomas, l.leo), 0).SubscriptionId, plan); err != nil {
				t.Fatal(err)
			}
			if got := at(); got != x.want {
				t.Errorf("from the %d: %s, want %s", x.from, got, x.want)
			}
			l.balanced(rec, "moved")
		}
	})
	t.Run("what a guardian changes in a running month", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3)))
		change := func(m, first int, weekdays ...int32) error {
			s := l.get(mirjam, l.leo)
			_, err := l.change(mirjam, l.leo, abo(s, len(s.Subscriptions)-1).SubscriptionId, &mealsv1.MealPlan{Weekdays: weekdays, Menu: veg, FirstDay: day(2026, m, first)})
			return err
		}
		// Before the first meal the month follows her, after it the month stays as it is.
		l.must(change(11, 3, 2))
		if got := l.billed(l.leo); got != "FLAT:2026-11 4000" {
			t.Errorf("fewer weekdays before the first meal: %s", got)
		}
		l.must(change(11, 3, 2, 4))
		l.clock.Set(at(2026, 11, 10, 9, 0))
		l.must(change(11, 12, 1, 2, 5))
		l.must(change(11, 24, 2))
		if got := l.billed(l.leo); got != "FLAT:2026-11 7500" {
			t.Errorf("changes in the middle of the month: %s", got)
		}
		l.goTo(2026, 12, 1)
		if got := l.billed(l.leo); got != "FLAT:2026-11 7500, FLAT:2026-12 4000" {
			t.Errorf("December: %s", got)
		}
		l.balanced(rec, "after the changes")
	})
	t.Run("an earlier change ends where a planned one begins, and a planned one can be taken back", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		first := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3))), 0).SubscriptionId
		plan := func(m, d int, menu mealsv1.MealMenu, weekdays ...int32) *mealsv1.MealPlan {
			return &mealsv1.MealPlan{Weekdays: weekdays, Menu: menu, FirstDay: day(2026, m, d)}
		}
		l.clock.Set(at(2026, 11, 10, 9, 0))
		if _, err := l.change(mirjam, l.leo, first, plan(12, 1, veg, 2)); err != nil {
			t.Fatal(err)
		}
		if _, err := l.change(mirjam, l.leo, first, plan(11, 17, mealsv1.MealMenu_MEAL_MENU_VEGAN, 2, 4)); err != nil {
			t.Errorf("another menu before the planned change: %v", err)
		}
		list := func() string {
			return l.one(`SELECT string_agg(first_day || '..' || coalesce(last_day::text, '') || ' ' || menu || ' ' || weekdays, ', ' ORDER BY first_day) FROM meal_subscriptions`)
		}
		three := "2026-11-03..2026-11-16 VEGETARIAN 10, 2026-11-17..2026-11-30 VEGAN 10, 2026-12-01.. VEGETARIAN 2"
		if got := list(); got != three {
			t.Errorf("the subscriptions: %s", got)
		}
		l.balanced(rec, "three in a row")
		st := l.get(mirjam, l.leo)
		if len(st.Subscriptions) != 3 || st.Subscriptions[0].CanWithdraw || !st.Subscriptions[1].CanWithdraw || !st.Subscriptions[2].CanWithdraw {
			t.Fatalf("what she can take back: %v", st.Subscriptions)
		}
		want(t, "the one that runs", l.withdraw(mirjam, abo(st, 0).SubscriptionId), codes.FailedPrecondition, "subscription_begun")
		// A first day before another planned subscription would drop what lies between.
		_, err := l.change(mirjam, l.leo, abo(st, 2).SubscriptionId, plan(11, 12, veg, 2, 4))
		want(t, "over another one", err, codes.FailedPrecondition, "already_subscribed")
		// The one in between: the first goes on until December begins.
		if err := l.withdraw(mirjam, abo(st, 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if got := list(); got != "2026-11-03..2026-11-30 VEGETARIAN 10, 2026-12-01.. VEGETARIAN 2" {
			t.Errorf("after the vegan days were taken back: %s", got)
		}
		if err := l.withdraw(thomas, abo(st, 2).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if got := list(); got != "2026-11-03.. VEGETARIAN 10" || l.told(meals.KindWithdrawn) != "Mirjam" {
			t.Errorf("after December was taken back: %s, told %q", got, l.told(meals.KindWithdrawn))
		}
		l.balanced(rec, "as it was")
	})
	t.Run("the end the office set stays through every change", func(t *testing.T) {
		for _, who := range []string{mirjam, thomas} {
			l := newLunch(t)
			rec := newRecord()
			id := abo(l.subscribe(l.as(thomas), l.leo, tueThu(day(2026, 11, 3))), 0).SubscriptionId
			l.clock.Set(at(2026, 11, 10, 9, 0))
			if _, err := l.end(thomas, l.leo, 2026, 11, 19); err != nil {
				t.Fatal(err)
			}
			vegan := tueThu(day(2026, 11, 17))
			vegan.Menu = mealsv1.MealMenu_MEAL_MENU_VEGAN
			st, err := l.change(who, l.leo, id, vegan)
			if err != nil {
				t.Fatal(err)
			}
			if x := abo(st, 1); x.EndedOn == nil || !proto.Equal(x.LastDay, day(2026, 11, 19)) || abo(st, 0).EndedOn != nil {
				t.Errorf("%s: after the change: %v", who, st.Subscriptions)
			}
			if err := l.withdraw(who, abo(st, 1).SubscriptionId); err != nil {
				t.Fatal(err)
			}
			st = l.get(who, l.leo)
			if x := abo(st, 0); len(st.Subscriptions) != 1 || x.EndedOn == nil || !proto.Equal(x.LastDay, day(2026, 11, 19)) {
				t.Errorf("%s: taken back: %v", who, st.Subscriptions)
			}
			// Only the office takes the end back.
			want(t, "by a guardian", l.goOn(mirjam, id), codes.PermissionDenied, "end")
			if err := l.goOn(thomas, id); err != nil {
				t.Fatal(err)
			}
			if x := abo(l.get(thomas, l.leo), 0); x.EndedOn != nil || x.LastDay != nil || l.told(meals.KindResumed) != "Mirjam" {
				t.Errorf("%s: the end taken back: %v, told %q", who, x, l.told(meals.KindResumed))
			}
			want(t, "without an end", l.goOn(thomas, id), codes.FailedPrecondition, "not_ended")
			l.balanced(rec, "the end taken back")
		}
	})
	t.Run("what goes on again is only what ended because of the planned one", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		first := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3))), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		if _, err := l.end(thomas, l.leo, 2026, 11, 30); err != nil {
			t.Fatal(err)
		}
		st := l.subscribe(l.as(thomas), l.leo, tueThu(day(2026, 12, 1)))
		if err := l.withdraw(thomas, abo(st, 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if x := abo(l.get(thomas, l.leo), 0); x.EndedOn == nil || !proto.Equal(x.LastDay, day(2026, 11, 30)) {
			t.Errorf("the end set for November: %v", x)
		}
		// The day before a planned one is an end for the office.
		if err := l.goOn(thomas, first); err != nil {
			t.Fatal(err)
		}
		if st, _ = l.change(thomas, l.leo, first, tueThu(day(2026, 12, 1))); len(st.GetSubscriptions()) != 2 {
			t.Errorf("a planned change: %v", st)
		}
		if st, err := l.end(thomas, l.leo, 2026, 11, 30); err != nil || len(st.Subscriptions) != 1 || abo(st, 0).EndedOn == nil {
			t.Errorf("ended on the day before the planned one: %v, %v", st, err)
		}
		l.balanced(rec, "ended in November")
	})
	t.Run("the end is taken back on every one that carries it, and an earlier end replaces it", func(t *testing.T) {
		l := newLunch(t)
		first := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3))), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		for _, m := range []int{1, 12} {
			if _, err := l.change(mirjam, l.leo, first, tueThu(day(2026+m%12, m, 5))); err != nil {
				t.Fatal(err)
			}
		}
		ends := func() string {
			return l.one(`SELECT string_agg(coalesce(last_day::text, '-') || ' ' || coalesce(ended_on::text, '-'), ', ' ORDER BY first_day) FROM meal_subscriptions`)
		}
		for _, d := range []int{29, 15} {
			if _, err := l.end(thomas, l.leo, 2027, 1, d); err != nil {
				t.Fatal(err)
			}
		}
		if got := ends(); got != "2026-12-04 2027-01-15, 2027-01-04 2027-01-15, 2027-01-15 2027-01-15" {
			t.Errorf("an earlier end: %s", got)
		}
		if rows, err := l.svc.ListMealSubscriptions(l.as(thomas), &mealsv1.ListMealSubscriptionsRequest{}); err != nil || !proto.Equal(rows.Rows[0].Subscription.EndedOn, day(2027, 1, 15)) {
			t.Errorf("the list of the present ones: %v, %v", rows, err)
		}
		if err := l.goOn(thomas, abo(l.get(thomas, l.leo), 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if got := ends(); got != "2026-12-04 -, 2027-01-04 -, - -" {
			t.Errorf("the end taken back: %s", got)
		}
	})
	t.Run("an end holds for whoever subscribes anew before it, and staff book past it", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3)))
		st := l.get(mirjam, l.leo)
		l.clock.Set(at(2026, 11, 10, 9, 0))
		st, err := l.change(mirjam, l.leo, abo(st, 0).SubscriptionId, tueThu(day(2027, 1, 5)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.end(thomas, l.leo, 2027, 1, 15); err != nil {
			t.Fatal(err)
		}
		// A gap: the first one ends before the planned one, which is taken back and booked anew.
		l.exec(`UPDATE meal_subscriptions SET last_day = '2026-12-18' WHERE last_day = '2027-01-04'`)
		if err := l.withdraw(mirjam, abo(st, 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		st = l.subscribe(l.as(mirjam), l.leo, tueThu(day(2027, 1, 5)))
		if x := abo(st, 1); !proto.Equal(x.LastDay, day(2027, 1, 15)) || !proto.Equal(x.EndedOn, day(2027, 1, 15)) {
			t.Errorf("booked anew: %v", x)
		}
		if err := l.withdraw(mirjam, abo(st, 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if x := abo(l.subscribe(l.as(thomas), l.leo, tueThu(day(2027, 1, 5))), 1); x.LastDay != nil {
			t.Errorf("by the office: %v", x)
		}
		l.balanced(rec, "booked past the end")
	})
	t.Run("a weekday the school gave up does not hold the rest", func(t *testing.T) {
		l := newLunch(t)
		spielhausen, lernwil := l.sites()
		rec := l.record(spielhausen, lernwil)
		sub := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3))), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		set := l.settings()
		for _, s := range set.Sites {
			if s.SiteId == spielhausen {
				s.Weekdays = []int32{1, 2}
			}
		}
		save := func(d int) error {
			_, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, ValidFrom: day(2026, 11, d)})
			return err
		}
		want(t, "weekdays from a past day", save(9), codes.FailedPrecondition, "first_day_past")
		l.must(save(12))
		rec.save(set, time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), l.today())
		l.settle()
		plan := tueThu(day(2026, 11, 17))
		plan.Menu = mealsv1.MealMenu_MEAL_MENU_VEGAN
		if _, err := l.change(mirjam, l.leo, sub, plan); err != nil {
			t.Errorf("another menu: %v", err)
		}
		next := abo(l.get(mirjam, l.leo), 1).SubscriptionId
		plan.Weekdays, plan.FirstDay = []int32{2}, day(2026, 11, 24)
		if _, err := l.change(mirjam, l.leo, next, plan); err != nil {
			t.Errorf("without the weekday that is no more: %v", err)
		}
		plan.Weekdays, plan.FirstDay = []int32{2, 5}, day(2026, 11, 24)
		_, err := l.change(mirjam, l.leo, abo(l.get(mirjam, l.leo), 1).GetSubscriptionId(), plan)
		want(t, "a new weekday that is not served", err, codes.FailedPrecondition, "weekday_not_served")
		l.balanced(rec, "Thursday given up")
	})
	t.Run("the first site takes over the whole history of the school", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3)))
		save := func(m, d int, weekdays ...int32) {
			t.Helper()
			set := l.settings()
			set.Sites[0].Weekdays = weekdays
			if _, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, ValidFrom: day(2026, m, d)}); err != nil {
				t.Fatal(err)
			}
			rec.save(set, time.Date(2026, time.Month(m), d, 0, 0, 0, 0, time.UTC), l.today())
		}
		l.clock.Set(at(2026, 11, 10, 9, 0))
		save(11, 12, 1)
		l.settle()
		l.clock.Set(at(2026, 11, 20, 9, 0))
		rec.addSite(l.one(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`))
		save(11, 24, 1, 3)
		l.settle()
		l.balanced(rec, "after the first site")
		// The days until the 11th were eaten.
		if got := l.billed(l.leo); got != "FLAT:2026-11 7500" {
			t.Errorf("November costs %s", got)
		}
	})
	t.Run("a planned change moves with its date", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3)))
		for _, d := range []int{17, 24, 10} { // new, later, earlier
			set := l.settings()
			set.Sites[0].Weekdays = []int32{2, 4, 5}
			if _, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, ValidFrom: day(2026, 11, d)}); err != nil {
				t.Fatal(err)
			}
			rec.save(set, time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC), l.today())
			l.settle()
			l.balanced(rec, fmt.Sprint("from the ", d))
			if from := l.settings().ValidFrom; from.GetDay() != int32(d) {
				t.Errorf("the form shows the day %v, want the %d", from, d)
			}
		}
		if got := l.one(`SELECT count(*)::text FROM meal_weekdays`); got != "2" {
			t.Errorf("entries of the weekdays: %s", got)
		}
		if n := l.one(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED'`); n != "3" {
			t.Errorf("%s audit rows, want one per change", n)
		}
	})
}

// An export and a change of the same subscription at the same time: whoever comes first, the exported lines stay and the sum is right.
func TestLedger_whileAnExportRuns(t *testing.T) {
	for i := range 6 {
		l := newLunch(t)
		rec := newRecord()
		sub := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3))), 0).SubscriptionId
		var wg sync.WaitGroup
		var out []billing.Line
		wg.Go(func() {
			err := pgx.BeginFunc(context.Background(), l.pool, func(tx pgx.Tx) (err error) {
				out, err = billing.Take(context.Background(), tx, l.clock.Now(), billing.Selection{Feature: "meals", Month: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
				return
			})
			if err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			// The whole subscription moves before its first day: without the export its line would go.
			if _, err := l.change(thomas, l.leo, sub, &mealsv1.MealPlan{Weekdays: []int32{1}, Menu: veg, FirstDay: day(2026, 11, 3)}); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		l.balanced(rec, fmt.Sprint("round ", i))
		for _, e := range out {
			if l.one(`SELECT count(*)::text FROM billable_lines WHERE line_id = $1::uuid AND consumed_at IS NOT NULL AND amount_rappen = $2`, e.ID, e.Amount) != "1" {
				t.Errorf("round %d: the exported line %s is gone", i, e.Text)
			}
		}
	}
}
