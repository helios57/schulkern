package meals_test

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The weekly menu, its allergens and the consented tags in the kitchen (slice 3A.4; UJ-03.S5).

const (
	peanuts = mealsv1.Allergen_ALLERGEN_GROUP_5
	milk    = mealsv1.Allergen_ALLERGEN_GROUP_7
	celery  = mealsv1.Allergen_ALLERGEN_GROUP_9
	std     = mealsv1.MealMenu_MEAL_MENU_STANDARD
)

func (l *lunch) menus() meals.MenuService { return meals.MenuService{Service: l.svc} }

func (l *lunch) week(address string, d int) *mealsv1.MenuWeek {
	l.t.Helper()
	out, err := l.menus().GetMenuWeek(l.as(address), &mealsv1.GetMenuWeekRequest{Day: day(2026, 11, d)})
	if err != nil {
		l.t.Fatal(err)
	}
	return out.Week
}

func dish(d int, menu mealsv1.MealMenu, name string, declared bool, allergens ...mealsv1.Allergen) *mealsv1.MenuDish {
	return &mealsv1.MenuDish{Day: day(2026, 11, d), Menu: menu, Dish: name, Declared: declared, Allergens: allergens}
}

func (l *lunch) saveMenu(address string, version int64, publish bool, dishes ...*mealsv1.MenuDish) (*mealsv1.MenuWeek, error) {
	out, err := l.menus().SaveMenuWeek(l.as(address), &mealsv1.SaveMenuWeekRequest{IdempotencyKey: key(), Monday: day(2026, 11, 16), Dishes: dishes, Publish: publish, Version: version})
	return out.GetWeek(), err
}

func TestMenu_draftPublishedCorrected(t *testing.T) {
	l := newLunch(t)
	curry := dish(17, veg, "Gemüse-Erdnuss-Curry mit Reis", true, peanuts, celery)
	stew := dish(17, std, " Pouletgeschnetzeltes ", false)
	w, err := l.saveMenu(elena, 0, false, curry, stew, dish(18, veg, "", false))
	if err != nil || w.Published || len(w.Dishes) != 2 || w.Version != 1 || len(w.Days) != 5 {
		t.Fatalf("the draft: %v, %v", w, err)
	}
	if got := w.Dishes[0]; got.Dish != "Pouletgeschnetzeltes" || got.Declared || len(got.Allergens) != 0 {
		t.Errorf("a dish without a declaration: %v", got)
	}
	if w = l.week(mirjam, 18); w.Published || len(w.Dishes) != 0 || !proto.Equal(w.Monday, day(2026, 11, 16)) {
		t.Errorf("Mirjam sees a draft: %v", w)
	}
	_, err = l.saveMenu(elena, 0, false, curry)
	want(t, "a form opened before", err, codes.Aborted, "stale")
	if _, err = l.saveMenu(elena, 1, true, curry, stew); err != nil {
		t.Fatal(err)
	}
	if w = l.week(mirjam, 20); !w.Published || len(w.Dishes) != 2 || !slices.Equal(w.Dishes[1].Allergens, []mealsv1.Allergen{peanuts, celery}) {
		t.Errorf("published: %v", w)
	}
	// A correction shows at once, and saving without publishing never takes the week back.
	if w, err = l.saveMenu(elena, 2, false, dish(17, veg, "Gemüse-Curry", true)); err != nil || !w.Published {
		t.Errorf("corrected: %v, %v", w, err)
	}
	if w = l.week(mirjam, 17); len(w.Dishes) != 1 || !w.Dishes[0].Declared || len(w.Dishes[0].Allergens) != 0 {
		t.Errorf("none of the 14 groups: %v", w)
	}
	if got := l.one(`SELECT string_agg(array_to_string(scopes, ','), ' ' ORDER BY event_id) FROM domain_events WHERE type LIKE '%MenuChanged'`); got != "kitchen school school" {
		t.Errorf("the events reach %q", got)
	}
	for name, d := range map[string]*mealsv1.MenuDish{
		"another week": dish(24, veg, "x", false), "a Saturday": dish(21, veg, "x", false), "no menu line": dish(17, 0, "x", false),
		"a long name": dish(17, veg, strings.Repeat("x", 201), false),
	} {
		_, err := l.saveMenu(elena, 3, false, d)
		want(t, name, err, codes.InvalidArgument, "dish")
	}
	_, err = l.saveMenu(elena, 3, false, curry, curry)
	want(t, "a dish twice", err, codes.InvalidArgument, "dish")
	for name, d := range map[string]*mealsv1.MenuDish{
		"allergens without a declaration": dish(17, veg, "x", false, milk), "an allergen twice": dish(17, veg, "x", true, milk, milk), "no such group": dish(17, veg, "x", true, 15),
	} {
		_, err := l.saveMenu(elena, 3, false, d)
		want(t, name, err, codes.InvalidArgument, "allergen")
	}
	_, err = l.menus().SaveMenuWeek(l.as(elena), &mealsv1.SaveMenuWeekRequest{IdempotencyKey: key(), Monday: day(2026, 11, 17)})
	want(t, "not a Monday", err, codes.InvalidArgument, "day")
	_, err = l.menus().GetMenuWeek(l.as(elena), &mealsv1.GetMenuWeekRequest{Day: day(2026, 13, 1)})
	want(t, "no such day", err, codes.InvalidArgument, "day")

	// Without a day: this week, on a Saturday the next one. The Christmas week has no lunch.
	current := func() *mealsv1.MenuWeek {
		out, err := l.menus().GetMenuWeek(l.as(mirjam), nil)
		if err != nil {
			t.Fatal(err)
		}
		return out.Week
	}
	if w = current(); !proto.Equal(w.Monday, day(2026, 11, 2)) {
		t.Errorf("on Monday: %v", w)
	}
	l.clock.Set(at(2026, 12, 19, 9, 0))
	if w = current(); !proto.Equal(w.Monday, day(2026, 12, 21)) || len(w.Days) != 0 {
		t.Errorf("on Saturday before the holidays: %v", w)
	}
}

