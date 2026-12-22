package meals

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The meals of the staff and their guests (slice 3A.4; REQ-CUST-OPS-014; UJ-03.S9, E17). A staff meal is a line with the staff member as
// debtor at the staff price; a guest meal is a line on the school's cost centre at the meal price, which nobody pays.

// EventStaff is the type of the live event of a change of the staff and guest meals.
var EventStaff = string((&mealsv1.StaffMealsChanged{}).ProtoReflect().Descriptor().FullName())

// The kinds of line of the staff and guest meals.
const (
	LineStaff = "meals.staff"
	LineGuest = "meals.guest"
)

// maxGuest is the longest name of a guest for the kitchen.
const maxGuest = 80

// StaffMealService implements StaffMealService.
type StaffMealService struct {
	mealsv1.UnimplementedStaffMealServiceServer
	*Service
}

// staffMeals reads bookings with their line: the conditions are SQL on m (staff_meals) and take args from $1.
func staffMeals(ctx context.Context, db querier, r rules, where string, args ...any) ([]*mealsv1.StaffMeal, error) {
	rows, err := db.Query(ctx, `
		SELECT m.staff_meal_id::text, m.meal_date, coalesce(m.guest_name, ''), u.first_name || ' ' || u.last_name, m.menu, coalesce(m.site_id::text, ''),
		       coalesce(l.amount_rappen, 0), coalesce(l.cost_centre, ''), m.cancelled_at IS NOT NULL
		FROM staff_meals m JOIN users u USING (user_id) LEFT JOIN billable_lines l ON l.source_id = m.staff_meal_id AND l.kind IN ('`+LineStaff+`', '`+LineGuest+`')
		WHERE `+where+` ORDER BY m.meal_date, m.kind DESC, u.last_name, u.first_name, m.staff_meal_id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*mealsv1.StaffMeal, error) {
		m := &mealsv1.StaffMeal{}
		var day time.Time
		var guest, staff, menu, site string
		if err := row.Scan(&m.StaffMealId, &day, &guest, &staff, &menu, &site, &m.AmountRappen, &m.CostCentre, &m.Cancelled); err != nil {
			return nil, err
		}
		m.Day, m.Name, m.Guest, m.Menu, m.SiteId = wireDay(day), cmp.Or(guest, staff), guest != "", wireMenu(menu), r.place(site)
		if !m.Guest {
			m.Payer = staff
		}
		return m, nil
	})
}

// mine are the caller's bookings from today on that are not cancelled.
func mine(ctx context.Context, db querier, r rules, p session.Principal, today time.Time) ([]*mealsv1.StaffMeal, error) {
	return staffMeals(ctx, db, r, `m.user_id = $1::uuid AND m.meal_date >= $2 AND m.cancelled_at IS NULL`, p.UserID, today)
}

// GetMyStaffMeals returns the caller's bookings and what the form needs.
func (s StaffMealService) GetMyStaffMeals(ctx context.Context, _ *mealsv1.GetMyStaffMealsRequest) (*mealsv1.GetMyStaffMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &mealsv1.GetMyStaffMealsResponse{}
	err = s.read(ctx, "reading the own staff meals", func(tx pgx.Tx, now time.Time) error {
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Rules, out.StaffPriceRappen = r.wire(now), r.staffPrice(r.openDay(now))
		if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&out.Name); err != nil {
			return err
		}
		out.Meals, err = mine(ctx, tx, r, p, dayOf(now))
		return err
	})
	return out, err
}

// lockStaff makes the bookings of one person wait for each other, after the settings and before nothing else.
func lockStaff(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('meals-staff:' || $1))`, userID)
	return err
}

// announceStaff tells the person, the office and finance that the staff meals changed, and the kitchen the day.
func announceStaff(ctx context.Context, tx pgx.Tx, now time.Time, userID string, day time.Time) error {
	if err := events.Append(ctx, tx, now, events.New{Scopes: []string{events.UserScope(userID), events.ScopeOffice, events.ScopeFinance}, Type: EventStaff,
		EntityID: userID, RowVersion: now.UnixMicro()}); err != nil {
		return err
	}
	return announceKitchen(ctx, tx, now, day, day)
}

