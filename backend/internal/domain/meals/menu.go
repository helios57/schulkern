package meals

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/core/events"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The weekly menu with its declared allergens (slice 3A.4; REQ-CUST-OPS-013; UJ-03.S5). A dish whose allergens nobody declared is told
// apart from a dish without allergens everywhere: allergens NULL and an empty list.

// EventMenu is the type of the live event of a saved menu.
var EventMenu = string((&mealsv1.MenuChanged{}).ProtoReflect().Descriptor().FullName())

// maxDish is the longest name of a dish.
const maxDish = 200

// MenuService implements MenuService.
type MenuService struct {
	mealsv1.UnimplementedMenuServiceServer
	*Service
}

// dish is a row of menu_dishes.
type dish struct {
	Day       time.Time
	Menu      string
	Name      string
	Declared  bool
	Allergens []int16
}

func mondayOf(d time.Time) time.Time { return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)) }

// readDishes are the dishes of the days from first to last; a draft only with drafts.
func readDishes(ctx context.Context, db querier, first, last time.Time, drafts bool) ([]dish, error) {
	rows, err := db.Query(ctx, `
		SELECT d.meal_date, d.menu, d.dish, d.allergens IS NOT NULL, coalesce(d.allergens, '{}')
		FROM menu_dishes d JOIN menus m USING (week_start)
		WHERE d.meal_date BETWEEN $1 AND $2 AND (m.published_at IS NOT NULL OR $3) ORDER BY d.meal_date, d.menu`, first, last, drafts)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[dish])
}

func (d dish) wire() *mealsv1.MenuDish {
	return &mealsv1.MenuDish{Day: wireDay(d.Day), Menu: wireMenu(d.Menu), Dish: d.Name, Declared: d.Declared, Allergens: wireAllergens(d.Allergens)}
}

func wireAllergens(list []int16) []mealsv1.Allergen {
	out := make([]mealsv1.Allergen, 0, len(list))
	for _, a := range list {
		out = append(out, mealsv1.Allergen(a))
	}
	return out
}

// week reads the menu of a week as the caller sees it.
func (s MenuService) week(ctx context.Context, tx pgx.Tx, monday time.Time, writes bool) (*mealsv1.MenuWeek, error) {
	out := &mealsv1.MenuWeek{Monday: wireDay(monday)}
	r, err := readRules(ctx, tx, false)
	if err != nil {
		return nil, err
	}
	calendar, err := readCalendar(ctx, tx)
	if err != nil {
		return nil, err
	}
	for i := range 5 {
		d := monday.AddDate(0, 0, i)
		if r.serves(calendar, "", d) {
			out.Days = append(out.Days, wireDay(d))
		}
	}
	err = tx.QueryRow(ctx, `SELECT row_version, published_at IS NOT NULL FROM menus WHERE week_start = $1`, monday).Scan(&out.Version, &out.Published)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if !out.Published && !writes {
		return out, nil
	}
	dishes, err := readDishes(ctx, tx, monday, monday.AddDate(0, 0, 4), writes)
	if err != nil {
		return nil, err
	}
	for _, d := range dishes {
		out.Dishes = append(out.Dishes, d.wire())
	}
	return out, nil
}

// GetMenuWeek returns the menu of a week.
func (s MenuService) GetMenuWeek(ctx context.Context, req *mealsv1.GetMenuWeekRequest) (*mealsv1.GetMenuWeekResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var day time.Time
	if req.GetDay() != nil {
		var ok bool
		if day, ok = parseDay(req.GetDay()); !ok {
			return nil, invalid("day")
		}
	}
	out := &mealsv1.GetMenuWeekResponse{}
	err = s.read(ctx, "reading the menu", func(tx pgx.Tx, now time.Time) error {
		if day.IsZero() {
			// On the weekend the week that comes is the one people look for.
			day = dayOf(now).AddDate(0, 0, 2)
			if EveryWeekday.Has(dayOf(now)) {
				day = dayOf(now)
			}
		}
		out.Week, err = s.week(ctx, tx, mondayOf(day), authz.Allow(subject(p), authz.ActionMenuWrite))
		return err
	})
	return out, err
}

