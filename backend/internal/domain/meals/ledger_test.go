package meals_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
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
			l.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'UNTIL_CHRISTMAS', 'UNTIL_EASTER', 'MONTH', 'QUARTER']`)
			dice := rand.New(rand.NewPCG(seed, 7))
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
				p := &mealsv1.MealPlan{Weekdays: week(), Menu: mealsv1.MealMenu(1 + dice.IntN(3)), Period: mealsv1.MealPeriod(1 + dice.IntN(5)), FirstDay: day(d.Year(), int(d.Month()), d.Day())}
				if len(sites) > 0 {
					p.SiteId = sites[dice.IntN(len(sites))]
				}
				if dice.IntN(2) == 0 {
					p.DiscountHundredths, p.DiscountReason = int32(dice.IntN(10001)), "Test"
				}
				return p
			}
			wire := func(d time.Time) *mealsv1.CancelMealRequest {
				return &mealsv1.CancelMealRequest{IdempotencyKey: key(), StudentId: l.leo, Day: day(d.Year(), int(d.Month()), d.Day())}
			}
			by := func() context.Context { return l.as([]string{thomas, mirjam}[dice.IntN(2)]) }
			story := ""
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
						who, p.SiteId, p.DiscountHundredths, p.DiscountReason = mirjam, "", 0, ""
						if dice.IntN(4) > 0 {
							p.Period = sub.Period
						}
					}
					weeks := l.weeks(rec)
					_, err := l.svc.ChangeMeals(l.as(who), &mealsv1.ChangeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, SubscriptionId: sub.GetSubscriptionId(), Plan: p})
					if err == nil && who == mirjam {
						l.keeps(rec, weeks, "a guardian's change "+p.String())
					}
					return err
				}},
				{"took back a planned one", func() error {
					s := l.get(thomas, l.leo)
					if len(s.Subscriptions) == 0 {
						return status.Error(codes.NotFound, "none")
					}
					who, weeks := []string{thomas, mirjam}[dice.IntN(2)], l.weeks(rec)
					err := l.withdraw(who, abo(s, len(s.Subscriptions)-1).SubscriptionId)
					if err == nil && who == mirjam {
						l.keeps(rec, weeks, "a guardian took one back")
					}
					return err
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
				{"waived", func() error {
					var d time.Time
					if err := l.pool.QueryRow(context.Background(), `SELECT meal_date FROM meal_day_overrides WHERE cancelled_at IS NOT NULL AND waived_at IS NULL ORDER BY meal_date LIMIT 1`).Scan(&d); err != nil {
						return status.Error(codes.NotFound, "nothing cancelled")
					}
					return l.waive(l.as(thomas), day(d.Year(), int(d.Month()), d.Day()), "Test")
				}},
				{"new prices and weekdays", func() error {
					d := in(1, 50)
					set := l.settings()
					if shown, planned := set.ValidFrom, rec.planned(l.today()); (shown == nil) != (planned < 0) || (shown != nil && horizon.AddDate(0, 0, planned).Format(time.DateOnly) != fmt.Sprintf("%d-%02d-%02d", shown.Year, shown.Month, shown.Day)) {
						t.Fatalf("the form shows a change from %v, want day %d", shown, planned)
					}
					// Prices, weekdays, both, or the date alone.
					if dice.IntN(3) > 0 {
						set.PriceRappen = int64(5 * dice.IntN(300))
					}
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
			// The last schools change how they bill, too: per meal, a flat rate with other amounts, or not in Schulkern.
			if seed >= 8 {
				bill := func() error {
					n := l.today()
					from := time.Date(n.Year(), n.Month()+time.Month(1+dice.IntN(3)), 1, 0, 0, 0, 0, time.UTC)
					is, mode := billedAs{from: from, mode: "PER_MEAL"}, mealsv1.MealBillingMode_MEAL_BILLING_MODE_PER_MEAL
					w := &mealsv1.MealBilling{}
					switch dice.IntN(5) {
					case 0:
					case 1:
						is.mode, mode = "NONE", mealsv1.MealBillingMode_MEAL_BILLING_MODE_NONE
					default:
						is.mode, mode = "FLAT", mealsv1.MealBillingMode_MEAL_BILLING_MODE_FLAT
						for n := range is.rates {
							is.rates[n] = int64(5 * dice.IntN(3000) * min(1, dice.IntN(6)))
							w.Rates = append(w.Rates, &mealsv1.MealFlatRate{Weekdays: int32(n), PriceRappen: is.rates[n]})
						}
					}
					w.Mode = mode
					set := l.settings()
					// Whatever is planned for later than this month goes with it.
					set.Billing = w
					planned := set.ValidFrom
					_, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, ValidFrom: planned, BillingFrom: day(from.Year(), int(from.Month()), 1)})
					if err == nil {
						// A planned change is moved, whichever of the two days is the later one.
						if len(rec.modes) > 0 && rec.modes[0].from.After(l.today()) {
							rec.modes = rec.modes[1:]
						}
						rec.bill(is)
					}
					return err
				}
				for _, name := range []string{"billed another way", "billed yet another way"} {
					events = append(events, struct {
						name string
						do   func() error
					}{name, bill})
				}
				back := struct {
					name string
					do   func() error
				}{"planned a change for later and took it back", func() error {
					// Often under a flat rate: that is where a month is written anew.
					for range 3 {
						if rec.mode(l.today().AddDate(0, 0, 50)).mode != "FLAT" {
							if err := bill(); err != nil {
								return err
							}
							l.settle()
						}
					}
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
					p.Period, p.FirstDay = s.Subscriptions[0].Period, day(d.Year(), int(d.Month()), d.Day())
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
				if after := l.taken(); len(after) < len(before) || (e.name != "exported" && after != before) {
					t.Fatalf("an exported line changed after%s", story)
				}
			}
			if n, _ := strconv.Atoi(l.one(`SELECT count(*)::text FROM billable_lines`)); n < 5 || l.today().Before(time.Date(2027, 8, 20, 0, 0, 0, 0, time.UTC)) {
				t.Errorf("on %s, with %d lines: the story tests nothing", l.today().Format(time.DateOnly), n)
			}

		})
	}
}

// Whatever a guardian does, in whatever order: no week of a running billing period has fewer booked weekdays than before (REQ-CUST-OPS-003). She
// tries any weekdays from any day, mostly from a Monday, takes planned ones back and ends; now and then a month is exported, and the office ends,
// takes the end back or sets a reduction, which none of her changes touches.
func TestGuardian_neverFewerMealsInARunningPeriod(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			l, rec := newLunch(t), newRecord()
			l.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'UNTIL_CHRISTMAS', 'UNTIL_EASTER', 'MONTH', 'QUARTER']`)
			dice := rand.New(rand.NewPCG(seed, 11))
			kind := []mealsv1.MealPeriod{month, month, month, mealsv1.MealPeriod_MEAL_PERIOD_QUARTER, mealsv1.MealPeriod_MEAL_PERIOD_YEAR, christmas}[dice.IntN(6)]
			plan := func(kind mealsv1.MealPeriod) *mealsv1.MealPlan {
				d := l.today().AddDate(0, 0, dice.IntN(30))
				if dice.IntN(3) > 0 {
					d = d.AddDate(0, 0, (8-int(d.Weekday()))%7)
				}
				p := &mealsv1.MealPlan{Menu: mealsv1.MealMenu(1 + dice.IntN(3)), Period: kind, FirstDay: day(d.Year(), int(d.Month()), d.Day())}
				for w := range int32(5) {
					if dice.IntN(2) == 0 {
						p.Weekdays = append(p.Weekdays, w+1)
					}
				}
				return p
			}
			done, refusals, story := map[string]int{}, 0, ""
			list := func() string {
				return l.one(`SELECT coalesce(string_agg(period_kind || ' ' || weekdays || ' ' || first_day || '..' || coalesce(last_day::text, ''), ', ' ORDER BY first_day), '') FROM meal_subscriptions`)
			}
			for range 150 {
				s, before, what, had := l.get(mirjam, l.leo), l.weeks(rec), "changed", list()
				var err error
				switch n := len(s.Subscriptions); {
				case n == 0:
					what = "subscribed"
					p := plan(kind)
					if f := p.FirstDay; fmt.Sprintf("%d-%02d-%02d", f.Year, f.Month, f.Day) > before.ends {
						before.ends = "" // a new lunch after the end
					}
					_, err = l.svc.SubscribeMeals(l.as(mirjam), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: p})
				case dice.IntN(6) == 0:
					what = "withdrawn"
					err = l.withdraw(mirjam, abo(s, dice.IntN(n)).SubscriptionId)
				case dice.IntN(12) == 0 && len(s.EndDays) > 0:
					what = "ended"
					_, err = l.svc.EndMeals(l.as(mirjam), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: s.EndDays[0]})
				default:
					sub := abo(s, dice.IntN(n))
					p := plan(sub.Period)
					if dice.IntN(5) == 0 {
						p.Period = kind
					}
					if dice.IntN(5) == 0 {
						p.Weekdays = sub.Weekdays
					}
					_, err = l.change(mirjam, l.leo, sub.SubscriptionId, p)
				}
				if status.Code(err) == codes.Internal || status.Code(err) == codes.Unknown {
					t.Fatalf("%s: %v after%s", what, err, story)
				}
				if err == nil {
					done[what]++
					story += " " + what + ","
					l.keeps(rec, before, what+" "+had+" to "+list())
					l.balanced(rec, "after"+story)
				} else {
					refusals++
				}
				if s = l.get(thomas, l.leo); len(s.Subscriptions) > 0 && dice.IntN(6) == 0 {
					sub := abo(s, dice.IntN(len(s.Subscriptions)))
					d := l.today().AddDate(0, 0, 1+dice.IntN(40))
					switch on := day(d.Year(), int(d.Month()), d.Day()); {
					case sub.EndedOn != nil && dice.IntN(3) > 0:
						what, err = "the end taken back", l.goOn(thomas, sub.SubscriptionId)
					case dice.IntN(2) == 0:
						what = "ended by the office"
						_, err = l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: on})
					default:
						what = "reduced"
						_, err = l.change(thomas, l.leo, sub.SubscriptionId, &mealsv1.MealPlan{Weekdays: sub.Weekdays, Menu: sub.Menu, Period: sub.Period, FirstDay: on, DiscountHundredths: int32(dice.IntN(3) * 1000), DiscountReason: "Test"})
					}
					if status.Code(err) == codes.Internal || status.Code(err) == codes.Unknown {
						t.Fatalf("%s: %v after%s", what, err, story)
					}
					if err == nil {
						done[what]++
						story += " " + what + ","
						l.balanced(rec, "after"+story)
					}
				}
				switch dice.IntN(5) {
				case 0:
					l.clock.Advance(time.Duration(1+dice.IntN(4)) * 24 * time.Hour)
					l.settle()
				case 1:
					if err := pgx.BeginFunc(context.Background(), l.pool, func(tx pgx.Tx) error {
						_, err := billing.Take(context.Background(), tx, l.clock.Now(), billing.Selection{Feature: "meals", Month: l.today().AddDate(0, dice.IntN(2), 0)}, l.today())
						return err
					}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if done["changed"] < 6 || refusals < 15 {
				t.Errorf("the story tests nothing: %v, %d refusals", done, refusals)
			}
			t.Logf("%s: %v, %d refusals", kind, done, refusals)
		})
	}
}

