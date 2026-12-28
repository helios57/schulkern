package meals_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/billing"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// guests are the lines of the guest meals with their credits.
func (l *lunch) guests() string {
	return l.one(`SELECT coalesce(string_agg(kind || ' ' || amount_rappen, ', ' ORDER BY line_id), '') FROM billable_lines
		WHERE source_id IN (SELECT staff_meal_id FROM staff_meals WHERE kind = 'GUEST')`)
}

// A guest who was booked before the school changed how it bills costs what a single meal costs on her day (REQ-CUST-OPS-004, REQ-CUST-OPS-014).
func TestGuest_followsTheBilling(t *testing.T) {
	l := newLunch(t)
	if _, err := l.staff().BookStaffMeals(l.as(lukas), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), Day: day(2026, 12, 10), GuestMenu: veg, Guest: "Frau Muster"}); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		to   *mealsv1.MealBilling
		want string
	}{{flat(1200), "meals.guest 1200"}, {mode(notHere), ""}, {flat(0), ""}, {mode(perMeal), "meals.guest 950"}} {
		l.must(l.bills(x.to, 2026, 12))
		l.settle()
		if got := l.guests(); got != x.want {
			t.Errorf("a guest with %v: %q, want %q", x.to.Mode, got, x.want)
		}
	}
	// Her line has left: it stays and gets its credit, once, also when the guest does not come after all.
	l.exec(`UPDATE billable_lines SET consumed_at = now()`)
	for _, want := range []string{"meals.guest 950, meals.adjustment -950", "meals.guest 950, meals.adjustment -950"} {
		l.must(l.bills(mode(notHere), 2026, 12))
		l.settle()
		if got := l.guests(); got != want {
			t.Errorf("exported: %s", got)
		}
	}
	l.must(l.bills(flat(1200), 2026, 12))
	l.settle()
	if got := l.guests(); got != "meals.guest 950, meals.adjustment -950, meals.guest 1200" {
		t.Errorf("exported, and billed again: %s", got)
	}
	id := l.own(lukas, "").Meals[0].StaffMealId
	if _, err := l.staff().CancelStaffMeal(l.as(lukas), &mealsv1.CancelStaffMealRequest{IdempotencyKey: key(), StaffMealId: id}); err != nil {
		t.Fatal(err)
	}
	if got := l.one(`SELECT string_agg(amount_rappen::text, ', ' ORDER BY line_id) FROM billable_lines`); got != "950, -950" {
		t.Errorf("cancelled: %s", got)
	}
}

// Nobody pays a single meal after her last day, and nobody cooks it.
func TestStaffMeals_afterTheLastDay(t *testing.T) {
	l := newLunch(t)
	for _, d := range []int{17, 24} {
		l.must(l.eats(lukas, "", day(2026, 11, d)))
	}
	l.exec(`INSERT INTO staff_exits (user_id, last_day, planned_at, row_version) VALUES ($1::uuid, '2026-11-20', '2026-11-02', 1)`, l.user(lukas))
	l.settle()
	if got := l.grownups(); got != "DAY:2026-11-17 1 475" || l.count(day(2026, 11, 24)) != 0 {
		t.Errorf("billed: %s", got)
	}
	want(t, "a meal after the last day", l.eats(andrea, l.user(lukas), day(2026, 11, 26)), codes.FailedPrecondition, "no_lunch_day")
}

