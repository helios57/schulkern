package meals_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/session"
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
	for who, may := range map[string]bool{andrea: true, thomas: true, elena: false} {
		p, _ := session.PrincipalFrom(l.as(who))
		if got, err := f.ReadBy(context.Background(), nil, l.clock.Now(), p, l.leo); err != nil || got != may {
			t.Errorf("%s reads it: %t, %v", who, got, err)
		}
	}
}
