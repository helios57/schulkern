package meals

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/diet"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// guest is a person who eats on a day, as the kitchen knows her; StudentID only finds her tags and is never sent.
type guest struct {
	Name, FirstName, LastName, Menu, Site, StudentID string
	// PersonID is the account of a member of the staff or her row of the staff plan, for her own meal.
	PersonID string
	Kind     mealsv1.KitchenGuestKind
}

// eaters are the people who eat on the day: pupils with a subscription on the weekday or a single meal, enrolled, and the staff with
// their guests, none of them cancelled and nobody of the staff who is away. The caller checks that their site serves lunch.
func eaters(ctx context.Context, db querier, day time.Time) ([]guest, error) {
	bit := int16(1) << ((int(day.Weekday()) + 6) % 7)
	rows, err := db.Query(ctx, `
		SELECT s.first_name || ' ' || s.last_name, s.first_name, s.last_name, x.menu, coalesce(x.site_id::text, ''), s.student_id::text, '', 1
		FROM (SELECT m.student_id, m.menu, m.site_id FROM meal_subscriptions m
		      WHERE m.first_day <= $1 AND (m.last_day IS NULL OR m.last_day >= $1) AND m.weekdays & $2 <> 0
		        AND NOT EXISTS (SELECT 1 FROM meal_day_overrides o WHERE o.student_id = m.student_id AND o.meal_date = $1)
		      UNION ALL
		      SELECT o.student_id, o.menu, o.site_id FROM meal_day_overrides o WHERE o.meal_date = $1 AND o.extra AND o.cancelled_at IS NULL AND o.absent_at IS NULL) x
		JOIN students s USING (student_id)
		WHERE EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = x.student_id AND e.active_period @> $1::date)
		UNION ALL
		SELECT coalesce(m.guest_name, coalesce(u.first_name, p.first_name) || ' ' || coalesce(u.last_name, p.last_name)), coalesce(m.guest_name, u.first_name, p.first_name),
		       coalesce(u.last_name, p.last_name), m.menu, coalesce(m.site_id::text, ''), '', CASE WHEN m.kind = 'STAFF' THEN coalesce(m.user_id, m.member_id)::text ELSE '' END,
		       CASE WHEN m.kind = 'STAFF' THEN 2 ELSE 3 END
		FROM staff_meals m LEFT JOIN users u USING (user_id) LEFT JOIN staff_members p ON p.member_id = m.member_id WHERE m.meal_date = $1 AND m.cancelled_at IS NULL`,
		day, bit)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[guest])
	if err != nil {
		return nil, err
	}
	weekly, err := weeklyEaters(ctx, db, day)
	if err != nil {
		return nil, err
	}
	return notAway(ctx, db, day, append(list, weekly...))
}

// tags are a pupil's consented tags with what they mean for the dish she eats.
func tags(list []diet.Tag, d dish) []*mealsv1.KitchenTag {
	var out []*mealsv1.KitchenTag
	for _, t := range list {
		w := &mealsv1.KitchenTag{Allergen: mealsv1.Allergen(t.Allergen), State: mealsv1.KitchenTagState_KITCHEN_TAG_STATE_PRESENT}
		if slices.Contains(d.Allergens, int16(t.Allergen)) {
			w.State = mealsv1.KitchenTagState_KITCHEN_TAG_STATE_IN_MENU
			if t.LifeThreatening {
				w.State = mealsv1.KitchenTagState_KITCHEN_TAG_STATE_ANAPHYLAXIS
			}
		}
		out = append(out, w)
	}
	return out
}

// GetKitchenDay returns the kitchen list of a day.
func (s *Service) GetKitchenDay(ctx context.Context, req *mealsv1.GetKitchenDayRequest) (*mealsv1.GetKitchenDayResponse, error) {
	day, ok := time.Time{}, true
	if req.GetDay() != nil {
		if day, ok = parseDay(req.GetDay()); !ok {
			return nil, invalid("day")
		}
	}
	out := &mealsv1.GetKitchenDayResponse{}
	err := s.read(ctx, "reading the kitchen list", func(tx pgx.Tx, now time.Time) error {
		if day.IsZero() {
			day = dayOf(now)
		}
		calendar, err := readCalendar(ctx, tx)
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		if _, known := r.site(req.GetSiteId()); !known && req.GetSiteId() != "" {
			return invalid("site_id")
		}
		for _, x := range r.Sites {
			out.Sites = append(out.Sites, x.wire())
		}
		out.CurrentDay = wireDay(dayOf(now))
		out.Day, out.Today, out.Served = wireDay(day), day.Equal(dayOf(now)), r.serves(calendar, req.GetSiteId(), day)
		var guests []guest
		if out.Served {
			if guests, err = eaters(ctx, tx, day); err != nil {
				return err
			}
			if guests, err = s.absences.atSchool(ctx, tx, day, guests); err != nil {
				return err
			}
		}
		guests = slices.DeleteFunc(guests, func(g guest) bool {
			site := r.place(g.Site)
			return (req.GetSiteId() != "" && site != req.GetSiteId()) || !r.serves(calendar, site, day)
		})
		slices.SortFunc(guests, func(a, b guest) int {
			return cmp.Or(cmp.Compare(index(menuNames, a.Menu), index(menuNames, b.Menu)), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.LastName, b.LastName), cmp.Compare(a.Name, b.Name))
		})
		dishes, err := readDishes(ctx, tx, day, day, true)
		if err != nil {
			return err
		}
		served := map[string]dish{}
		for _, d := range dishes {
			served[d.Menu] = d
		}
		var students []string
		for _, g := range guests {
			if g.StudentID != "" {
				students = append(students, g.StudentID)
			}
		}
		consented, err := diet.Consented(ctx, tx, students)
		if err != nil {
			return err
		}
		flagged, err := diet.Flagged(ctx, tx, students)
		if err != nil {
			return err
		}
		count := map[string]int32{}
		for _, g := range guests {
			count[g.Menu]++
			w := &mealsv1.KitchenGuest{Name: g.Name, Menu: wireMenu(g.Menu), Kind: g.Kind, Tags: tags(consented[g.StudentID], served[g.Menu])}
			if flagged[g.StudentID] {
				w.Tags = append(w.Tags, &mealsv1.KitchenTag{State: mealsv1.KitchenTagState_KITCHEN_TAG_STATE_ASK_PARENTS})
			}
			out.Guests = append(out.Guests, w)
		}
		for _, m := range menuNames[1:] {
			d := served[m]
			out.Totals = append(out.Totals, &mealsv1.KitchenTotal{Menu: wireMenu(m), Count: count[m], Dish: d.Name, Declared: d.Declared, Allergens: wireAllergens(d.Allergens)})
		}
		return nil
	})
	return out, err
}