// The night and somebody who cancels hold what they need in the same order: the lunch of the person first, then her rows (AGENTS §10).
func TestNight_neverInTheWayOfACancellation(t *testing.T) {
	l := newLunch(t)
	l.must(l.eats(lukas, "", day(2026, 11, 17)))
	ctx := context.Background()
	done := make(chan error, 1)
	if err := pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('meals-staff:' || $1))`, l.user(lukas)); err != nil {
			return err
		}
		go func() { done <- meals.SettleNow(ctx, l.svc) }()
		testfx.Eventually(t, "the night waits for his lunch", func() bool {
			return l.one(`SELECT count(*)::text FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`) == "1"
		})
		_, err := tx.Exec(ctx, `SELECT 1 FROM staff_meals FOR UPDATE`)
		return err
	}); err != nil {
		t.Errorf("the cancellation: %v", err)
	}
	if err := <-done; err != nil {
		t.Errorf("the night: %v", err)
	}
}

// A plan that is taken back takes along the month that was billed in advance for it, also at the flat rate and for the staff.
func TestLedger_aPlanTakenBackLeavesNoMonth(t *testing.T) {
	l := newLunch(t)
	l.must(l.bills(flat(950), 2026, 12))
	l.must(l.weekly(lukas, "", day(2026, 11, 3), 2))
	l.must(l.weekly(lukas, "", day(2027, 1, 12), 2, 4))
	l.must(l.weekly(lukas, "", day(2027, 1, 12), 2))
	l.must(l.weekly(lukas, "", day(2026, 11, 30), 1, 2, 4))
	if got := l.grownups(); strings.Contains(got, "2027-01") {
		t.Errorf("January is billed before its turn: %s", got)
	}
}

// adultBalanced fails when an account of the adult does not bill what the facts say. It shares nothing with the ledger; the amounts are those of flat and the
// staff price of the fixtures.
func (l *lunch) adultBalanced(person string, modes map[string]*mealsv1.MealBilling, story string) {
	l.t.Helper()
	today := l.today()
	years, holidays := collect[spanOf](l, `SELECT lower(period), upper(period) - 1 FROM academic_years`), collect[spanOf](l, `SELECT first_day, last_day FROM school_holidays`)
	subs := collect[struct {
		Weekdays int64
		spanOf
	}](l, `SELECT weekdays, first_day, coalesce(last_day, '2029-01-01') FROM staff_subscriptions WHERE user_id = $1::uuid`, person)
	type fact struct {
		Day          time.Time
		Weekly, Free bool
	}
	single := map[string]fact{}
	for _, f := range collect[fact](l, `SELECT meal_date, weekly, cancelled_at IS NOT NULL AND NOT cancelled_late FROM staff_meals WHERE user_id = $1::uuid AND kind = 'STAFF' ORDER BY meal_date, cancelled_at NULLS LAST`, person) {
		single[f.Day.Format(time.DateOnly)] = f
	}
	in := func(list []spanOf, d time.Time) bool {
		return slices.ContainsFunc(list, func(s spanOf) bool { return s.holds(d) })
	}
	eats := func(d time.Time) (weekdays int, ok bool) {
		weekday := (int(d.Weekday()) + 6) % 7
		if weekday > 4 || !in(years, d) || in(holidays, d) {
			return 0, false
		}
		for _, s := range subs {
			if s.holds(d) && s.Weekdays&(1<<weekday) != 0 {
				n := 0
				for b := range 5 {
					n += int(s.Weekdays >> b & 1)
				}
				return n, true
			}
		}
		return 0, false
	}
	got, kept := map[string]int64{}, map[string]bool{}
	for _, x := range collect[struct {
		Account string
		Amount  int64
		Kept    bool
	}](l, `SELECT account_key, amount_rappen, consumed_at IS NOT NULL FROM billable_lines WHERE debtor_user_id = $1::uuid`, person) {
		got[x.Account] += x.Amount
		kept[x.Account] = kept[x.Account] || x.Kept
	}
	want := map[string]int64{}
	for month := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC); month.Year() < 2028; month = month.AddDate(0, 1, 0) {
		end, how := month.AddDate(0, 1, -1), modes[month.Format("2006-01")]
		begun := slices.ContainsFunc(subs, func(s struct {
			Weekdays int64
			spanOf
		}) bool {
			return !month.After(s.To) && !end.Before(s.From) && (!month.After(today) || !month.After(s.From))
		})
		included := false
		for d := month; !d.After(end); d = d.AddDate(0, 0, 1) {
			n, ok := eats(d)
			switch {
			case ok && how == nil && !single[d.Format(time.DateOnly)].Free && (begun || kept["MONTH:"+month.Format("2006-01")]):
				want["MONTH:"+month.Format("2006-01")] += 475
			case ok && how != nil && !included:
				if included = true; begun && how.Mode != notHere {
					want["FLAT:"+month.Format("2006-01")] = how.Rates[n].StaffPriceRappen
				}
			}
		}
		for iso, f := range single {
			if d := f.Day; f.Weekly || f.Free || !strings.HasPrefix(iso, month.Format("2006-01")) {
				continue
			} else if _, weekly := eats(d); weekly || !in(years, d) || in(holidays, d) || included {
				continue
			}
			if how == nil {
				want["DAY:"+iso] = 475
			} else if how.Mode != notHere {
				want["DAY:"+iso] = how.Rates[0].StaffPriceRappen
			}
		}
	}
	for account := range got {
		if strings.HasPrefix(account, "FLAT:") && kept[account] && modes[account[5:]] != nil && modes[account[5:]].Mode != notHere {
			delete(want, account) // a month that has left stays as it is
			delete(got, account)
		}
	}
	for account, n := range want {
		if got[account] != n {
			l.t.Fatalf("on %s %s owes %d, billed %d after%s", today.Format(time.DateOnly), account, n, got[account], story)
		}
	}
	for account, n := range got {
		if n != want[account] {
			l.t.Fatalf("on %s %s bills %d, owed %d after%s", today.Format(time.DateOnly), account, n, want[account], story)
		}
	}
}

// Whatever happens to the lunch of an adult, in whatever order: every account bills what its days cost, and no month is billed before its turn.
func TestWeekly_anyOrderOfEvents(t *testing.T) {
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			l := newLunch(t)
			his, dice, story := l.user(lukas), rand.New(rand.NewPCG(seed, 23)), ""
			modes := map[string]*mealsv1.MealBilling{}
			in := func(to int) time.Time { return l.today().AddDate(0, 0, dice.IntN(to+1)) }
			save := func(ahead int, weekdays ...int32) error {
				d := in(ahead)
				return l.weekly(andrea, his, day(d.Year(), int(d.Month()), d.Day()), weekdays...)
			}
			week := func() (out []int32) {
				for d := range int32(5) {
					if dice.IntN(2) == 0 {
						out = append(out, d+1)
					}
				}
				return append(out, 5)[:max(1, len(out))]
			}
			events := []struct {
				name string
				do   func() error
			}{
				{"entered", func() error { return save(70, week()...) }},
				{"entered for soon", func() error { return save(10, week()...) }},
				{"ended or taken back", func() error { return save(40) }},
				{"a day without", func() error { d := in(20); return l.without(andrea, his, day(d.Year(), int(d.Month()), d.Day())) }},
				{"a day more", func() error { d := in(40); return l.eats(andrea, his, day(d.Year(), int(d.Month()), d.Day())) }},
				{"billed another way", func() error {
					n := l.today()
					from := time.Date(n.Year(), n.Month()+time.Month(1+dice.IntN(2)), 1, 0, 0, 0, 0, time.UTC)
					b := []*mealsv1.MealBilling{mode(perMeal), mode(notHere), flat(950), flat(0)}[dice.IntN(4)]
					// A change that is still to come is moved: it goes, whichever of the two days is the later one.
					if next := l.one(`SELECT coalesce(max(valid_from)::text, '') FROM meal_billing WHERE valid_from > $1`, n); next != "" {
						for m := time.Date(n.Year(), n.Month()+1, 1, 0, 0, 0, 0, time.UTC); m.Year() < 2029; m = m.AddDate(0, 1, 0) {
							modes[m.Format("2006-01")] = modes[n.Format("2006-01")]
						}
					}
					if err := l.bills(b, from.Year(), int(from.Month())); err != nil {
						return err
					}
					for m := from; m.Year() < 2029; m = m.AddDate(0, 1, 0) {
						if modes[m.Format("2006-01")] = b; b.Mode == perMeal {
							modes[m.Format("2006-01")] = nil
						}
					}
					return nil
				}},
				{"exported", func() error {
					if dice.IntN(3) > 0 {
						return status.Error(codes.NotFound, "not now")
					}
					return pgx.BeginFunc(context.Background(), l.pool, func(tx pgx.Tx) error {
						_, err := billing.Take(context.Background(), tx, l.clock.Now(), billing.Selection{Feature: "meals", Month: l.today()}, l.today())
						return err
					})
				}},
				{"days pass", func() error { l.clock.Advance(time.Duration(1+dice.IntN(9)) * 24 * time.Hour); return nil }},
			}
			for range 60 {
				if l.today().After(time.Date(2027, 5, 31, 0, 0, 0, 0, time.UTC)) {
					break
				}
				e := events[dice.IntN(len(events))]
				err := e.do()
				if code := status.Code(err); code == codes.Internal || code == codes.Unknown {
					t.Fatalf("%s: %v after%s", e.name, err, story)
				}
				if err != nil {
					continue
				}
				story += " " + e.name + ","
				if e.name == "days pass" || e.name == "billed another way" {
					l.settle()
				}
				l.adultBalanced(his, modes, story)
			}
		})
	}
}

// What the office changes on a single day of a colleague is told to her and stands in the audit trail; what she does herself is neither.
func TestStaffMeals_theOfficeTells(t *testing.T) {
	l := newLunch(t)
	his := l.user(lukas)
	l.must(l.weekly(lukas, "", day(2026, 11, 10), 2, 4))
	l.must(l.without(lukas, "", day(2026, 11, 10)))
	l.must(l.eats(lukas, "", day(2026, 11, 10)))
	told := func() string {
		return l.one(`SELECT coalesce(string_agg(n.kind || ' ' || u.first_name, ', ' ORDER BY n.notification_id), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind LIKE 'meals.own%'`)
	}
	trail := func() string {
		return l.one(`SELECT coalesce(string_agg(action || ' ' || subject_kind || ' ' || after_value, ', ' ORDER BY entry_id), '') FROM admin_audit_log WHERE action LIKE 'MEAL_DAY%'`)
	}
	if told() != "" || trail() != "" {
		t.Errorf("what he does himself: %s; %s", told(), trail())
	}
	l.must(l.without(andrea, his, day(2026, 11, 12)))
	l.must(l.without(andrea, his, day(2026, 11, 12)))
	l.must(l.eats(andrea, his, day(2026, 11, 13)))
	id := l.own(andrea, his).Meals[0].StaffMealId
	if _, err := l.staff().CancelStaffMeal(l.as(andrea), &mealsv1.CancelStaffMealRequest{IdempotencyKey: key(), PersonId: his, StaffMealId: id}); err != nil {
		t.Fatal(err)
	}
	if got := told(); got != "meals.own_cancelled Lukas, meals.own_added Lukas, meals.own_cancelled Lukas" {
		t.Errorf("told: %s", got)
	}
	if text := meals.Renderers()[meals.KindOwnAdded].Render(i18n.DeCH, notify.View{Kind: meals.KindOwnAdded, Params: notify.Params{After: "2026-11-13"}}); text.What != "Das Sekretariat hat dich für das Mittagessen am Fr 13.11.2026 angemeldet." || text.Link != "/meals/staff" {
		t.Errorf("the notice: %+v", text)
	}
	if got := trail(); got != "MEAL_DAY_CANCELLED STAFF 2026-11-12, MEAL_DAY_ADDED STAFF 2026-11-13, MEAL_DAY_CANCELLED STAFF 2026-11-13" {
		t.Errorf("the trail: %s", got)
	}
}

// The guest of a colleague that the office cancels is her guest, not her lunch, for her and in the audit trail.
func TestStaffMeals_theOfficeCancelsAGuest(t *testing.T) {
	l := newLunch(t)
	his := l.user(lukas)
	if _, err := l.staff().BookStaffMeals(l.as(lukas), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), Day: day(2026, 11, 17), GuestMenu: veg, Guest: "Frau Muster"}); err != nil {
		t.Fatal(err)
	}
	_, err := l.staff().BookStaffMeals(l.as(andrea), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), PersonId: his, Day: day(2026, 11, 18), GuestMenu: veg, Guest: "Gast"})
	want(t, "everybody brings her own guest", err, codes.InvalidArgument, "guest")
	if _, err := l.staff().CancelStaffMeal(l.as(andrea), &mealsv1.CancelStaffMealRequest{IdempotencyKey: key(), PersonId: his, StaffMealId: l.own(andrea, his).Meals[0].StaffMealId}); err != nil {
		t.Fatal(err)
	}
	if got := l.one(`SELECT string_agg(n.kind || ' ' || u.first_name, ', ') FROM notifications n JOIN users u USING (user_id) WHERE n.kind LIKE 'meals.own%'`); got != "meals.own_guest_cancelled Lukas" {
		t.Errorf("told: %s", got)
	}
	kind := "meals.own_guest_cancelled"
	if text := meals.Renderers()[kind].Render(i18n.DeCH, notify.View{Kind: kind, Params: notify.Params{After: "2026-11-17"}}); text.What != "Das Sekretariat hat das Essen deines Gastes am Di 17.11.2026 abgemeldet." || text.Link != "/meals/staff" {
		t.Errorf("the notice: %+v", text)
	}
	if got := l.one(`SELECT string_agg(action || ' ' || field || ' ' || after_value, ', ') FROM admin_audit_log WHERE action LIKE 'MEAL_%'`); got != "MEAL_GUEST_CANCELLED guest_meal 2026-11-17" {
		t.Errorf("the trail: %s", got)
	}
}

// A change in the middle of a month at the flat rate costs from the first month on whose first lunch day lies in it (REQ-CUST-OPS-004), and the form says so.
func TestFlatRate_theFormNamesTheMonth(t *testing.T) {
	l := newLunch(t)
	l.goTo(2027, 1, 12)
	l.must(l.bills(flat(950), 2027, 2))
	leo := l.leo
	quote := func(id string, weekdays []int32, y, m, d int) string {
		t.Helper()
		got, err := l.svc.QuoteMeals(l.as(andrea), &mealsv1.QuoteMealsRequest{StudentId: leo, SubscriptionId: id, Plan: &mealsv1.MealPlan{Weekdays: weekdays, Menu: veg, Period: perYear, FirstDay: day(y, m, d)}})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%d from %d-%02d", got.FlatRappen, got.FlatFrom.GetYear(), got.FlatFrom.GetMonth())
	}
	if got := quote("", []int32{2, 4}, 2027, 1, 14); got != "7500 from 2027-02" {
		t.Errorf("a new subscription: %s", got)
	}
	l.subscribe(l.as(andrea), leo, &mealsv1.MealPlan{Weekdays: []int32{2, 4}, Menu: veg, Period: perYear, FirstDay: day(2027, 1, 14)})
	id := l.get(andrea, leo).Subscriptions[0].SubscriptionId
	// What a single meal costs follows its month: per meal now, included from February on, and for a child without a subscription the single price.
	of := func(student string) (out string) {
		for _, m := range l.get(andrea, student).SingleMeals[:2] {
			out += fmt.Sprintf("%d %t %d; ", m.Month.Month, m.Included, m.PriceRappen)
		}
		return out
	}
	if got := of(leo) + of(l.student("Mael", "Wyss")); got != "1 false 950; 2 true 0; 1 false 950; 2 false 950; " {
		t.Errorf("a single meal: %s", got)
	}
	if got := l.own(lukas, "").SingleMeals[:2]; got[0].PriceRappen != 475 || got[1].PriceRappen != 950 {
		t.Errorf("a single meal of the staff: %v", got)
	}
	for first, want := range map[int]string{1: "10500 from 2027-02", 15: "10500 from 2027-03"} {
		if got := quote(id, []int32{1, 2, 4}, 2027, 2, first); got != want {
			t.Errorf("a change on 2027-02-%02d: %s, want %s", first, got, want)
		}
	}
}

// After the last day of a member of the staff nothing of her lunch goes on: her guest goes with the night, no guest and no weekdays begin after it.
func TestStaffMeals_guestsAndWeekdaysAfterTheLastDay(t *testing.T) {
	l := newLunch(t)
	guest := func(d int) error {
		_, err := l.staff().BookStaffMeals(l.as(lukas), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), Day: day(2026, 11, d), GuestMenu: veg, Guest: "Gast"})
		return err
	}
	l.must(guest(17))
	l.must(guest(24))
	l.exec(`INSERT INTO staff_exits (user_id, last_day, planned_at, row_version) VALUES ($1::uuid, '2026-11-20', '2026-11-02', 1)`, l.user(lukas))
	want(t, "a guest after the last day", guest(26), codes.FailedPrecondition, "no_lunch_day")
	want(t, "weekdays after the last day", l.weekly(andrea, l.user(lukas), day(2026, 11, 23), 2), codes.FailedPrecondition, "no_lunch_day")
	l.must(l.weekly(andrea, l.user(lukas), day(2026, 11, 10), 4))
	l.settle()
	if got := l.guests(); strings.Contains(got, "2026-11-24") || l.one(`SELECT count(*)::text FROM staff_meals WHERE kind = 'GUEST'`) != "1" {
		t.Errorf("the guests: %s", got)
	}
}

// The page names what a guest meal costs in all: a line that was exported and taken back again costs nothing.
func TestStaffMeals_theAmountOfAGuestIsTheSum(t *testing.T) {
	l := newLunch(t)
	if _, err := l.staff().BookStaffMeals(l.as(lukas), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), Day: day(2026, 12, 10), GuestMenu: veg, Guest: "Gast"}); err != nil {
		t.Fatal(err)
	}
	costs := func() int64 {
		t.Helper()
		out, err := l.staff().GetStaffMealOverview(l.as(thomas), &mealsv1.GetStaffMealOverviewRequest{Month: day(2026, 12, 1)})
		if err != nil || len(out.Meals) != 1 {
			t.Fatalf("%v, %v", out, err)
		}
		return out.Meals[0].AmountRappen
	}
	if got := costs(); got != 950 {
		t.Errorf("a guest costs %d", got)
	}
	l.exec(`UPDATE billable_lines SET consumed_at = '2026-11-02T09:00:00Z' WHERE kind = 'meals.guest'`)
	l.must(l.bills(flat(1200), 2026, 12))
	l.settle()
	if got := costs(); got != 1200 {
		t.Errorf("after another price %d, lines %s", got, l.guests())
	}
}