// BookStaffMeals books a meal for the caller, a guest or both.
func (s StaffMealService) BookStaffMeals(ctx context.Context, req *mealsv1.BookStaffMealsRequest) (*mealsv1.BookStaffMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	day, ok := parseDay(req.GetDay())
	if !ok {
		return nil, invalid("day")
	}
	guest := strings.TrimSpace(req.GetGuest())
	own, eats := menuName(req.GetOwnMenu())
	theirs, brings := menuName(req.GetGuestMenu())
	switch {
	case !eats && req.GetOwnMenu() != 0, !brings && req.GetGuestMenu() != 0:
		return nil, invalid("menu")
	case !eats && !brings:
		return nil, invalid("nobody")
	case brings && (guest == "" || utf8.RuneCountInString(guest) > maxGuest):
		return nil, invalid("guest")
	}
	out := &mealsv1.BookStaffMealsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "BookStaffMeals", out, func(tx pgx.Tx, now time.Time) error {
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		calendar, err := readCalendar(ctx, tx)
		if err != nil {
			return err
		}
		site := r.place(req.GetSiteId())
		if _, known := r.site(site); !known {
			return invalid("site_id")
		}
		switch {
		case day.Before(dayOf(now)):
			return refused("day_past")
		case r.closed(day, now):
			return refused("after_cutoff")
		case !EveryWeekday.Has(day) || !calendar.SchoolDay(day):
			return refused("no_lunch_day")
		case !r.served(site, day).Has(day):
			return refused("weekday_not_served")
		}
		if err := lockStaff(ctx, tx, p.UserID); err != nil {
			return err
		}
		if eats {
			var booked bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM staff_meals WHERE user_id = $1::uuid AND meal_date = $2 AND kind = 'STAFF' AND cancelled_at IS NULL)`, p.UserID, day).Scan(&booked); err != nil {
				return err
			}
			if booked {
				return refused("already_booked")
			}
			if err := s.book(ctx, tx, now, p, r, staffBooking{day: day, menu: own, site: site}); err != nil {
				return err
			}
		}
		if brings {
			if err := s.book(ctx, tx, now, p, r, staffBooking{day: day, menu: theirs, site: site, guest: guest}); err != nil {
				return err
			}
		}
		if err := s.enqueue(ctx, tx, now); err != nil {
			return err
		}
		if err := announceStaff(ctx, tx, now, p.UserID, day); err != nil {
			return err
		}
		out.Meals, err = mine(ctx, tx, r, p, dayOf(now))
		return err
	}, func(tx pgx.Tx, now, _ time.Time) error {
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Meals, err = mine(ctx, tx, r, p, dayOf(now))
		return err
	})

	if err != nil {
		return nil, err
	}
	return out, nil
}

// staffBooking is one meal to book; guest is "" for the caller's own.
type staffBooking struct {
	day               time.Time
	menu, site, guest string
}

func (s StaffMealService) book(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r rules, b staffBooking) error {
	kind := "STAFF"
	l := line{Kind: LineStaff, Period: Span{b.day, b.day}, Service: Span{b.day, b.day}, Quantity: 1, Unit: r.staffPrice(b.day), Amount: r.staffPrice(b.day), Site: b.site}
	n := newLine{debtor: p.UserID, actor: p.UserID, text: i18n.T(i18n.DeCH, i18n.MealBillStaff, nil)}
	if b.guest != "" {
		kind, l.Kind, l.Unit, l.Amount = "GUEST", LineGuest, r.price(b.day), r.price(b.day)
		n.debtor, n.costCentre, n.text = "", r.CostCentre, i18n.T(i18n.DeCH, i18n.MealBillGuest, nil)
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO staff_meals (kind, user_id, guest_name, meal_date, menu, site_id, created_at)
		VALUES ($1, $2::uuid, NULLIF($3, ''), $4, $5, NULLIF($6, '')::uuid, $7) RETURNING staff_meal_id::text`,
		kind, p.UserID, b.guest, b.day, b.menu, b.site, now).Scan(&l.SourceID); err != nil {
		return err
	}
	n.line, n.calc = l, calculation(l)
	_, err := insertLine(ctx, tx, now, n)
	return err
}

