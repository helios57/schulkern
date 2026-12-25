package meals

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// ChildData is the lunch of a child in the directory of core (REQ-CUST-GOV-074): the weekdays and the menu of the subscription that was made last. A change is
// one of the commands that the office uses itself, so it is billed, told and kept in the trail like any other.
func (s *Service) ChildData() childdata.Field {
	return childdata.Field{Key: "meals.lunch", Block: "LUNCH", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN, Dated: true,
		ReadBy: func(_ context.Context, _ pgx.Tx, _ time.Time, p session.Principal, _ string) (bool, error) {
			return authz.Allow(subject(p), authz.ActionMealsOverview), nil
		},
		Read: func(ctx context.Context, tx pgx.Tx, now time.Time, _, student string) (*corev1.ChildValue, error) {
			r, err := readRules(ctx, tx, false)
			if err != nil {
				return nil, err
			}
			st, err := readState(ctx, tx, student, r, dayOf(now))
			if err != nil {
				return nil, err
			}
			day, err := childdata.AsOf(ctx, tx, st.today, student)
			if err != nil {
				return nil, err
			}
			list := st.coming(day)
			// One that somebody has ended is no lunch any more.
			if n := len(list); n > 0 && list[n-1].End == nil {
				return lunchValue(list[n-1].Weekdays.List(), list[n-1].Menu), nil
			}
			return nil, nil
		},
		Check: func(_ context.Context, _ pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
			days, ok := ParseWeekdays(v.GetLunch().GetWeekdays())
			if !ok {
				return nil, invalid("weekdays")
			}
			if index(menuNames, v.GetLunch().GetMenu()) < 1 {
				return nil, invalid("menu")
			}
			return lunchValue(days.List(), v.GetLunch().GetMenu()), nil
		},
		Take: s.takeLunch}
}

func lunchValue(days []int32, menu string) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Weekdays: days, Menu: menu}}}
}

// takeLunch changes, begins or ends the lunch from a day on, as the office does it on the page of the child. What is planned for later follows: the family sees
// one lunch, and it wants this one from then on.
func (s *Service) takeLunch(ctx context.Context, tx pgx.Tx, t childdata.Taking) error {
	on := &Service{commands: tx, clock: s.clock, log: s.log, absences: s.absences}
	r, err := readRules(ctx, tx, true)
	if err != nil {
		return err
	}
	var st *state
	// coming reads the subscription that holds on the day, and those that are planned after it.
	coming := func() ([]subscription, error) {
		if st, err = readState(ctx, tx, t.Student, r, dayOf(t.Now)); err != nil {
			return nil, err
		}
		return slices.DeleteFunc(slices.Clone(st.subscriptions), func(x subscription) bool { return x.Last != nil && x.Last.Before(t.From) }), nil
	}
	list, err := coming()
	if err != nil {
		return err
	}
	key := func() string { return uuid.New().String() }
	if childdata.Empty(t.After) {
		// A lunch that holds until the day before only because the next one follows would go on without it: it ends there, and the planned ones go.
		before := t.From.AddDate(0, 0, -1)
		if slices.ContainsFunc(st.subscriptions, func(x subscription) bool { return x.Last != nil && x.Last.Equal(before) && st.followed(x) }) {
			_, err := on.EndMeals(ctx, &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: t.Student, LastDay: command.WireDay(before)})
			return err
		}
		for _, x := range list {
			if x.First.Before(t.From) {
				// The planned ones behind it go with its end.
				_, err := on.EndMeals(ctx, &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: t.Student, LastDay: command.WireDay(before)})
				return err
			}
			if _, err := on.EndMeals(ctx, &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: t.Student, WithdrawSubscriptionId: x.ID}); err != nil {
				return err
			}
		}
		return nil
	}
	// The family saw no lunch where somebody had set an end, and wants one from the day on: the end holds no more. A subscription that ends by itself still does.
	for {
		i := slices.IndexFunc(list, func(x subscription) bool { return x.End != nil })
		if i < 0 {
			break
		}
		if _, err := on.EndMeals(ctx, &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: t.Student, ResumeSubscriptionId: list[i].ID}); err != nil {
			return err
		}
		if list, err = coming(); err != nil {
			return err
		}
	}
	menu := mealsv1.MealMenu(index(menuNames, t.After.GetLunch().GetMenu()))
	plan := func(first time.Time) *mealsv1.MealPlan {
		return &mealsv1.MealPlan{Weekdays: t.After.GetLunch().GetWeekdays(), Menu: menu, FirstDay: command.WireDay(first)}
	}
	// subscribe begins one on the day, billed like the kind given when the school offers it and its period holds then, else the first way that does.
	subscribe := func(kind string) error {
		for _, k := range slices.Concat([]string{kind}, r.Periods) {
			if _, ok := st.calendar.Period(k, t.From); ok && slices.Contains(r.Periods, k) {
				kind = k
				break
			}
		}
		p := plan(t.From)
		p.Period = mealsv1.MealPeriod(index(periodNames, kind))
		_, err := on.SubscribeMeals(ctx, &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: t.Student, Plan: p})
		return err
	}
	for i, old := range list {
		early := i == 0 && old.First.After(t.From) // nothing holds on the day yet: the first planned one begins with it
		if early {
			if p, ok := st.calendar.Period(old.Kind, t.From); !ok || !Rolling(old.Kind) && !p.Holds(old.First) {
				// It belongs to another school year: she gets one of this year in front of it.
				if err := subscribe(old.Kind); err != nil {
					return err
				}
				early = false
			}
		}
		if !early && slices.Equal(old.Weekdays.List(), t.After.GetLunch().GetWeekdays()) && old.Menu == t.After.GetLunch().GetMenu() {
			continue
		}
		p := plan(t.From)
		if !early && old.First.After(t.From) {
			p.FirstDay = command.WireDay(old.First)
		}
		p.Period = mealsv1.MealPeriod(index(periodNames, old.Kind))
		p.DiscountHundredths, p.DiscountReason = int32(old.Discount), old.Reason
		if !authz.Allow(subject(t.Actor), authz.ActionMealsWaive) {
			p.DiscountHundredths = 0 // a secretary changes nothing about it, and it stays
		}
		if _, err := on.ChangeMeals(ctx, &mealsv1.ChangeMealsRequest{IdempotencyKey: key(), StudentId: t.Student, SubscriptionId: old.ID, Plan: p}); err != nil {
			return err
		}
	}
	if len(list) > 0 {
		return nil
	}
	// As the last one was billed.
	kind := ""
	if n := len(st.subscriptions); n > 0 {
		kind = st.subscriptions[n-1].Kind
	}
	return subscribe(kind)
}
