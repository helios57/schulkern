package meals_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// REQ-CUST-GOV-074: the lunch in the directory. The office takes over what the family wants from a day on: it begins, changes and ends the subscription as on
// the page of the child, and a reduction stays.
func TestChildData(t *testing.T) {
	l := newLunch(t)
	f := l.svc.ChildData()
	in := func(do func(tx pgx.Tx) error) error { return pgx.BeginFunc(context.Background(), l.pool, do) }
	lunch := func(menu string, days ...int32) *corev1.ChildValue {
		return &corev1.ChildValue{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Weekdays: days, Menu: menu}}}
	}
	read := func() string {
		t.Helper()
		var v *corev1.ChildValue
		if err := in(func(tx pgx.Tx) (err error) {
			v, err = f.Read(context.Background(), tx, l.clock.Now(), "", l.leo)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(v.GetLunch().GetWeekdays(), v.GetLunch().GetMenu())
	}
	take := func(who string, v *corev1.ChildValue, y, m, d int) error {
		ctx := l.as(who)
		p, _ := session.PrincipalFrom(ctx)
		return in(func(tx pgx.Tx) error {
			v, err := f.Clean(ctx, tx, l.clock.Now(), l.leo, v)
			if err != nil {
				return err
			}
			return f.Take(ctx, tx, childdata.Taking{Now: l.clock.Now(), Actor: p, Asker: p.UserID, Student: l.leo, After: v, From: time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)})
		})
	}
	must := func(what string, err error, want string) {
		t.Helper()
		if got := read(); err != nil || got != want {
			t.Fatalf("%s: %v, %s, want %s", what, err, got, want)
		}
	}
	must("none yet", nil, "[]")
	want(t, "a Saturday", take(andrea, lunch("VEGAN", 6), 2026, 11, 2), codes.InvalidArgument, "weekdays")
	want(t, "no menu", take(andrea, lunch("", 1), 2026, 11, 2), codes.InvalidArgument, "menu")
	must("nothing to end", take(andrea, nil, 2026, 11, 2), "[]")
	must("it begins", take(andrea, lunch("VEGETARIAN", 2, 4), 2026, 11, 2), "[2 4]VEGETARIAN")
	sub := abo(l.get(andrea, l.leo), 0)
	reduced := tueThu(sub.Period, day(2026, 11, 9))
	reduced.DiscountHundredths, reduced.DiscountReason = 5000, "Kulanz"
	if _, err := l.svc.ChangeMeals(l.as(karin), &mealsv1.ChangeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, SubscriptionId: sub.SubscriptionId, Plan: reduced}); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{andrea, karin} {
		v := map[string]*corev1.ChildValue{andrea: lunch("STANDARD", 1, 2), karin: lunch("STANDARD", 1)}[who]
		must("it changes", take(who, v, 2026, 11, 16), fmt.Sprint(v.GetLunch().Weekdays, "STANDARD"))
		if got := l.one(`SELECT discount_percent::int::text FROM meal_subscriptions WHERE first_day = '2026-11-16'`); got != "50" {
			t.Errorf("the reduction after %s: %s", who, got)
		}
	}
	must("before a planned one", take(andrea, lunch("VEGAN", 1), 2026, 11, 16), "[1]VEGAN")
	must("it ends", take(andrea, nil, 2026, 12, 1), "[]")
	// Two are planned behind each other: the new days hold for both, and the end for both.
	must("one", take(andrea, lunch("VEGAN", 1), 2027, 1, 11), "[1]VEGAN")
	must("a later one", take(karin, lunch("VEGAN", 5), 2027, 2, 1), "[5]VEGAN")
	must("from before both", take(andrea, lunch("STANDARD", 2, 3), 2027, 1, 18), "[2 3]STANDARD")
	if got := l.one(`SELECT string_agg(first_day::text || ' ' || menu, ',' ORDER BY first_day) FROM meal_subscriptions WHERE first_day >= '2027-01-01'`); got != "2027-01-11 VEGAN,2027-01-18 STANDARD,2027-02-01 STANDARD" {
		t.Errorf("the subscriptions: %s", got)
	}
	must("both end", take(andrea, nil, 2027, 1, 4), "[]")
	must("a planned one goes", take(andrea, lunch("VEGAN", 5), 2027, 1, 11), "[5]VEGAN")
	if err := take(andrea, nil, 2027, 1, 4); err != nil || l.one(`SELECT count(*)::text FROM meal_subscriptions WHERE first_day = '2027-01-11'`) != "0" {
		t.Errorf("the planned one: %v", err)
	}
	// In the summer she keeps the lunch of the year that ended, until she is enrolled for a later one; one that begins in a year in preparation is refused.
	must("for the whole year", take(andrea, lunch("VEGAN", 5), 2027, 1, 11), "[5]VEGAN")
	l.exec(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)')`)
	l.clock.Set(time.Date(2027, 7, 20, 8, 0, 0, 0, clock.Zurich))
	want(t, "with the year in preparation", take(andrea, lunch("VEGAN", 4), 2027, 8, 16), codes.FailedPrecondition, "outside_year")
	must("the summer", nil, "[5]VEGAN")
	l.exec(`UPDATE academic_years SET released_at = '2027-07-01' WHERE name = '2027/28'`)
	l.exec(`WITH c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28' RETURNING class_id)
		INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT $1::uuid, class_id, 5, '[2027-08-16,2028-07-08)' FROM c`, l.leo)
	must("enrolled for the next year", nil, "[]")
	for who, may := range map[string]bool{andrea: true, thomas: true, elena: false} {
		p, _ := session.PrincipalFrom(l.as(who))
		if got, err := f.ReadBy(context.Background(), nil, l.clock.Now(), p, l.leo); err != nil || got != may {
			t.Errorf("%s reads it: %t, %v", who, got, err)
		}
	}
}