// dropStaffMeal removes a booking with its line; a line that was exported or invoiced stays and gets its credit.
func dropStaffMeal(ctx context.Context, tx pgx.Tx, now time.Time, id, actor string) error {
	var lineID string
	err := tx.QueryRow(ctx, `SELECT line_id::text FROM billable_lines WHERE source_id = $1::uuid AND kind IN ($2, $3)`, id, LineStaff, LineGuest).Scan(&lineID)
	if err == nil {
		err = dropLine(ctx, tx, now, lineID, actor)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM staff_meals WHERE staff_meal_id = $1::uuid`, id)
	return err
}

// CancelStaffMeal cancels one of the caller's bookings.
func (s StaffMealService) CancelStaffMeal(ctx context.Context, req *mealsv1.CancelStaffMealRequest) (*mealsv1.CancelStaffMealResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStaffMealId()) {
		return nil, invalid("staff_meal_id")
	}
	out := &mealsv1.CancelStaffMealResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CancelStaffMeal", out, func(tx pgx.Tx, now time.Time) error {
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		if err := lockStaff(ctx, tx, p.UserID); err != nil {
			return err
		}
		var day time.Time
		var owner string
		err = tx.QueryRow(ctx, `
			SELECT meal_date, user_id::text FROM staff_meals WHERE staff_meal_id = $1::uuid AND cancelled_at IS NULL FOR UPDATE`, req.GetStaffMealId()).Scan(&day, &owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "staff_meal")
		}
		if err != nil {
			return err
		}
		switch {
		case owner != p.UserID:
			return status.Error(codes.PermissionDenied, "staff_meal")
		case day.Before(dayOf(now)):
			return refused("day_past")
		case r.closed(day, now):
			_, err = tx.Exec(ctx, `UPDATE staff_meals SET cancelled_at = $2, row_version = row_version + 1 WHERE staff_meal_id = $1::uuid`, req.GetStaffMealId(), now)
		default:
			err = dropStaffMeal(ctx, tx, now, req.GetStaffMealId(), p.UserID)
		}
		if err != nil {
			return err
		}
		if err := announceStaff(ctx, tx, now, p.UserID, day); err != nil {
			return err
		}
		out.Meals, err = mine(ctx, tx, r, p, dayOf(now))
		return err
	}, func(tx pgx.Tx, now, _ time.Time) error {
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Meals, err = mine(ctx, tx, r, p, dayOf(now))
		return err
	})

	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetStaffMealOverview returns the billed staff and guest meals of a month.
func (s StaffMealService) GetStaffMealOverview(ctx context.Context, req *mealsv1.GetStaffMealOverviewRequest) (*mealsv1.GetStaffMealOverviewResponse, error) {
	var month time.Time
	if req.GetMonth() != nil {
		var ok bool
		if month, ok = parseDay(req.GetMonth()); !ok {
			return nil, invalid("month")
		}
	}
	out := &mealsv1.GetStaffMealOverviewResponse{}
	err := s.read(ctx, "reading the staff and guest meals", func(tx pgx.Tx, now time.Time) error {
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		if _, known := r.site(req.GetSiteId()); !known && req.GetSiteId() != "" {
			return invalid("site_id")
		}
		today := dayOf(now)
		if month.IsZero() {
			month = today
		}
		month = date(month.Year(), month.Month(), 1)
		out.Month = wireDay(month)
		for _, x := range r.Sites {
			out.Sites = append(out.Sites, x.wire())
		}
		if out.Meals, err = staffMeals(ctx, tx, r, `m.meal_date BETWEEN $1 AND $2`, month, month.AddDate(0, 1, -1)); err != nil {
			return err
		}
		if req.GetSiteId() != "" {
			out.Meals = slices.DeleteFunc(out.Meals, func(m *mealsv1.StaffMeal) bool { return m.SiteId != req.GetSiteId() })
		}
		rows, err := tx.Query(ctx, `
			SELECT m FROM (SELECT date_trunc('month', meal_date::timestamp)::date AS m FROM staff_meals UNION SELECT $1::date UNION SELECT $2::date) x ORDER BY m DESC`,
			date(today.Year(), today.Month(), 1), month)
		if err != nil {
			return err
		}
		months, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
		for _, m := range months {
			out.Months = append(out.Months, wireDay(m))
		}
		return err
	})
	return out, err
}

// settleStaff removes the coming staff and guest meals on days that have no lunch any more, with their lines (the job of the night).
func (s *Service) settleStaff(ctx context.Context, tx pgx.Tx, now time.Time, r rules) error {
	calendar, err := readCalendar(ctx, tx)
	if err != nil {
		return err
	}
	type booking struct {
		ID, User, Site string
		Day            time.Time
	}
	rows, err := tx.Query(ctx, `
		SELECT staff_meal_id::text, user_id::text, coalesce(site_id::text, ''), meal_date FROM staff_meals
		WHERE meal_date >= $1 AND cancelled_at IS NULL ORDER BY user_id, meal_date, staff_meal_id FOR UPDATE`, dayOf(now))
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[booking])
	if err != nil {
		return err
	}
	for _, b := range list {
		if r.serves(calendar, r.place(b.Site), b.Day) {
			continue
		}
		if err := dropStaffMeal(ctx, tx, now, b.ID, ""); err != nil {
			return err
		}
		if err := announceStaff(ctx, tx, now, b.User, b.Day); err != nil {
			return err
		}
	}
	return nil
}
