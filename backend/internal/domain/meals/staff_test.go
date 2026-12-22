package meals_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The staff and guest meals (slice 3A.4; UJ-03.S9, E17).

const lukas = "lukas.meier@example.ch"

func (l *lunch) staff() meals.StaffMealService { return meals.StaffMealService{Service: l.svc} }

func (l *lunch) book(address string, d int, site string, own, guest mealsv1.MealMenu) ([]*mealsv1.StaffMeal, error) {
	req := &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), Day: day(2026, 11, d), SiteId: site, OwnMenu: own, GuestMenu: guest}
	if guest != 0 {
		req.Guest = "Gast von Lukas Meier"
	}
	out, err := l.staff().BookStaffMeals(l.as(address), req)
	return out.GetMeals(), err
}

func TestStaffMeals_bookedBilledAndCancelled(t *testing.T) {
	l := newLunch(t)
	spielhausen, lernwil := l.sites()
	list, err := l.book(lukas, 17, lernwil, veg, veg)
	if err != nil || len(list) != 2 || list[0].Guest || list[0].AmountRappen != 475 || !list[1].Guest || list[1].AmountRappen != 950 || list[1].CostCentre != "Verpflegung" {
		t.Fatalf("booked: %v, %v", list, err)
	}
	if got := l.one(`SELECT string_agg(kind || ' ' || (debtor_user_id IS NOT NULL) || ' ' || coalesce(cost_centre, '-') || ' ' || amount_rappen, ' / ' ORDER BY kind) FROM billable_lines`); got !=
		"meals.guest false Verpflegung 950 / meals.staff true - 475" {
		t.Errorf("the lines: %s", got)
	}
	kitchen, err := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 11, 17), SiteId: lernwil})
	if err != nil || len(kitchen.Guests) != 2 || kitchen.Guests[0].Name != "Lukas Meier" || kitchen.Guests[0].Kind != mealsv1.KitchenGuestKind_KITCHEN_GUEST_KIND_STAFF ||
		kitchen.Guests[1].Name != "Gast von Lukas Meier" || kitchen.Guests[1].Kind != mealsv1.KitchenGuestKind_KITCHEN_GUEST_KIND_GUEST {
		t.Errorf("the kitchen: %v, %v", kitchen, err)
	}
	overview := func(site string) *mealsv1.GetStaffMealOverviewResponse {
		t.Helper()
		out, err := l.staff().GetStaffMealOverview(l.as(thomas), &mealsv1.GetStaffMealOverviewRequest{SiteId: site})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if all := overview(""); len(all.Meals) != 2 || all.Meals[0].Payer != "Lukas Meier" || all.Meals[1].Payer != "" || len(all.Months) != 1 || len(all.Sites) != 2 {
		t.Errorf("the overview: %v", all)
	}
	if len(overview(lernwil).Meals) != 2 || len(overview(spielhausen).Meals) != 0 {
		t.Error("the overview does not follow the site")
	}

	// His own the day before: no line is left. The guest's after the cutoff: it leaves the count, the line stays (E17).
	l.clock.Set(at(2026, 11, 16, 15, 0))
	cancel := func(address, id string) ([]*mealsv1.StaffMeal, error) {
		out, err := l.staff().CancelStaffMeal(l.as(address), &mealsv1.CancelStaffMealRequest{IdempotencyKey: key(), StaffMealId: id})
		return out.GetMeals(), err
	}
	_, err = cancel(andrea, list[0].StaffMealId)
	want(t, "someone else's booking", err, codes.PermissionDenied, "staff_meal")
	left, err := cancel(lukas, list[0].StaffMealId)
	if err != nil || len(left) != 1 || l.one(`SELECT count(*)::text FROM billable_lines`) != "1" {
		t.Errorf("cancelled the day before: %v, %v", left, err)
	}
	l.clock.Set(at(2026, 11, 17, 8, 30))
	if left, err = cancel(lukas, list[1].StaffMealId); err != nil || len(left) != 0 || l.one(`SELECT count(*)::text FROM billable_lines`) != "1" {
		t.Errorf("the guest's after the cutoff: %v, %v", left, err)
	}
	_, err = cancel(lukas, list[1].StaffMealId)
	want(t, "cancelled twice", err, codes.NotFound, "staff_meal")
	if d := overview(""); len(d.Meals) != 1 || !d.Meals[0].Cancelled || l.count(day(2026, 11, 17)) != 0 {
		t.Errorf("after both: %v", d)
	}
	if mine, err := l.staff().GetMyStaffMeals(l.as(lukas), nil); err != nil || len(mine.Meals) != 0 || mine.StaffPriceRappen != 475 || mine.Name != "Lukas Meier" {
		t.Errorf("his bookings: %v, %v", mine, err)
	}
	_, err = cancel(lukas, "x")
	want(t, "no ID", err, codes.InvalidArgument, "staff_meal_id")
	l.exec(`INSERT INTO staff_meals (kind, user_id, meal_date, menu, created_at) SELECT 'STAFF', user_id, '2026-11-12', 'VEGAN', '2026-11-01' FROM users WHERE email = $1`, lukas)
	_, err = cancel(lukas, l.one(`SELECT staff_meal_id::text FROM staff_meals WHERE menu = 'VEGAN'`))
	want(t, "a past meal", err, codes.FailedPrecondition, "day_past")
}

