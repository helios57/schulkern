package meals_test

import (
	"slices"
	"testing"

	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

const std = mealsv1.MealMenu_MEAL_MENU_STANDARD

// The kitchen reads the consented allergens; that there is a life-threatening one stays without a consent, but not which (REQ-CUST-GOV-004).
func TestKitchen_showsConsentedAllergens(t *testing.T) {
	l := newLunch(t)
	ben := l.student("Ben", "Kaufmann")
	l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3)))
	p := tueThu(day(2026, 11, 3))
	p.Menu = std
	l.subscribe(l.as(thomas), ben, p)
	kitchen := func(name string) *mealsv1.KitchenGuest {
		t.Helper()
		out, err := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 11, 17)})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(out.Guests, func(g *mealsv1.KitchenGuest) bool { return g.Name == name })
		if i < 0 {
			t.Fatalf("%s does not eat: %v", name, out.Guests)
		}
		return out.Guests[i]
	}
	if g := kitchen("Leo Keller"); !slices.Equal(g.Allergens, []mealsv1.Allergen{mealsv1.Allergen_ALLERGEN_GROUP_5}) || g.AskParents {
		t.Errorf("Leo's peanuts: %v", g)
	}
	if g := kitchen("Ben Kaufmann"); !slices.Equal(g.Allergens, []mealsv1.Allergen{mealsv1.Allergen_ALLERGEN_GROUP_7}) || g.AskParents {
		t.Errorf("Ben's milk: %v", g)
	}
	l.exec(`UPDATE student_diet_tags SET revoked_at = '2026-11-02T09:00:00Z'`)
	if g := kitchen("Leo Keller"); len(g.Allergens) != 0 || !g.AskParents {
		t.Errorf("Leo without a consent: %v", g)
	}
	if g := kitchen("Ben Kaufmann"); len(g.Allergens) != 0 || g.AskParents {
		t.Errorf("Ben without a consent: %v", g)
	}
}
