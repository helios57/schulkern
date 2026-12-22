package meals_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// What processed_commands keeps of an answer names nobody and nothing: no name, reason, dish or amount. A repeated request changes nothing and
// reads the same answer again.
func TestCommand_storesNothingOfAPerson(t *testing.T) {
	l := newLunch(t)
	const reason, guest, dish = "Vereinbarung mit der Familie", "Frau Gast", "Linsencurry"
	plan := tueThu(christmas, day(2026, 11, 3))
	plan.DiscountHundredths, plan.DiscountReason = 1200, reason
	settings := l.settings()
	settings.CostCentre = "Kostenstelle Test"
	keys := map[string]string{}
	twice := func(what string, call func(key string) (proto.Message, error)) proto.Message {
		t.Helper()
		k := key()
		first, err := call(k)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		second, err := call(k)
		if err != nil || !proto.Equal(first, second) {
			t.Errorf("%s again: %v, %v\nfirst %v", what, second, err, first)
		}
		keys[k] = what
		return first
	}
	st := twice("subscribe", func(k string) (proto.Message, error) {
		return l.svc.SubscribeMeals(l.as(thomas), &mealsv1.SubscribeMealsRequest{IdempotencyKey: k, StudentId: l.leo, Plan: plan})
	}).(*mealsv1.SubscribeMealsResponse).Student
	if st.TotalRappen == 0 || abo(st, 0).DiscountReason != reason {
		t.Fatalf("the answer shows nothing to hide: %v", st)
	}
	twice("change", func(k string) (proto.Message, error) {
		p := proto.Clone(plan).(*mealsv1.MealPlan)
		p.FirstDay, p.Menu = day(2026, 11, 17), mealsv1.MealMenu_MEAL_MENU_VEGAN
		return l.svc.ChangeMeals(l.as(thomas), &mealsv1.ChangeMealsRequest{IdempotencyKey: k, StudentId: l.leo, SubscriptionId: abo(st, 0).SubscriptionId, Plan: p})
	})
	twice("cancel", func(k string) (proto.Message, error) {
		return l.svc.CancelMeal(l.as(mirjam), &mealsv1.CancelMealRequest{IdempotencyKey: k, StudentId: l.leo, Day: day(2026, 11, 5)})
	})
	twice("waive", func(k string) (proto.Message, error) {
		return l.svc.WaiveMeal(l.as(thomas), &mealsv1.WaiveMealRequest{IdempotencyKey: k, StudentId: l.leo, Day: day(2026, 11, 5), Reason: reason})
	})
	twice("add", func(k string) (proto.Message, error) {
		return l.svc.AddMeal(l.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: k, StudentId: l.leo, Day: day(2026, 11, 9), Menu: veg})
	})
	twice("confirm", func(k string) (proto.Message, error) {
		return l.importer().ConfirmWeekdays(l.as(mirjam), &mealsv1.ConfirmWeekdaysRequest{IdempotencyKey: k, StudentId: l.leo, SubscriptionId: abo(st, 0).SubscriptionId})
	})
	twice("end", func(k string) (proto.Message, error) {
		return l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: k, StudentId: l.leo, LastDay: day(2026, 12, 4)})
	})
	booked := twice("book", func(k string) (proto.Message, error) {
		return l.staff().BookStaffMeals(l.as(thomas), &mealsv1.BookStaffMealsRequest{IdempotencyKey: k, Day: day(2026, 11, 3), OwnMenu: veg, GuestMenu: veg, Guest: guest})
	}).(*mealsv1.BookStaffMealsResponse)
	twice("cancel a booking", func(k string) (proto.Message, error) {
		return l.staff().CancelStaffMeal(l.as(thomas), &mealsv1.CancelStaffMealRequest{IdempotencyKey: k, StaffMealId: booked.Meals[0].StaffMealId})
	})
	twice("menu", func(k string) (proto.Message, error) {
		return l.menus().SaveMenuWeek(l.as(elena), &mealsv1.SaveMenuWeekRequest{IdempotencyKey: k, Monday: day(2026, 11, 16), Dishes: []*mealsv1.MenuDish{{Day: day(2026, 11, 17), Menu: veg, Dish: dish}}})
	})
	twice("settings", func(k string) (proto.Message, error) {
		return l.svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: k, Settings: settings})
	})
	for k, what := range keys {
		var stored []byte
		if err := l.pool.QueryRow(context.Background(), `SELECT response FROM processed_commands WHERE idempotency_key = $1::uuid`, k).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"Leo", "Keller", "Mirjam", "Thomas", reason, guest, dish, "Kostenstelle"} {
			if strings.Contains(string(stored), text) {
				t.Errorf("%s stores %q", what, text)
			}
		}
		// Every answer about a student is one field with her.
		var kept mealsv1.SubscribeMealsResponse
		if what == "subscribe" || what == "change" || what == "end" {
			if err := proto.Unmarshal(stored, &kept); err != nil || kept.Student.GetTotalRappen() != 0 || kept.Student.GetStudentId() != l.leo {
				t.Errorf("%s stores %v, %v", what, &kept, err)
			}
		}
	}
}