func TestStaffMeals_refusals(t *testing.T) {
	l := newLunch(t)
	spielhausen, lernwil := l.sites()
	for _, c := range []struct {
		name       string
		day        int
		site       string
		own, guest mealsv1.MealMenu
		code       codes.Code
		message    string
	}{
		{"nobody", 17, lernwil, 0, 0, codes.InvalidArgument, "nobody"},
		{"no such menu", 17, lernwil, 9, 0, codes.InvalidArgument, "menu"},
		{"no such menu for the guest", 17, lernwil, 0, 9, codes.InvalidArgument, "menu"},
		{"an unknown site", 17, key(), veg, 0, codes.InvalidArgument, "site_id"},
		{"a past day", 1, lernwil, veg, 0, codes.FailedPrecondition, "day_past"},
		{"today after the cutoff", 2, lernwil, veg, 0, codes.FailedPrecondition, "after_cutoff"},
		{"a Sunday", 8, lernwil, veg, 0, codes.FailedPrecondition, "no_lunch_day"},
		{"Thursday at Lernwil", 5, lernwil, veg, 0, codes.FailedPrecondition, "weekday_not_served"},
	} {
		_, err := l.book(lukas, c.day, c.site, c.own, c.guest)
		want(t, c.name, err, c.code, c.message)
	}
	_, err := l.staff().BookStaffMeals(l.as(lukas), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), OwnMenu: veg})
	want(t, "no day", err, codes.InvalidArgument, "day")
	for _, guest := range []string{" ", strings.Repeat("x", 81)} {
		_, err = l.staff().BookStaffMeals(l.as(lukas), &mealsv1.BookStaffMealsRequest{IdempotencyKey: key(), Day: day(2026, 11, 17), SiteId: lernwil, GuestMenu: veg, Guest: guest})
		want(t, "the guest's name", err, codes.InvalidArgument, "guest")
	}
	for _, req := range []*mealsv1.GetStaffMealOverviewRequest{{Month: day(2026, 0, 1)}, {SiteId: key()}} {
		_, err = l.staff().GetStaffMealOverview(l.as(thomas), req)
		want(t, "the overview", err, codes.InvalidArgument, map[bool]string{true: "site_id", false: "month"}[req.Month == nil])
	}
	// Two tabs book his own meal at once: one booking.
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { _, errs[i] = l.book(lukas, 17, spielhausen, veg, 0) })
	}
	wg.Wait()
	booked := 0
	for _, err := range errs {
		if err == nil {
			booked++
		} else {
			want(t, "a second own meal", err, codes.FailedPrecondition, "already_booked")
		}
	}
	if booked != 1 || l.one(`SELECT count(*)::text FROM billable_lines`) != "1" {
		t.Errorf("%d bookings at once", booked)
	}
}

// A site that stops serving the day: the coming meals of the staff go with their lines, an exported line gets its credit.
func TestStaffMeals_followTheWeekdaysOfTheSite(t *testing.T) {
	l := newLunch(t)
	_, lernwil := l.sites()
	if _, err := l.book(lukas, 17, lernwil, veg, veg); err != nil {
		t.Fatal(err)
	}
	l.exec(`UPDATE billable_lines SET consumed_at = '2026-11-02T09:00:00Z' WHERE kind = 'meals.guest'`)
	l.save(func(s *mealsv1.MealSettings) {
		s.Sites = []*mealsv1.MealSite{{SiteId: lernwil, Weekdays: []int32{monday}}}
	})
	l.settle()
	if got := l.one(`SELECT string_agg(text || ' ' || calculation || ' ' || amount_rappen, ' / ' ORDER BY line_id) FROM billable_lines`); got !=
		"Mittagstisch, Gast 17.11.2026 · 1 × CHF 9.50 950 / Mittagstisch, Gast, Gutschrift 17.11.2026 · 1 × −CHF 9.50 -950" {
		t.Errorf("the lines: %s", got)
	}
	if n := l.one(`SELECT count(*)::text FROM staff_meals`); n != "0" {
		t.Errorf("%s bookings are left", n)
	}
	want(t, "nobody", func() error { _, err := l.staff().GetMyStaffMeals(context.Background(), nil); return err }(), codes.Unauthenticated, "no session")
}