// The cases of the review that a patch per line got wrong, each on its own.
func TestLedger_whatAPatchPerLineGotWrong(t *testing.T) {
	t.Run("a weekday the site gives up credits only the days to come", func(t *testing.T) {
		l := newLunch(t)
		spielhausen, lernwil := l.sites()
		rec := l.record(spielhausen, lernwil)
		l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
		l.clock.Set(at(2026, 11, 20, 10, 0))
		set := l.settings()
		for _, s := range set.Sites {
			if s.SiteId == spielhausen {
				s.Weekdays = []int32{1, 2}
			}
		}
		if _, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, ValidFrom: day(2026, 11, 19)}); status.Convert(err).Message() != "first_day_past" {
			t.Errorf("weekdays from a past day: %v", err)
		}
		if _, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set}); err != nil {
			t.Fatal(err)
		}
		rec.save(set, time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC), l.today())
		l.settle()
		l.balanced(rec, "Thursday given up")
		// Thursdays 5, 12 and 19 November were eaten.
		if got := l.one(`SELECT sum(amount_rappen)::text FROM billable_lines WHERE account_key LIKE '%:4'`); got != "2850" {
			t.Errorf("the Thursdays cost %s, want three meals", got)
		}
	})
	t.Run("a waiver stays with its day", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
		if err := l.cancel(l.as(mirjam), l.leo, day(2026, 11, 19)); err != nil {
			t.Fatal(err)
		}
		if err := l.waive(l.as(thomas), day(2026, 11, 19), "krank"); err != nil {
			t.Fatal(err)
		}
		l.balanced(rec, "waived in advance")
		plan := tueThu(christmas, day(2026, 11, 10))
		plan.Menu = mealsv1.MealMenu_MEAL_MENU_VEGAN
		if _, err := l.change(mirjam, l.leo, abo(l.get(mirjam, l.leo), 0).SubscriptionId, plan); err != nil {
			t.Fatal(err)
		}
		l.balanced(rec, "another menu")
		if n := l.one(`SELECT count(*)::text FROM billable_lines`); n != "3" {
			t.Errorf("%s lines, want the two weekdays and the waiver: a menu costs nothing", n)
		}
		if _, err := l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: day(2026, 11, 12)}); err != nil {
			t.Fatal(err)
		}
		l.balanced(rec, "ended before the waived day")
	})
	t.Run("what a guardian changes in a running period", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
		change := func(who string, kind mealsv1.MealPeriod, month, first int, weekdays ...int32) error {
			s := l.get(who, l.leo)
			_, err := l.change(who, l.leo, abo(s, len(s.Subscriptions)-1).SubscriptionId, &mealsv1.MealPlan{Weekdays: weekdays, Menu: veg, Period: kind, FirstDay: day(2026, month, first)})
			return err
		}
		// Before her first meal she may still choose.
		if err := change(mirjam, christmas, 11, 3, 2); err != nil {
			t.Errorf("fewer weekdays before the first meal: %v", err)
		}
		if err := change(mirjam, christmas, 11, 3, 2, 4); err != nil {
			t.Fatal(err)
		}
		l.clock.Set(at(2026, 11, 10, 9, 0))
		total := func() string { return l.one(`SELECT sum(amount_rappen)::text FROM billable_lines`) }
		// A swap in the middle of a week could leave it without a meal, and Friday for Tuesday in every second week the lunch without a bill.
		want(t, "other weekdays from a Thursday", change(mirjam, christmas, 11, 12, 1, 2), codes.FailedPrecondition, "mid_period")
		want(t, "one weekday from a Monday", change(mirjam, christmas, 11, 16, 2), codes.FailedPrecondition, "mid_period")
		want(t, "another billing from a Monday", change(mirjam, mealsv1.MealPeriod_MEAL_PERIOD_YEAR, 11, 16, 2, 4), codes.FailedPrecondition, "mid_period")
		if total() != "13300" {
			t.Errorf("a refused change moved the bill to %s", total())
		}
		if err := change(mirjam, christmas, 11, 16, 1, 5); err != nil {
			t.Errorf("Monday and Friday from a Monday: %v", err)
		}
		want(t, "and from the Wednesday after it back", change(mirjam, christmas, 11, 18, 2, 4), codes.FailedPrecondition, "mid_period")
		if err := change(mirjam, christmas, 11, 18, 1, 3, 5); err != nil {
			t.Errorf("one more from a Wednesday: %v", err)
		}
		more := total()
		want(t, "the added weekday away again", change(mirjam, christmas, 11, 23, 1, 5), codes.FailedPrecondition, "mid_period")
		if total() != more {
			t.Errorf("a refused change moved the bill from %s to %s", more, total())
		}
		s := l.get(mirjam, l.leo)
		if _, err := l.change(mirjam, l.leo, abo(s, len(s.Subscriptions)-1).SubscriptionId, &mealsv1.MealPlan{Weekdays: []int32{1, 3, 5}, Menu: mealsv1.MealMenu_MEAL_MENU_VEGAN, Period: christmas, FirstDay: day(2026, 11, 19)}); err != nil {
			t.Errorf("another menu from a Thursday: %v", err)
		}
		if err := change(thomas, christmas, 11, 24, 2); err != nil {
			t.Errorf("the office: %v", err)
		}
		l.balanced(rec, "after the changes")
	})
	t.Run("the changes that are always open to a guardian", func(t *testing.T) {
		start := func(kind mealsv1.MealPeriod) (*lunch, *record, func(month, first int, weekdays ...int32) error) {
			l := newLunch(t)
			rec := newRecord()
			l.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'UNTIL_CHRISTMAS', 'MONTH']`)
			l.subscribe(l.as(mirjam), l.leo, tueThu(kind, day(2026, 11, 3)))
			l.clock.Set(at(2026, 11, 10, 9, 0))
			return l, rec, func(m, d int, weekdays ...int32) error {
				s := l.get(mirjam, l.leo)
				_, err := l.change(mirjam, l.leo, abo(s, len(s.Subscriptions)-1).SubscriptionId, &mealsv1.MealPlan{Weekdays: weekdays, Menu: veg, Period: kind, FirstDay: day(2026, m, d)})
				return err
			}
		}
		// From a Monday on as many meals per week, although holidays take one of the new days.
		l, rec, change := start(christmas)
		l.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Brücke', '2026-11-20', '2026-11-20' FROM academic_years WHERE period @> '2026-11-20'::date`)
		if err := change(11, 16, 2, 5); err != nil {
			t.Errorf("Tuesday and Friday from a Monday: %v", err)
		}
		l.balanced(rec, "from a Monday")

		// The weekdays an import chose are nobody's choice yet: she names others from any day, as many as before, and the billing stays.
		l, rec, change = start(christmas)
		l.exec(`UPDATE meal_subscriptions SET weekdays_unconfirmed = true`)
		want(t, "fewer than the import had", change(11, 12, 5), codes.FailedPrecondition, "mid_period")
		if err := change(11, 12, 1, 5); err != nil {
			t.Errorf("answering the import: %v", err)
		}
		want(t, "a second answer", change(11, 13, 2, 4), codes.FailedPrecondition, "mid_period")
		l.balanced(rec, "after the answer")
	})
	t.Run("an earlier change ends where a planned one begins, and a planned one can be taken back", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'UNTIL_CHRISTMAS', 'MONTH']`)
		first := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3))), 0).SubscriptionId
		plan := func(m, d int, menu mealsv1.MealMenu, weekdays ...int32) *mealsv1.MealPlan {
			return &mealsv1.MealPlan{Weekdays: weekdays, Menu: menu, Period: month, FirstDay: day(2026, m, d)}
		}
		l.clock.Set(at(2026, 11, 10, 9, 0))
		if _, err := l.change(mirjam, l.leo, first, plan(12, 1, veg, 2)); err != nil {
			t.Fatal(err)
		}
		vegan := plan(11, 17, mealsv1.MealMenu_MEAL_MENU_VEGAN, 2, 4)
		// The quote is what the change holds for: Tuesday and Thursday of two weeks.
		if q, err := l.svc.QuoteMeals(l.as(mirjam), &mealsv1.QuoteMealsRequest{StudentId: l.leo, SubscriptionId: first, Plan: vegan}); err != nil || q.Meals != 4 {
			t.Errorf("the quote before a planned change: %v, %v", q, err)
		}
		if _, err := l.change(mirjam, l.leo, first, vegan); err != nil {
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
		// The one in between: the first goes on until December begins.
		if err := l.withdraw(mirjam, abo(st, 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if got := list(); got != "2026-11-03..2026-11-30 VEGETARIAN 10, 2026-12-01.. VEGETARIAN 2" {
			t.Errorf("after the vegan days were taken back: %s", got)
		}
		if err := l.withdraw(mirjam, abo(st, 2).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if got := list(); got != "2026-11-03.. VEGETARIAN 10" {
			t.Errorf("after December was taken back: %s", got)
		}
		l.balanced(rec, "as it was")
		// More weekdays from the middle of the month are booked: taking them back would leave the running month with less.
		if _, err := l.change(mirjam, l.leo, first, plan(11, 18, veg, 2, 3, 4)); err != nil {
			t.Fatal(err)
		}
		planned := abo(l.get(mirjam, l.leo), 1)
		if planned.CanWithdraw {
			t.Error("she takes a weekday of the running month back")
		}
		want(t, "the added weekday", l.withdraw(mirjam, planned.SubscriptionId), codes.FailedPrecondition, "subscription_begun")
		if err := l.withdraw(thomas, planned.SubscriptionId); err != nil {
			t.Errorf("the office: %v", err)
		}
		if got := list(); got != "2026-11-03.. VEGETARIAN 10" || l.told(meals.KindWithdrawn) != "Mirjam" {
			t.Errorf("after the office took it back: %s, told %q", got, l.told(meals.KindWithdrawn))
		}
		l.balanced(rec, "without Wednesday")

		// Tuesday the 24th on is planned as vegan: a swap before it counts the days of its last week that are left.
		if _, err := l.change(mirjam, l.leo, first, plan(11, 25, mealsv1.MealMenu_MEAL_MENU_VEGAN, 2, 4)); err != nil {
			t.Fatal(err)
		}
		_, err := l.change(mirjam, l.leo, first, plan(11, 16, veg, 1, 5))
		if err != nil {
			t.Errorf("Monday and Friday, whose Monday is before the vegan days: %v", err)
		}
		_, err = l.change(mirjam, l.leo, abo(l.get(mirjam, l.leo), 1).SubscriptionId, plan(11, 16, veg, 4, 5))
		want(t, "Thursday and Friday, which the last week has not", err, codes.FailedPrecondition, "short_week:2026-11-24")
		// A first day before another planned subscription would drop what lies between.
		_, err = l.change(mirjam, l.leo, abo(l.get(mirjam, l.leo), 2).SubscriptionId, plan(11, 12, veg, 2, 4))
		want(t, "over another one", err, codes.FailedPrecondition, "already_subscribed")
		l.balanced(rec, "Monday and Friday")
	})
	t.Run("the end and the reduction the office set stay through every change", func(t *testing.T) {
		for _, who := range []string{mirjam, thomas} {
			l := newLunch(t)
			rec := newRecord()
			l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH']`)
			plan := tueThu(month, day(2026, 11, 3))
			plan.DiscountHundredths, plan.DiscountReason = 1200, "Test"
			l.subscribe(l.as(thomas), l.leo, plan)
			l.clock.Set(at(2026, 11, 10, 9, 0))
			if _, err := l.end(thomas, l.leo, 2026, 11, 19); err != nil {
				t.Fatal(err)
			}
			total := func() string { return l.one(`SELECT sum(amount_rappen)::text FROM billable_lines`) }
			billed := total()
			vegan := tueThu(month, day(2026, 11, 17))
			vegan.Menu = mealsv1.MealMenu_MEAL_MENU_VEGAN
			if who == thomas {
				vegan.DiscountHundredths, vegan.DiscountReason = 1200, "Test"
			}
			id := abo(l.get(who, l.leo), 0).SubscriptionId
			if q, err := l.svc.QuoteMeals(l.as(who), &mealsv1.QuoteMealsRequest{StudentId: l.leo, SubscriptionId: id, Plan: vegan}); err != nil || q.Meals != 2 {
				t.Errorf("%s: the quote after an end: %v, %v", who, q, err)
			}
			st, err := l.change(who, l.leo, id, vegan)
			if err != nil {
				t.Fatal(err)
			}
			if x := abo(st, 1); x.EndedOn == nil || !proto.Equal(x.LastDay, day(2026, 11, 19)) || x.DiscountHundredths != 1200 || abo(st, 0).EndedOn != nil || total() != billed {
				t.Errorf("%s: after the change: %v, billed %s, before %s", who, st.Subscriptions, total(), billed)
			}
			if err := l.withdraw(who, abo(st, 1).SubscriptionId); err != nil {
				t.Fatal(err)
			}
			st = l.get(who, l.leo)
			if x := abo(st, 0); len(st.Subscriptions) != 1 || x.EndedOn == nil || !proto.Equal(x.LastDay, day(2026, 11, 19)) || total() != billed {
				t.Errorf("%s: taken back: %v, billed %s, before %s", who, st.Subscriptions, total(), billed)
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
		l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH']`)
		first := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3))), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		if _, err := l.end(thomas, l.leo, 2026, 11, 30); err != nil {
			t.Fatal(err)
		}
		st := l.subscribe(l.as(thomas), l.leo, tueThu(month, day(2026, 12, 1)))
		if err := l.withdraw(thomas, abo(st, 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if x := abo(l.get(thomas, l.leo), 0); x.EndedOn == nil || !proto.Equal(x.LastDay, day(2026, 11, 30)) {
			t.Errorf("the end set for November: %v", x)
		}
		// The reduction finance planned is not hers to take back; the day before a planned one is an end for the office.
		if err := l.goOn(thomas, first); err != nil {
			t.Fatal(err)
		}
		reduced := tueThu(month, day(2026, 12, 1))
		reduced.DiscountHundredths, reduced.DiscountReason = 1200, "Test"
		if st, _ = l.change(thomas, l.leo, first, reduced); len(st.GetSubscriptions()) != 2 || abo(l.get(mirjam, l.leo), 1).CanWithdraw || !abo(st, 1).CanWithdraw {
			t.Errorf("a planned reduction: %v", st)
		}
		if st, err := l.end(thomas, l.leo, 2026, 11, 30); err != nil || len(st.Subscriptions) != 1 || abo(st, 0).EndedOn == nil {
			t.Errorf("ended on the day before the planned one: %v, %v", st, err)
		}
		l.balanced(rec, "ended in November")
	})
	t.Run("a swap keeps the meals of a week that two months share", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH']`)
		sub := abo(l.subscribe(l.as(mirjam), l.leo, &mealsv1.MealPlan{Weekdays: []int32{1}, Menu: veg, Period: month, FirstDay: day(2026, 11, 3)}), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		swap := func(d int, weekday int32) error {
			_, err := l.change(mirjam, l.leo, sub, &mealsv1.MealPlan{Weekdays: []int32{weekday}, Menu: veg, Period: month, FirstDay: day(2026, 11, d)})
			return err
		}
		// Monday the 30th is November's, Thursday the 3rd is December's.
		want(t, "Thursday for Monday", swap(23, thursday), codes.FailedPrecondition, "short_week:2026-11-30")
		l.balanced(rec, "refused")
	})
	t.Run("the end stays through another billing period and back", func(t *testing.T) {
		for _, back := range []string{"withdrawn", "changed back", "subscribed anew"} {
			l := newLunch(t)
			rec := newRecord()
			l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH', 'UNTIL_CHRISTMAS']`)
			first := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3))), 0).SubscriptionId
			l.clock.Set(at(2026, 11, 10, 9, 0))
			if _, err := l.end(thomas, l.leo, 2027, 1, 29); err != nil {
				t.Fatal(err)
			}
			st, err := l.change(mirjam, l.leo, first, tueThu(christmas, day(2026, 12, 1)))
			if err != nil {
				t.Fatal(err)
			}
			planned := abo(st, 1)
			if !proto.Equal(planned.LastDay, day(2026, 12, 18)) || !proto.Equal(planned.EndedOn, day(2027, 1, 29)) {
				t.Errorf("until Christmas: %v", planned)
			}
			switch back {
			case "withdrawn":
				err = l.withdraw(mirjam, planned.SubscriptionId)
			case "changed back":
				_, err = l.change(mirjam, l.leo, planned.SubscriptionId, tueThu(month, day(2026, 12, 1)))
			default:
				_, err = l.svc.SubscribeMeals(l.as(mirjam), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: tueThu(month, day(2027, 1, 5))})
			}
			if err != nil {
				t.Fatal(err)
			}
			st = l.get(mirjam, l.leo)
			if x := st.Subscriptions[len(st.Subscriptions)-1]; !proto.Equal(x.LastDay, day(2027, 1, 29)) || !proto.Equal(x.EndedOn, day(2027, 1, 29)) {
				t.Errorf("%s: %v", back, st.Subscriptions)
			}
			l.clock.Set(at(2027, 2, 2, 9, 0))
			l.settle()
			if n := l.one(`SELECT count(*)::text FROM billable_lines WHERE account_key = 'MONTH:2027-02'`); n != "0" {
				t.Errorf("%s: February has %s lines", back, n)
			}
			l.balanced(rec, back)
		}
	})
	t.Run("the end is taken back on every one that carries it, and an earlier end replaces it", func(t *testing.T) {
		l := newLunch(t)
		l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH', 'UNTIL_CHRISTMAS']`)
		first := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3))), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		if _, err := l.end(thomas, l.leo, 2027, 1, 29); err != nil {
			t.Fatal(err)
		}
		if _, err := l.change(mirjam, l.leo, first, tueThu(christmas, day(2026, 12, 1))); err != nil {
			t.Fatal(err)
		}
		l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2027, 1, 5)))
		ends := func() string {
			return l.one(`SELECT string_agg(coalesce(last_day::text, '-') || ' ' || coalesce(ended_on::text, '-'), ', ' ORDER BY first_day) FROM meal_subscriptions`)
		}
		if _, err := l.end(thomas, l.leo, 2027, 1, 15); err != nil {
			t.Fatal(err)
		}
		if got := ends(); got != "2026-11-30 2027-01-15, 2026-12-18 2027-01-15, 2027-01-15 2027-01-15" {
			t.Errorf("an earlier end: %s", got)
		}
		if rows, err := l.svc.ListMealSubscriptions(l.as(thomas), &mealsv1.ListMealSubscriptionsRequest{}); err != nil || !proto.Equal(rows.Rows[0].Subscription.EndedOn, day(2027, 1, 15)) {
			t.Errorf("the list of the present ones: %v, %v", rows, err)
		}
		if err := l.goOn(thomas, abo(l.get(thomas, l.leo), 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if got := ends(); got != "2026-11-30 -, 2026-12-18 -, - -" {
			t.Errorf("the end taken back: %s", got)
		}
		l.clock.Set(at(2026, 12, 2, 9, 0))
		if _, err := l.end(thomas, l.leo, 2026, 12, 10); err != nil {
			t.Fatal(err)
		}
		if rows, err := l.svc.ListMealSubscriptions(l.as(thomas), &mealsv1.ListMealSubscriptionsRequest{}); err != nil || !proto.Equal(rows.Rows[0].Subscription.EndedOn, day(2026, 12, 10)) {
			t.Errorf("the list names no end: %v, %v", rows, err)
		}
	})
	t.Run("an end after a gap holds when the one behind the gap is taken back, and the quote knows it", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH', 'UNTIL_CHRISTMAS']`)
		l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
		st := l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2027, 1, 5)))
		l.clock.Set(at(2026, 11, 10, 9, 0))
		if _, err := l.end(thomas, l.leo, 2027, 1, 15); err != nil {
			t.Fatal(err)
		}
		if err := l.withdraw(mirjam, abo(st, 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		// Tuesdays and Thursdays from the 5th to the 14th of January.
		anew := tueThu(month, day(2027, 1, 5))
		q, err := l.svc.QuoteMeals(l.as(mirjam), &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: anew})
		if err != nil {
			t.Fatal(err)
		}
		st = l.subscribe(l.as(mirjam), l.leo, anew)
		if x := abo(st, 1); !proto.Equal(x.LastDay, day(2027, 1, 15)) || !proto.Equal(x.EndedOn, day(2027, 1, 15)) {
			t.Errorf("booked anew: %v", x)
		}
		billed := l.one(`SELECT sum(amount_rappen)::text FROM billable_lines WHERE account_key = 'MONTH:2027-01'`)
		if q.Meals != 4 || strconv.FormatInt(q.TotalRappen, 10) != billed {
			t.Errorf("the quote: %d meals, %d Rappen; billed %s", q.Meals, q.TotalRappen, billed)
		}
		// The office books past the end, and its quote says so.
		if err := l.withdraw(mirjam, abo(st, 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if q, err = l.svc.QuoteMeals(l.as(thomas), &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: anew}); err != nil || q.Meals != 8 {
			t.Errorf("the quote of the office: %v, %v", q, err)
		}
		l.balanced(rec, "withdrawn again")
	})
	t.Run("a refusal names its reason", func(t *testing.T) {
		start := func(kind mealsv1.MealPeriod, weekdays ...int32) func(m, d int, weekdays ...int32) error {
			l := newLunch(t)
			l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH', 'QUARTER', 'UNTIL_EASTER']`)
			sub := abo(l.subscribe(l.as(mirjam), l.leo, &mealsv1.MealPlan{Weekdays: weekdays, Menu: veg, Period: kind, FirstDay: day(2026, 11, 3)}), 0).SubscriptionId
			l.clock.Set(at(2026, 11, 10, 9, 0))
			if kind == month {
				if _, err := l.end(thomas, l.leo, 2026, 11, 27); err != nil {
					t.Fatal(err)
				}
			}
			return func(m, d int, weekdays ...int32) error {
				_, err := l.change(mirjam, l.leo, sub, &mealsv1.MealPlan{Weekdays: weekdays, Menu: veg, Period: kind, FirstDay: day(2026, m, d)})
				return err
			}
		}
		// The quarter ends on Thursday, 31 December, in the holidays: that week has no meal to keep.
		if err := start(mealsv1.MealPeriod_MEAL_PERIOD_QUARTER, tuesday)(11, 16, friday); err != nil {
			t.Errorf("Friday for Tuesday in a quarter: %v", err)
		}
		want(t, "Friday for Tuesday until Easter", start(mealsv1.MealPeriod_MEAL_PERIOD_UNTIL_EASTER, tuesday)(11, 16, friday), codes.FailedPrecondition, "short_week:2027-03-25")
		want(t, "fewer in a month the office has ended", start(month, tuesday, thursday)(11, 16, tuesday), codes.FailedPrecondition, "mid_period")
	})
	t.Run("in a running month she takes nothing back, and ends no month that was exported", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH']`)
		l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
		l.clock.Set(at(2026, 11, 10, 9, 0))
		if _, err := l.end(thomas, l.leo, 2026, 11, 12); err != nil {
			t.Fatal(err)
		}
		st := l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 23)))
		if len(st.Subscriptions) != 2 || st.Subscriptions[1].CanWithdraw {
			t.Fatalf("a second start in a running month: %v", st.Subscriptions)
		}
		want(t, "taking it back", l.withdraw(mirjam, st.Subscriptions[1].SubscriptionId), codes.FailedPrecondition, "subscription_begun")
		// December is billed and leaves early: she ends with January, not with November.
		l.clock.Set(at(2026, 11, 30, 9, 0))
		l.exec(`UPDATE meal_subscriptions SET first_day = '2026-12-01' WHERE last_day IS NULL`)
		l.settle()
		if err := pgx.BeginFunc(context.Background(), l.pool, func(tx pgx.Tx) error {
			_, err := billing.Take(context.Background(), tx, l.clock.Now(), billing.Selection{Feature: "meals"}, l.today())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if st = l.get(mirjam, l.leo); len(st.EndDays) != 2 || !proto.Equal(st.EndDays[0], day(2026, 12, 31)) {
			t.Errorf("the ends she can choose: %v", st.EndDays)
		}
		l.balanced(rec, "ended and begun again")
	})
	t.Run("a subscription until Christmas goes on to its end when the change after it is taken back", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		first := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3))), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		plan := tueThu(christmas, day(2026, 11, 17))
		plan.Menu = mealsv1.MealMenu_MEAL_MENU_VEGAN
		if err := l.cancel(l.as(mirjam), l.leo, day(2026, 11, 24)); err != nil {
			t.Fatal(err)
		}
		st, err := l.change(mirjam, l.leo, first, plan)
		if err != nil {
			t.Fatal(err)
		}
		if err := l.withdraw(mirjam, abo(st, 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		st = l.get(mirjam, l.leo)
		if len(st.Subscriptions) != 1 || !proto.Equal(abo(st, 0).LastDay, day(2026, 12, 18)) {
			t.Errorf("the subscriptions: %v", st.Subscriptions)
		}
		if d, _ := state(st, 24); d == nil || d.State != mealsv1.MealDayState_MEAL_DAY_STATE_CANCELLED {
			t.Errorf("the cancelled day: %v", d)
		}
		l.balanced(rec, "as it was")
	})
	t.Run("ending never drops a later subscription that was exported", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH']`)
		sub := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3))), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		if _, err := l.change(mirjam, l.leo, sub, &mealsv1.MealPlan{Weekdays: []int32{2}, Menu: veg, Period: month, FirstDay: day(2026, 12, 1)}); err != nil {
			t.Fatal(err)
		}
		end := func(who string) error {
			_, err := l.svc.EndMeals(l.as(who), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: day(2026, 11, 27)})
			return err
		}
		if err := pgx.BeginFunc(context.Background(), l.pool, func(tx pgx.Tx) error {
			_, err := billing.Take(context.Background(), tx, l.clock.Now(), billing.Selection{Feature: "meals", Month: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}, l.today())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		want(t, "the end before December", end(thomas), codes.FailedPrecondition, "coming_billed:2026-12-01")
		if abo(l.get(mirjam, l.leo), 1).CanWithdraw {
			t.Error("Mirjam takes back what was exported")
		}
		if err := l.withdraw(thomas, abo(l.get(thomas, l.leo), 1).SubscriptionId); err != nil {
			t.Fatal(err)
		}
		if err := end(thomas); err != nil {
			t.Errorf("after December was taken back: %v", err)
		}
		l.settle()
		l.balanced(rec, "ended")
	})
	t.Run("a swap of days names both, and a credit goes to who paid", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.exec(`UPDATE meal_settings SET periods = ARRAY['MONTH']`)
		sub := abo(l.subscribe(l.as(thomas), l.leo, tueThu(month, day(2026, 11, 3))), 0).SubscriptionId
		if _, err := l.export(thomas, key(), ""); err != nil {
			t.Fatal(err)
		}
		// The right billing moves on; the credit of what Mirjam paid still goes to her, the new meals to whoever pays then.
		l.exec(`UPDATE student_guardians SET billing = false WHERE student_id = $1::uuid`, l.leo)
		l.clock.Set(at(2026, 11, 10, 9, 0))
		if _, err := l.change(thomas, l.leo, sub, &mealsv1.MealPlan{Weekdays: []int32{3, 5}, Menu: veg, Period: month, FirstDay: day(2026, 11, 16)}); err != nil {
			t.Fatal(err)
		}
		l.balanced(rec, "after the swap")
		if got := l.one(`SELECT string_agg(amount_rappen || ' ' || array_to_string(service_days, ' ') || ' ' || coalesce(payer_emails, '-'), ', ' ORDER BY line_id) FROM billable_lines WHERE kind = 'meals.adjustment'`); got !=
			"-3800 2026-11-17 2026-11-19 2026-11-24 2026-11-26 mirjam@example.ch, 3800 2026-11-18 2026-11-20 2026-11-25 2026-11-27 -" {
			t.Errorf("the swap: %s", got)
		}
	})
	t.Run("a month names the day from which it can be less", func(t *testing.T) {
		l := newLunch(t)
		spielhausen, lernwil := l.sites()
		rec := l.record(spielhausen, lernwil)
		sub := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3))), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		less := func(m, d int) error {
			_, err := l.change(mirjam, l.leo, sub, &mealsv1.MealPlan{Weekdays: []int32{2}, Menu: veg, Period: month, FirstDay: day(2026, m, d)})
			return err
		}
		want(t, "in November", less(11, 24), codes.FailedPrecondition, "mid_period:2026-12-01")
		if err := less(12, 1); err != nil {
			t.Errorf("from December on: %v", err)
		}
		l.settle()
		l.balanced(rec, "less from December on")
	})
	t.Run("a weekday the school gave up does not hold the rest", func(t *testing.T) {
		l := newLunch(t)
		spielhausen, lernwil := l.sites()
		rec := l.record(spielhausen, lernwil)
		sub := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3))), 0).SubscriptionId
		l.clock.Set(at(2026, 11, 10, 9, 0))
		set := l.settings()
		for _, s := range set.Sites {
			if s.SiteId == spielhausen {
				s.Weekdays = []int32{1, 2}
			}
		}
		if _, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, ValidFrom: day(2026, 11, 12)}); err != nil {
			t.Fatal(err)
		}
		rec.save(set, time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), l.today())
		l.settle()
		plan := tueThu(christmas, day(2026, 11, 17))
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
		l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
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
		save(11, 12, 1, 2)
		l.settle()
		l.clock.Set(at(2026, 11, 20, 9, 0))
		rec.addSite(l.one(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`))
		save(11, 24, 1, 2, 3)
		l.settle()
		l.balanced(rec, "after the first site")
		// Thursday the 5th was eaten.
		if got := l.one(`SELECT sum(amount_rappen)::text FROM billable_lines WHERE account_key LIKE '%:4'`); got != "950" {
			t.Errorf("the Thursdays cost %s", got)
		}
	})
	t.Run("a planned change moves with its date", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
		move := func(d int, price int64) {
			t.Helper()
			set := l.settings()
			set.PriceRappen = price
			if price == 1000 {
				set.Sites[0].Weekdays = []int32{2, 4, 5}
			}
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
		move(17, 1000)
		move(24, 1000) // later
		move(10, 1000) // earlier
		if got := l.one(`SELECT count(*)::text || ' ' || (SELECT count(*) FROM meal_weekdays) FROM meal_prices`); got != "2 2" {
			t.Errorf("entries of the prices and weekdays: %s", got)
		}
		if n := l.one(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED'`); n != "3" {
			t.Errorf("%s audit rows, want one per change", n)
		}
	})
	t.Run("a waiver after the year change", func(t *testing.T) {
		l := newLunch(t)
		l.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28 Test', '[2027-08-16,2028-07-01)', '2026-08-17')`)
		l.subscribe(l.as(mirjam), l.leo, tueThu(mealsv1.MealPeriod_MEAL_PERIOD_YEAR, day(2026, 11, 3)))
		l.clock.Set(at(2027, 6, 24, 9, 0))
		if err := l.cancel(l.as(mirjam), l.leo, day(2027, 6, 29)); err != nil {
			t.Fatal(err)
		}
		l.clock.Set(at(2027, 8, 20, 9, 0))
		if err := l.waive(l.as(thomas), day(2027, 6, 29), "Test"); err != nil {
			t.Fatal(err)
		}
		if got := l.one(`SELECT coalesce(string_agg(service_from || ' ' || amount_rappen, ','), '') FROM billable_lines WHERE kind = 'meals.goodwill'`); got != "2027-06-29 -950" {
			t.Errorf("the waiver was announced, and its lines are: %q", got)
		}
	})
	t.Run("rounded once", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		plan := tueThu(christmas, day(2026, 11, 3))
		plan.DiscountHundredths, plan.DiscountReason = 3333, "Test"
		l.subscribe(l.as(thomas), l.leo, plan)
		for _, d := range []int{5, 12, 19, 26} {
			if err := l.cancel(l.as(thomas), l.leo, day(2026, 11, d)); err != nil {
				t.Fatal(err)
			}
			if err := l.waive(l.as(thomas), day(2026, 11, d), "Test"); err != nil {
				t.Fatal(err)
			}
			l.balanced(rec, fmt.Sprint("waived ", d))
		}
		if _, err := l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: day(2026, 11, 26)}); err != nil {
			t.Fatal(err)
		}
		l.balanced(rec, "ended")
		if got := l.one(`SELECT sum(amount_rappen)::text FROM billable_lines WHERE account_key LIKE '%:4'`); got != "0" {
			t.Errorf("four waived Thursdays and the end leave %s Rappen", got)
		}
		if got := l.one(`SELECT string_agg(DISTINCT coalesce(quantity_full, 0)::text, ',') FROM billable_lines WHERE kind = 'meals.goodwill'`); got != "0" {
			t.Errorf("a waiver says %s meals of a period", got)
		}
	})
	t.Run("a waiver before the night has billed the new price", func(t *testing.T) {
		l := newLunch(t)
		rec := newRecord()
		l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
		if err := l.cancel(l.as(mirjam), l.leo, day(2026, 11, 19)); err != nil {
			t.Fatal(err)
		}
		set := l.settings()
		set.PriceRappen = 1000
		if _, err := l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: set, ValidFrom: day(2026, 11, 17)}); err != nil {
			t.Fatal(err)
		}
		rec.save(set, time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), l.today())
		if s := l.get(thomas, l.leo); s.Days[5].CreditRappen != 1000 {
			t.Errorf("the credit of the 19th: %v", s.Days[5])
		}
		if err := l.waive(l.as(thomas), day(2026, 11, 19), "Test"); err != nil {
			t.Fatal(err)
		}
		if got := l.one(`SELECT amount_rappen::text FROM billable_lines WHERE kind = 'meals.goodwill'`); got != "-1000" {
			t.Errorf("the waiver credits %s", got)
		}
		l.settle()
		l.balanced(rec, "the new price and the waiver")
	})
	t.Run("a correction names the days it is about and their site", func(t *testing.T) {
		l := newLunch(t)
		spielhausen, lernwil := l.sites()
		rec := l.record(spielhausen, lernwil)
		lines := func() string {
			return l.one(`SELECT string_agg(CASE WHEN unit_rappen < 0 THEN '-' ELSE '+' END || quantity || ' ' || to_char(service_from, 'DD.MM.') || to_char(service_to, 'DD.MM.') || ' ' || s.name || ' ' || amount_rappen, ', ' ORDER BY line_id)
				FROM billable_lines l JOIN sites s USING (site_id)`)
		}
		plan := &mealsv1.MealPlan{Weekdays: []int32{monday, tuesday}, Menu: veg, Period: month, FirstDay: day(2026, 11, 3), SiteId: spielhausen}
		l.subscribe(l.as(thomas), l.leo, plan)
		l.clock.Set(at(2026, 11, 10, 7, 0))
		plan.FirstDay, plan.SiteId = day(2026, 11, 17), lernwil
		if _, err := l.change(thomas, l.leo, abo(l.get(thomas, l.leo), 0).SubscriptionId, plan); err != nil {
			t.Fatal(err)
		}
		// The same meals at the same price: nothing to pay, but another kitchen's cost from the 17th on.
		moved := "+8 03.11.30.11. Spielhausen 7600, -4 17.11.30.11. Spielhausen -3800, +4 17.11.30.11. Lernwil 3800"
		if got := lines(); got != moved {
			t.Errorf("the move:\n%s\nwant\n%s", got, moved)
		}
		l.balanced(rec, "moved")
		if _, err := l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: day(2026, 11, 23)}); err != nil {
			t.Fatal(err)
		}
		if got := lines(); got != moved+", -2 24.11.30.11. Lernwil -1900" {
			t.Errorf("the end: %s", got)
		}
		l.balanced(rec, "ended")
	})
	t.Run("the quote of a change knows the reduction", func(t *testing.T) {
		l := newLunch(t)
		plan := tueThu(christmas, day(2026, 11, 3))
		plan.DiscountHundredths, plan.DiscountReason = 5000, "Test"
		sub := abo(l.subscribe(l.as(thomas), l.leo, plan), 0).SubscriptionId
		wanted := tueThu(christmas, day(2026, 11, 10))
		full, err := l.svc.QuoteMeals(l.as(mirjam), &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: wanted})
		if err != nil {
			t.Fatal(err)
		}
		half, err := l.svc.QuoteMeals(l.as(mirjam), &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: wanted, SubscriptionId: sub})
		if err != nil || half.TotalRappen*2 != full.TotalRappen || half.TotalRappen == 0 {
			t.Errorf("half of %d: %v, %v", full.GetTotalRappen(), half, err)
		}
		_, err = l.svc.QuoteMeals(l.as(mirjam), &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: wanted, SubscriptionId: key()})
		want(t, "another subscription", err, codes.NotFound, "subscription")
	})
}

// An export and a change of the same subscription at the same time: whoever comes first, the exported lines stay and the sum is right.
func TestLedger_whileAnExportRuns(t *testing.T) {
	for i := range 6 {
		l := newLunch(t)
		rec := newRecord()
		sub := abo(l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3))), 0).SubscriptionId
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
			// The whole subscription moves before its first day: without the export its lines would go.
			if _, err := l.change(thomas, l.leo, sub, &mealsv1.MealPlan{Weekdays: []int32{1}, Menu: veg, Period: christmas, FirstDay: day(2026, 11, 3)}); err != nil {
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