// cleanDishes checks the dishes of a request: one per day of the week and menu line; an empty one is left out.
func cleanDishes(monday time.Time, list []*mealsv1.MenuDish) ([]dish, error) {
	var out []dish
	seen := map[string]bool{}
	for _, w := range list {
		d := dish{Name: strings.TrimSpace(w.GetDish()), Declared: w.GetDeclared()}
		var ok1, ok2 bool
		d.Day, ok1 = parseDay(w.GetDay())
		d.Menu, ok2 = menuName(w.GetMenu())
		id := iso(d.Day) + d.Menu
		if !ok1 || !ok2 || seen[id] || !mondayOf(d.Day).Equal(monday) || !EveryWeekday.Has(d.Day) || utf8.RuneCountInString(d.Name) > maxDish {
			return nil, invalid("dish")
		}
		seen[id] = true
		if d.Name == "" {
			continue
		}
		last := int16(0)
		for _, a := range w.GetAllergens() {
			if !d.Declared || !diet.Allergen(a).Valid() || int16(a) <= last {
				return nil, invalid("allergen")
			}
			last = int16(a)
			d.Allergens = append(d.Allergens, last)
		}
		out = append(out, d)
	}
	return out, nil
}

// SaveMenuWeek saves the menu of a week and publishes it when asked.
func (s MenuService) SaveMenuWeek(ctx context.Context, req *mealsv1.SaveMenuWeekRequest) (*mealsv1.SaveMenuWeekResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	monday, ok := parseDay(req.GetMonday())
	if !ok || !mondayOf(monday).Equal(monday) {
		return nil, invalid("day")
	}
	dishes, err := cleanDishes(monday, req.GetDishes())
	if err != nil {
		return nil, err
	}
	out := &mealsv1.SaveMenuWeekResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveMenuWeek", out, func(tx pgx.Tx, now time.Time) error {
		// The row is made first, so two first saves of a week wait for each other too; version 0 is a week nobody saved.
		if _, err := tx.Exec(ctx, `INSERT INTO menus (week_start, updated_at, row_version) VALUES ($1, $2, 0) ON CONFLICT DO NOTHING`, monday, now); err != nil {
			return err
		}
		var version int64
		if err := tx.QueryRow(ctx, `SELECT row_version FROM menus WHERE week_start = $1 FOR UPDATE`, monday).Scan(&version); err != nil {
			return err
		}
		if version != req.GetVersion() {
			return status.Error(codes.Aborted, "stale")
		}
		var published bool
		if err := tx.QueryRow(ctx, `
			UPDATE menus SET row_version = row_version + 1, updated_at = $2, updated_by = $3::uuid,
			       published_at = CASE WHEN $4 THEN coalesce(published_at, $2) ELSE published_at END,
			       published_by = CASE WHEN $4 THEN coalesce(published_by, $3::uuid) ELSE published_by END
			WHERE week_start = $1 RETURNING published_at IS NOT NULL`, monday, now, p.UserID, req.GetPublish()).Scan(&published); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM menu_dishes WHERE week_start = $1`, monday); err != nil {
			return err
		}
		for _, d := range dishes {
			var allergens []int16 // nil: not declared
			if d.Declared {
				allergens = append([]int16{}, d.Allergens...)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO menu_dishes (week_start, meal_date, menu, dish, allergens) VALUES ($1, $2, $3, $4, $5)`,
				monday, d.Day, d.Menu, d.Name, allergens); err != nil {
				return err
			}
		}
		payload, err := proto.Marshal(&mealsv1.MenuChanged{Monday: wireDay(monday)})
		if err != nil {
			return err
		}
		scope := events.ScopeKitchen
		if published {
			scope = events.ScopeSchool
		}
		if err := events.Append(ctx, tx, now, events.New{Scopes: []string{scope}, Type: EventMenu, EntityID: kitchenID, RowVersion: now.UnixMicro(), Payload: payload}); err != nil {
			return err
		}
		out.Week, err = s.week(ctx, tx, monday, true)
		return err
	}, func(tx pgx.Tx, _, _ time.Time) (err error) {
		out.Week, err = s.week(ctx, tx, monday, true)
		return err
	})

	if err != nil {
		return nil, err
	}
	return out, nil
}
