package seed

// The lunch of the public demo (feature meals; REQ-TECH-QA-012, REQ-CUST-OPS-003 to -005): subscriptions of some families, single
// days, and the meals of the staff, so that every page of the lunch shows something to the office,
// the kitchen, a teacher and a parent. Written with the commands of the feature; the tables exist whether it is on or not, and with it off
// nobody sees them.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

const (
	// lunchEvery: every n-th child of the roster eats at school; the children of the demo's parent always do.
	lunchEvery = 4
	// lunchSince is how many days before the reset the subscriptions began, within the school year.
	lunchSince = 14
	// lunchAhead is how far a single day is looked for: past the longest holidays inside a school year.
	lunchAhead = 21
)

// lunchPlans are the weekdays and the menu of the children who eat, in turn.
var lunchPlans = []struct {
	days []int32
	menu mealsv1.MealMenu
}{
	{[]int32{1, 2, 4}, mealsv1.MealMenu_MEAL_MENU_STANDARD},
	{[]int32{1, 4}, mealsv1.MealMenu_MEAL_MENU_VEGETARIAN},
	{[]int32{1, 2, 3, 4, 5}, mealsv1.MealMenu_MEAL_MENU_STANDARD},
	{[]int32{2, 4}, mealsv1.MealMenu_MEAL_MENU_VEGAN},
}

func localDate(d time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(d.Year()), Month: int32(d.Month()), Day: int32(d.Day())}
}

// flatRates are what the lunch costs, for a child and for the staff, by the weekdays of a subscription; 0 is a single meal without one.
var flatRates = [][2]int64{{950, 475}, {4000, 2000}, {7500, 3750}, {10500, 5250}, {13000, 6500}, {15000, 7500}}

func writeFlatRates(ctx context.Context, tx pgx.Tx) error {
	for weekdays, r := range flatRates {
		if _, err := tx.Exec(ctx, `UPDATE meal_flat_rates SET price_rappen = $2, staff_price_rappen = $3 WHERE weekdays = $1`, weekdays, r[0], r[1]); err != nil {
			return err
		}
	}
	return nil
}

