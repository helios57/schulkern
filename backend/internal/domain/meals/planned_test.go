package meals_test

import (
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// A waiver of an absence that was withdrawn stands: the meal is credited, so no guardian signs the child in and believes that she eats. The office
// takes the credit back with the sign-in: she eats, and the meal is billed again (ADR-23).
func TestAbsence_waivedThenWithdrawn(t *testing.T) {
	s := newSchool(t)
	s.subscribe(s.as(mirjam), s.leo, tueThu(christmas, day(2026, 11, 3)))
	s.clock.Set(at(2026, 11, 9, 7, 0))
	thu := day(2026, 11, 12)
	s.report(s.leo, wholeDay, thu)
	if err := s.waive(s.as(thomas), thu, "x"); err != nil {
		t.Fatal(err)
	}
	s.report(s.leo, nothing, thu)
	if m := s.meal(mirjam, thu); m.State != off || !m.Waived || m.CanSignIn {
		t.Errorf("the family reads %v", m)
	}
	_, err := s.svc.AddMeal(s.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: thu, Menu: veg})
	if err == nil || !strings.Contains(err.Error(), "already_waived") || s.count(thu) != 0 {
		t.Errorf("signed in: %v, %d eat", err, s.count(thu))
	}
	// Absent again: the way back is the absence.
	bill := s.get(thomas, s.leo).TotalRappen
	office := func() error {
		_, err := s.svc.AddMeal(s.as(karin), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: thu, Menu: veg})
		return err
	}
	s.report(s.leo, wholeDay, thu)
	if err := office(); err == nil || !strings.Contains(err.Error(), "already_waived") || s.meal(karin, thu).CanSignIn {
		t.Errorf("signed in while she is absent: %v", err)
	}
	s.report(s.leo, nothing, thu)
	s.quiet()
	if m := s.meal(karin, thu); !m.CanSignIn {
		t.Errorf("the office reads %v", m)
	}
	if err := office(); err != nil {
		t.Fatal(err)
	}
	after := s.get(thomas, s.leo).TotalRappen
	if m := s.meal(mirjam, thu); m.State != mealsv1.MealDayState_MEAL_DAY_STATE_ON || m.Waived || s.count(thu) != 1 || after <= bill || s.told(meals.KindAdded) == "" {
		t.Errorf("signed in by the office: %v, %d eat, billed %d and then %d, told %q", m, s.count(thu), bill, after, s.told(meals.KindAdded))
	}
	// And once more: a second waiver credits the same meal again.
	s.report(s.leo, wholeDay, thu)
	if err := s.waive(s.as(thomas), thu, "x"); err != nil || s.get(thomas, s.leo).TotalRappen != bill {
		t.Errorf("waived again: %v, billed %d, want %d", err, s.get(thomas, s.leo).TotalRappen, bill)
	}
}