// Two people open the same new week and save: the second one is told that her form is stale.
func TestMenu_twoFirstSaves(t *testing.T) {
	l := newLunch(t)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = l.saveMenu([]string{elena, karin}[i%2], 0, false, dish(17, veg, "x", false))
		})
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		if err == nil {
			saved++
		} else if status.Convert(err).Message() != "stale" {
			t.Errorf("a loser got %v", err)
		}
	}
	if saved != 1 {
		t.Errorf("%d of the first saves won", saved)
	}
}

// Only a consented tag shows; it is highlighted when the dish of the pupil's own menu declares it, red when it is life-threatening.
func TestKitchen_showsConsentedTagsAgainstTheMenu(t *testing.T) {
	l := newLunch(t)
	ben := l.one(`SELECT student_id::text FROM students WHERE first_name = 'Ben' AND last_name = 'Kaufmann'`)
	l.subscribe(l.as(mirjam), l.leo, tueThu(christmas, day(2026, 11, 3)))
	p := tueThu(christmas, day(2026, 11, 3))
	p.Menu = std
	l.subscribe(l.as(thomas), ben, p)
	kitchen := func() map[string]*mealsv1.KitchenGuest {
		t.Helper()
		out, err := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 11, 17)})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]*mealsv1.KitchenGuest{}
		for _, g := range out.Guests {
			got[g.Name] = g
		}
		return got
	}
	state := func(name string) mealsv1.KitchenTagState {
		t.Helper()
		g := kitchen()[name]
		if g == nil || len(g.Tags) != 1 {
			t.Fatalf("%s: %v", name, g)
		}
		return g.Tags[0].State
	}
	const present, inMenu, alarm = mealsv1.KitchenTagState_KITCHEN_TAG_STATE_PRESENT, mealsv1.KitchenTagState_KITCHEN_TAG_STATE_IN_MENU, mealsv1.KitchenTagState_KITCHEN_TAG_STATE_ANAPHYLAXIS
	if state("Leo Keller") != present || state("Ben Kaufmann") != present {
		t.Error("without a menu a tag is highlighted")
	}
	if _, err := l.saveMenu(elena, 0, false, dish(17, veg, "Curry", true, peanuts, celery), dish(17, std, "Braten", true, celery)); err != nil {
		t.Fatal(err)
	}
	if state("Leo Keller") != alarm || state("Ben Kaufmann") != present {
		t.Errorf("Leo %s, Ben %s", state("Leo Keller"), state("Ben Kaufmann"))
	}
	// Peanuts in the standard dish are not Leo's concern, milk there is Ben's.
	if _, err := l.saveMenu(elena, 1, false, dish(17, veg, "Curry", true), dish(17, std, "Braten", true, peanuts, milk)); err != nil {
		t.Fatal(err)
	}
	if state("Leo Keller") != present || state("Ben Kaufmann") != inMenu {
		t.Errorf("Leo %s, Ben %s", state("Leo Keller"), state("Ben Kaufmann"))
	}
	l.exec(`UPDATE student_diet_tags SET revoked_at = '2026-11-02T09:00:00Z' WHERE student_id = $1::uuid`, l.leo)
	// The vital interest (REQ-CUST-GOV-004): that there is a life-threatening allergy stays, which one does not.
	if g := kitchen()["Leo Keller"]; len(g.Tags) != 1 || g.Tags[0].State != mealsv1.KitchenTagState_KITCHEN_TAG_STATE_ASK_PARENTS || g.Tags[0].Allergen != 0 {
		t.Errorf("without a consent: %v", g)
	}
	l.exec(`UPDATE student_diet_tags SET revoked_at = '2026-11-02T09:00:00Z'`)
	if g := kitchen()["Ben Kaufmann"]; len(g.Tags) != 0 {
		t.Errorf("Ben's milk without a consent: %v", g)
	}
}
