//go:build e2e

package server

import (
	"testing"
	"uuid"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

const staffMealService = "/schulkern.meals.v1.StaffMealService/"

// UJ-03.E40 (slice 3A.4, REQ-CUST-OPS-014): a guardian signs up for no staff meal, and a teacher does not cancel the meal of the kitchen.
//
// @UJ-03.E40
func TestStaffMeals_onlyTheOwn(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, "meals")
	h.setClock(zurich(2026, 11, 13, 10))
	mirjam, lukas, elena := h.rpcAs(seed.Mirjam), h.rpcAs(seed.Lukas), h.rpcAs(seed.Elena)
	thursday := &commonv1.LocalDate{Year: 2026, Month: 11, Day: 19}
	book := func() *mealsv1.BookStaffMealsRequest {
		return &mealsv1.BookStaffMealsRequest{IdempotencyKey: uuid.New().String(), Day: thursday, OwnMenu: mealsv1.MealMenu_MEAL_MENU_STANDARD}
	}
	var booked mealsv1.BookStaffMealsResponse
	unary(t, elena, staffMealService+"BookStaffMeals", book(), &booked)
	if len(booked.Meals) != 1 {
		t.Fatalf("Elena's own meal: %v", booked.Meals)
	}
	state := func() string {
		return h.text(`SELECT (SELECT count(*) FROM staff_meals WHERE cancelled_at IS NULL) || ' meals, ' || (SELECT count(*) FROM billable_lines) || ' lines, ' ||
			(SELECT count(*) FROM admin_audit_log) || ' entries'`)
	}
	before := state()

	if code, _ := mirjam.Unary(staffMealService+"BookStaffMeals", book(), &mealsv1.BookStaffMealsResponse{}); code != codePermissionDenied {
		t.Errorf("a guardian signs up: code %d", code)
	}
	cancel := &mealsv1.CancelStaffMealRequest{IdempotencyKey: uuid.New().String(), StaffMealId: booked.Meals[0].StaffMealId}
	if code, _ := lukas.Unary(staffMealService+"CancelStaffMeal", cancel, &mealsv1.CancelStaffMealResponse{}); code != codePermissionDenied {
		t.Errorf("a teacher cancels Elena's meal: code %d", code)
	}
	if after := state(); after != before {
		t.Errorf("after the refusals %s, before %s", after, before)
	}
}