// Where the office alone enters the weekdays and a month costs a flat rate, a lunch from the form is entered and billed like any other of the office, and the
// guardians read it.
func TestChildData_officeAndFlatRate(t *testing.T) {
	l := newLunch(t)
	l.goTo(2027, 1, 12)
	l.save(func(s *mealsv1.MealSettings) { s.WeekdaysBy = office })
	l.must(l.bills(flat(950), 2027, 2))
	f, ctx := l.svc.ChildData(), l.as(andrea)
	p, _ := session.PrincipalFrom(ctx)
	take := func(from time.Time, days ...int32) {
		t.Helper()
		l.must(pgx.BeginFunc(context.Background(), l.pool, func(tx pgx.Tx) error {
			return f.Take(ctx, tx, childdata.Taking{Now: l.clock.Now(), Actor: p, Asker: l.user(mirjam), Student: l.leo, From: from,
				After: &corev1.ChildValue{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Weekdays: days, Menu: "VEGETARIAN"}}}})
		}))
	}
	take(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), 2, 4)
	if got := l.told(meals.KindSubscribed); got == "" {
		t.Error("the guardians hear nothing")
	}
	l.goTo(2027, 2, 3)
	take(time.Date(2027, 2, 9, 0, 0, 0, 0, time.UTC), 1, 2, 4)
	if got := l.told(meals.KindChanged); got == "" {
		t.Error("the guardians hear nothing of the change")
	}
	if l.goTo(2027, 3, 1); l.billed(l.leo) != "FLAT:2027-02 7500, FLAT:2027-03 10500" {
		t.Errorf("billed %s", l.billed(l.leo))
	}
}

