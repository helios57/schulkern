package seed

// The lunch of the public demo (feature meals; REQ-TECH-QA-012, REQ-CUST-OPS-003 to -005, -013): subscriptions of some families, single
// days, a menu for the weeks around the reset, and the meals of the staff, so that every page of the lunch shows something to the office,
// the kitchen, a teacher and a parent. Written with the commands of the feature; the tables exist whether it is on or not, and with it off
// nobody sees them. The dishes are invented.

import (
	"context"
	"fmt"
	"slices"
	"time"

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

// demoDish is a day of the menu: the dish of each line with its allergens (nil: not declared).
type demoDish struct {
	standard, vegetarian, vegan string
	meat, dairy, plants         []mealsv1.Allergen
}

var demoDishes = []demoDish{
	{"Spaghetti Bolognese", "Spaghetti mit Tomatensauce", "Spaghetti mit Linsensauce", allergens(1, 7, 9), allergens(1, 7), allergens(1)},
	{"Pouletgeschnetzeltes mit Reis", "Gemüsecurry mit Reis und Paneer", "Kichererbsencurry mit Reis", allergens(7), allergens(7), allergens()},
	{"Älplermagronen mit Apfelmus", "Älplermagronen ohne Speck", "Kartoffelgratin mit Haferrahm", allergens(1, 3, 7), allergens(1, 3, 7), allergens(1)},
	{"Fischknusperli mit Salzkartoffeln", "Käseküchlein mit Salat", "Falafel mit Couscous", allergens(1, 3, 4), allergens(1, 3, 7), allergens(1, 11)},
	{"Pizza mit Schinken", "Pizza Margherita", "Gemüsepizza", allergens(1, 7), allergens(1, 7), nil},
	{"Hackbraten mit Kartoffelstock", "Linsenbraten mit Kartoffelstock", "Linsenbraten mit Ofenkartoffeln", allergens(1, 3, 7), allergens(1, 3, 7), allergens(1)},
	{"Riz Casimir", "Tofu Casimir", "Tofu Casimir mit Kokosmilch", allergens(7), allergens(6, 7), allergens(6)},
}

func allergens(groups ...int32) []mealsv1.Allergen {
	out := []mealsv1.Allergen{}
	for _, g := range groups {
		out = append(out, mealsv1.Allergen(g))
	}
	return out
}

func localDate(d time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(d.Year()), Month: int32(d.Month()), Day: int32(d.Day())}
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
	// A flat rate since the beginning of this month; what was eaten before is billed per meal.
	if _, err := y.tx.Exec(y.ctx, `INSERT INTO meal_billing (valid_from, mode) VALUES (date_trunc('month', $1::timestamp)::date, 'FLAT')`, today); err != nil {
		return err
	}
	if _, err := y.tx.Exec(y.ctx, `
		INSERT INTO meal_flat_rates (valid_from, weekdays, price_rappen, staff_price_rappen)
		SELECT date_trunc('month', $1::timestamp)::date, weekdays, price, staff
		FROM (VALUES (0, 950, 475), (1, 4000, 2000), (2, 7500, 3750), (3, 10500, 5250), (4, 13000, 6500), (5, 15000, 7500)) r (weekdays, price, staff)`, today); err != nil {
		return err
	}
	office := y.as(y.admin)
	eating := slices.Concat(hers, others)
	for i, id := range eating {
		p := lunchPlans[i%len(lunchPlans)]
		if _, err := svc.SubscribeMeals(office, &mealsv1.SubscribeMealsRequest{IdempotencyKey: y.key(), StudentId: id,
			Plan: &mealsv1.MealPlan{Weekdays: p.days, Menu: p.menu, Period: mealsv1.MealPeriod_MEAL_PERIOD_YEAR, FirstDay: localDate(first)}}); err != nil {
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
	return y.menus(svc, who(Elena.Persona), today)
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

// menus writes the menu of the week of the reset and the next one, published, and of the one after as a draft.
func (y *year) menus(svc *meals.Service, kitchen context.Context, today time.Time) error {
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	for week := range 3 {
		first := monday.AddDate(0, 0, 7*week)
		req := &mealsv1.SaveMenuWeekRequest{IdempotencyKey: y.key(), Monday: localDate(first), Publish: week < 2}
		for d := range 5 {
			dish, day := demoDishes[(5*week+d)%len(demoDishes)], localDate(first.AddDate(0, 0, d))
			for _, line := range []struct {
				menu      mealsv1.MealMenu
				name      string
				allergens []mealsv1.Allergen
			}{
				{mealsv1.MealMenu_MEAL_MENU_STANDARD, dish.standard, dish.meat},
				{mealsv1.MealMenu_MEAL_MENU_VEGETARIAN, dish.vegetarian, dish.dairy},
				{mealsv1.MealMenu_MEAL_MENU_VEGAN, dish.vegan, dish.plants},
			} {
				req.Dishes = append(req.Dishes, &mealsv1.MenuDish{Day: day, Menu: line.menu, Dish: line.name, Declared: line.allergens != nil, Allergens: line.allergens})
			}
		}
		if _, err := (meals.MenuService{Service: svc}).SaveMenuWeek(kitchen, req); err != nil {
			return fmt.Errorf("the menu: %w", err)
		}
	}
	return nil
}