// lunch writes the lunch of the demo. In the summer the subscriptions are those of the year that ended, and no single day is found.
func (y *year) lunch(accounts map[string]string) error {
	from, to, _ := SchoolYear(y.now)
	z := y.now.In(clock.Zurich)
	today := time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
	first := today.AddDate(0, 0, -lunchSince)
	if first.Before(from) {
		first = from
	}
	if last := to.AddDate(0, 0, -lunchSince); first.After(last) {
		first = last
	}
	svc := meals.NewServiceOn(y.tx, y.at(y.now), y.log)
	who := func(persona string) context.Context {
		p, _ := ByPersona(persona)
		return y.as(session.Principal{UserID: accounts[persona], SessionID: "demo-seed", Roles: p.Roles})
	}
	var hers, others []string
	rows, err := y.tx.Query(y.ctx, `
		SELECT st.student_id::text, EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
		                                    WHERE sg.student_id = st.student_id AND g.user_id = $1::uuid)
		FROM students st JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		ORDER BY st.last_name, st.first_name, st.student_id`, accounts[Mirjam.Persona], first)
	if err != nil {
		return err
	}
	defer rows.Close()
	for n := 0; rows.Next(); n++ {
		var id string
		var own bool
		if err := rows.Scan(&id, &own); err != nil {
			return err
		}
		if own {
			hers = append(hers, id)
		} else if n%lunchEvery == 0 {
			others = append(others, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := writeFlatRates(y.ctx, y.tx); err != nil {
		return err
	}
	office := y.as(y.admin)
	eating := slices.Concat(hers, others)
	for i, id := range eating {
		p := lunchPlans[i%len(lunchPlans)]
		if _, err := svc.SubscribeMeals(office, &mealsv1.SubscribeMealsRequest{IdempotencyKey: y.key(), StudentId: id,
			Plan: &mealsv1.MealPlan{Weekdays: p.days, Menu: p.menu, FirstDay: localDate(first)}}); err != nil {
			return fmt.Errorf("a subscription: %w", err)
		}
	}
	// next does something on the first day from the given one on that the feature takes; none is no error (holidays, the end of the year).
	next := func(ahead int, do func(day *commonv1.LocalDate) error) error {
		for n := ahead; n < ahead+lunchAhead; n++ {
			if err := do(localDate(today.AddDate(0, 0, n))); status.Code(err) != codes.FailedPrecondition {
				return err
			}
		}
		return nil
	}
	cancel := func(ctx context.Context, student string, ahead int) error {
		return next(ahead, func(day *commonv1.LocalDate) error {
			_, err := svc.CancelMeal(ctx, &mealsv1.CancelMealRequest{IdempotencyKey: y.key(), StudentId: student, Day: day})
			return err
		})
	}
	// The parent signs a child off on a day to come; the office two children, one of them for today when there is lunch.
	if len(hers) > 0 {
		if err := cancel(who(Mirjam.Persona), hers[0], 1); err != nil {
			return fmt.Errorf("a day signed off: %w", err)
		}
	}
	for i, id := range others[:min(2, len(others))] {
		if err := cancel(office, id, i); err != nil {
			return fmt.Errorf("a day signed off: %w", err)
		}
	}
	if len(others) > 3 {
		// A single meal on a day she does not eat otherwise.
		if err := next(1, func(day *commonv1.LocalDate) error {
			if slices.Contains(lunchPlans[(len(hers)+3)%len(lunchPlans)].days, int32(time.Date(int(day.Year), time.Month(day.Month), int(day.Day), 0, 0, 0, 0, time.UTC).Weekday())) {
				return status.Error(codes.FailedPrecondition, "eats")
			}
			_, err := svc.AddMeal(office, &mealsv1.AddMealRequest{IdempotencyKey: y.key(), StudentId: others[3], Day: day, Menu: mealsv1.MealMenu_MEAL_MENU_STANDARD})
			return err
		}); err != nil {
			return fmt.Errorf("a single meal: %w", err)
		}
	}
	if err := y.staffLunch(svc, who, next); err != nil {
		return err
	}
	// From now on the office enters the weekdays; the families keep their single days.
	if _, err := y.tx.Exec(y.ctx, `UPDATE meal_settings SET weekdays_by = 'OFFICE'`); err != nil {
		return err
	}
	return nil
}

// staffLunch enters the weekly lunch of the teacher, single meals of him and the school admin, and a guest.
func (y *year) staffLunch(svc *meals.Service, who func(string) context.Context, next func(int, func(*commonv1.LocalDate) error) error) error {
	sites, err := y.siteRows()
	if err != nil || len(sites) == 0 {
		return err
	}
	staff := meals.StaffMealService{Service: svc}
	// The teacher eats every Tuesday and Thursday; he enters it himself, so nobody has to be told.
	if err := next(1, func(day *commonv1.LocalDate) error {
		_, err := staff.SaveStaffSubscription(who(Lukas.Persona), &mealsv1.SaveStaffSubscriptionRequest{IdempotencyKey: y.key(), Weekdays: []int32{2, 4},
			Menu: mealsv1.MealMenu_MEAL_MENU_VEGETARIAN, SiteId: sites[0].ID, FirstDay: day})
		return err
	}); err != nil {
		return fmt.Errorf("the weekly lunch of the teacher: %w", err)
	}
	for i, b := range []struct {
		persona, guest string
		own            mealsv1.MealMenu
	}{
		{Lukas.Persona, "", mealsv1.MealMenu_MEAL_MENU_STANDARD},
		{Lukas.Persona, "", mealsv1.MealMenu_MEAL_MENU_VEGETARIAN},
		{Karin.Persona, "Gast der Schulleitung", mealsv1.MealMenu_MEAL_MENU_VEGETARIAN},
	} {
		req := &mealsv1.BookStaffMealsRequest{SiteId: sites[0].ID, OwnMenu: b.own, Guest: b.guest}
		if b.guest != "" {
			req.GuestMenu = mealsv1.MealMenu_MEAL_MENU_STANDARD
		}
		if err := next(1+i%2, func(day *commonv1.LocalDate) error {
			req.IdempotencyKey, req.Day = y.key(), day
			_, err := staff.BookStaffMeals(who(b.persona), req)
			return err
		}); err != nil {
			return fmt.Errorf("a meal of the staff: %w", err)
		}
	}
	return nil
}