// What the family saw on the form and wants instead (REQ-CUST-GOV-076): an end that somebody had set does not swallow it, a lunch that is only planned begins on
// the chosen day, and one of a later school year keeps its place behind it.
func TestChildData_theWishHolds(t *testing.T) {
	setup := func(t *testing.T) (*lunch, func(d time.Time, days ...int32), func() string) {
		l := newLunch(t)
		l.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'MONTH']`)
		f, ctx := l.svc.ChildData(), l.as(andrea)
		p, _ := session.PrincipalFrom(ctx)
		take := func(from time.Time, days ...int32) {
			t.Helper()
			// No days: no lunch, as an empty answer is stored.
			var wish *corev1.ChildValue
			if len(days) > 0 {
				wish = &corev1.ChildValue{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Weekdays: days, Menu: "VEGETARIAN"}}}
			}
			l.must(pgx.BeginFunc(context.Background(), l.pool, func(tx pgx.Tx) error {
				return f.Take(ctx, tx, childdata.Taking{Now: l.clock.Now(), Actor: p, Asker: l.user(mirjam), Student: l.leo, From: from, After: wish})
			}))
		}
		list := func() string {
			return l.one(`SELECT string_agg(concat_ws(' ', first_day, coalesce(last_day::text, 'open'), weekdays, ended_on), ', ' ORDER BY first_day) FROM meal_subscriptions`)
		}
		return l, take, list
	}
	on := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		name string
		days []int32
		want string
	}{
		{"the same days go on", []int32{2, 4}, "2026-11-10 open 10"},
		{"other days follow", []int32{1}, "2026-11-10 2026-11-29 10, 2026-11-30 open 1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			l, take, list := setup(t)
			l.subscribe(l.as(andrea), l.leo, tueThu(month, day(2026, 11, 10)))
			if _, err := l.end(andrea, l.leo, 2026, 12, 18); err != nil {
				t.Fatal(err)
			}
			if take(on(2026, 11, 30), c.days...); list() != c.want {
				t.Errorf("%s, want %s", list(), c.want)
			}
		})
	}
	t.Run("a planned one begins earlier", func(t *testing.T) {
		l, take, list := setup(t)
		l.subscribe(l.as(andrea), l.leo, tueThu(month, day(2027, 2, 1)))
		if take(on(2026, 12, 1), 2, 4); list() != "2026-12-01 open 10" {
			t.Errorf("the same days: %s", list())
		}
		if take(on(2026, 11, 16), 1); list() != "2026-11-16 open 1" {
			t.Errorf("other days: %s", list())
		}
	})
	t.Run("no lunch from the first day of a planned one", func(t *testing.T) {
		l, take, list := setup(t)
		l.subscribe(l.as(andrea), l.leo, tueThu(month, day(2026, 11, 10)))
		take(on(2027, 2, 1), 1)
		if got := list(); got != "2026-11-10 2027-01-31 10, 2027-02-01 open 1" {
			t.Fatalf("before: %s", got)
		}
		if take(on(2027, 2, 1)); list() != "2026-11-10 2027-01-31 10 2027-01-31" {
			t.Errorf("the first one ends the day before, and nothing else is there: %s", list())
		}
	})
	t.Run("a new one after Christmas", func(t *testing.T) {
		l, take, list := setup(t)
		l.exec(`UPDATE meal_settings SET periods = ARRAY['UNTIL_CHRISTMAS', 'UNTIL_EASTER', 'YEAR']`)
		l.subscribe(l.as(andrea), l.leo, tueThu(christmas, day(2026, 11, 10)))
		if take(on(2027, 1, 11), 1); l.one(`SELECT string_agg(period_kind || ' ' || first_day, ', ' ORDER BY first_day) FROM meal_subscriptions`) != "UNTIL_CHRISTMAS 2026-11-10, UNTIL_EASTER 2027-01-11" {
			t.Errorf("%s", list())
		}
	})
	t.Run("one of the next year stays behind it", func(t *testing.T) {
		l, take, list := setup(t)
		l.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-10-01')`)
		l.exec(`WITH c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28' RETURNING class_id)
			INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT $1::uuid, class_id, 5, '[2027-08-16,2028-07-08)' FROM c`, l.leo)
		l.subscribe(l.as(andrea), l.leo, tueThu(perYear, day(2027, 8, 16)))
		if take(on(2027, 5, 3), 1); list() != "2027-05-03 2027-07-02 1, 2027-08-16 2028-07-07 1" {
			t.Errorf("%s", list())
		}
	})
}
