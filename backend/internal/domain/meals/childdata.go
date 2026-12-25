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
			list := st.coming(st.today)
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

// takeLunch changes, begins or ends the lunch from a day on, as the office does it on the page of the child.
func (s *Service) takeLunch(ctx context.Context, tx pgx.Tx, t childdata.Taking) error {
	on := &Service{commands: tx, clock: s.clock, log: s.log, absences: s.absences}
	r, err := readRules(ctx, tx, true)
	if err != nil {
		return err
	}
	st, err := readState(ctx, tx, t.Student, r, dayOf(t.Now))
	if err != nil {
		return err
	}
	// The subscription that holds on the day, else the first one that is planned after it.
	i := slices.IndexFunc(st.subscriptions, func(x subscription) bool { return x.Last == nil || !x.Last.Before(t.From) })
	key := uuid.New().String()
	if childdata.Empty(t.After) {
		if i < 0 {
			return nil // it ends by itself before
		}
		req := &mealsv1.EndMealsRequest{IdempotencyKey: key, StudentId: t.Student, LastDay: command.WireDay(t.From.AddDate(0, 0, -1))}
		if !st.subscriptions[i].First.Before(t.From) {
			req.LastDay, req.WithdrawSubscriptionId = nil, st.subscriptions[i].ID
		}
		_, err = on.EndMeals(ctx, req)
		return err
	}
	menu := mealsv1.MealMenu(index(menuNames, t.After.GetLunch().GetMenu()))
	plan := &mealsv1.MealPlan{Weekdays: t.After.GetLunch().GetWeekdays(), Menu: menu, FirstDay: command.WireDay(t.From)}
	if i >= 0 {
		old := st.subscriptions[i]
		if old.First.After(t.From) {
			plan.FirstDay = command.WireDay(old.First)
		}
		plan.Period = mealsv1.MealPeriod(index(periodNames, old.Kind))
		plan.DiscountHundredths, plan.DiscountReason = int32(old.Discount), old.Reason
		if !authz.Allow(subject(t.Actor), authz.ActionMealsWaive) {
			plan.DiscountHundredths = 0 // a secretary changes nothing about it, and it stays
		}
		_, err = on.ChangeMeals(ctx, &mealsv1.ChangeMealsRequest{IdempotencyKey: key, StudentId: t.Student, SubscriptionId: old.ID, Plan: plan})
		return err
	}
	// As the last one was billed, else the first way the school offers.
	kind := ""
	if n := len(st.subscriptions); n > 0 && slices.Contains(r.Periods, st.subscriptions[n-1].Kind) {
		kind = st.subscriptions[n-1].Kind
	} else if len(r.Periods) > 0 {
		kind = r.Periods[0]
	}
	plan.Period = mealsv1.MealPeriod(index(periodNames, kind))
	_, err = on.SubscribeMeals(ctx, &mealsv1.SubscribeMealsRequest{IdempotencyKey: key, StudentId: t.Student, Plan: plan})
	return err
}
