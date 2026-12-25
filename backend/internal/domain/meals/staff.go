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

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/session"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The meals of the staff and their guests (slice 3A.4; REQ-CUST-OPS-014; UJ-03.S9, E17). A staff meal is billed to the staff member at the staff price, by
// the ledger that bills her weekly lunch too (weekly.go); a guest meal is a line on the school's cost centre at the price of a single meal, which nobody pays.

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

// staffMeals reads bookings with what is billed for them: the conditions are SQL on m (staff_meals) and take args from $1. A day taken out of a weekly
// lunch is none.
func staffMeals(ctx context.Context, db querier, r rules, where string, args ...any) ([]*mealsv1.StaffMeal, error) {
	rows, err := db.Query(ctx, `
		SELECT m.staff_meal_id::text, m.meal_date, coalesce(m.guest_name, ''), coalesce(u.first_name, p.first_name) || ' ' || coalesce(u.last_name, p.last_name), m.menu,
		       coalesce(m.site_id::text, ''), coalesce(l.amount, 0), coalesce(l.cost_centre, ''), m.cancelled_at IS NOT NULL
		FROM staff_meals m LEFT JOIN users u USING (user_id) LEFT JOIN staff_members p ON p.member_id = m.member_id
		LEFT JOIN LATERAL (SELECT sum(b.amount_rappen)::bigint AS amount, max(b.cost_centre) AS cost_centre FROM billable_lines b
		    WHERE CASE WHEN m.kind = 'GUEST' THEN b.source_id = m.staff_meal_id AND b.kind LIKE 'meals.%'
		               ELSE b.account_key = 'DAY:' || to_char(m.meal_date, 'YYYY-MM-DD') AND b.kind LIKE 'meals.%' AND b.student_id IS NULL
		                    AND (b.debtor_user_id = m.user_id OR b.source_id = m.member_id) END) l ON true
		WHERE NOT m.weekly AND `+where+` ORDER BY m.meal_date, m.kind DESC, coalesce(u.last_name, p.last_name), coalesce(u.first_name, p.first_name), m.staff_meal_id`, args...)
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
		if !m.Guest && m.CostCentre == "" {
			m.Payer = staff
		}
		return m, nil
	})
}

// mine are the bookings of a person from today on that are not cancelled.
func mine(ctx context.Context, db querier, r rules, personID string, now time.Time) ([]*mealsv1.StaffMeal, error) {
	list, err := staffMeals(ctx, db, r, `$1::uuid IN (m.user_id, m.member_id) AND m.meal_date >= $2 AND m.cancelled_at IS NULL`, personID, dayOf(now))
	for _, m := range list {
		day, _ := parseDay(m.Day)
		m.Open = !r.closed(day, now)
	}
	return list, err
}

// GetMyStaffMeals returns the bookings and the weekly lunch of the caller, or for the office of another person, and what the form needs.
func (s StaffMealService) GetMyStaffMeals(ctx context.Context, req *mealsv1.GetMyStaffMealsRequest) (*mealsv1.GetMyStaffMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &mealsv1.GetMyStaffMealsResponse{}
	err = s.read(ctx, "reading the own staff meals", func(tx pgx.Tx, now time.Time) error {
		who, err := whose(ctx, tx, p, req.GetPersonId(), now)
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		st, err := readAdult(ctx, tx, who, r, dayOf(now))
		if err != nil {
			return err
		}
		out.Rules, out.Name, out.WithoutLogin = r.wire(now), who.First+" "+who.Last, !who.Login()
		out.StaffPriceRappen, _ = st.single(r.openDay(now))
		out.GuestPriceRappen, _ = (&state{rules: r}).single(r.openDay(now))
		out.Subscriptions, out.Days, out.MayWeekdays = wireWeekly(st.subscriptions, st.today), st.weeklyDays(now), keeps(p) || !r.ByOffice
		out.SingleMeals = st.singles(st.today)
		out.Meals, err = mine(ctx, tx, r, who.ID, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// lockStaff makes the changes of one person's lunch wait for each other, after the settings and before nothing else. The row of somebody without a login
// is held first, as an absence in the staff plan holds it.
func lockStaff(ctx context.Context, tx pgx.Tx, personID string) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM staff_members WHERE member_id = $1::uuid FOR KEY SHARE`, personID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('meals-staff:' || $1))`, personID)
	return err
}

// announceStaff tells the person, the office and finance that the staff meals changed, and the kitchen the days from first to last (last zero: every later
// day).
func announceStaff(ctx context.Context, tx pgx.Tx, now time.Time, who onsite.Person, first, last time.Time) error {
	scopes := []string{events.ScopeOffice, events.ScopeFinance}
	if who.Login() {
		scopes = append(scopes, events.UserScope(who.ID))
	}
	if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventStaff, EntityID: who.ID, RowVersion: now.UnixMicro()}); err != nil {
		return err
	}
	return announceKitchen(ctx, tx, now, first, last)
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
	if brings && req.GetPersonId() != "" && req.GetPersonId() != p.UserID {
		return nil, invalid("guest") // everybody brings her own guest
	}
	out := &mealsv1.BookStaffMealsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "BookStaffMeals", out, func(tx pgx.Tx, now time.Time) error {
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		who, err := whose(ctx, tx, p, req.GetPersonId(), now)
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
		case r.closed(day, now) && who.ID == p.UserID:
			return refused("after_cutoff")
		case !EveryWeekday.Has(day) || !calendar.SchoolDay(day):
			return refused("no_lunch_day")
		case !r.served(site, day).Has(day):
			return refused("weekday_not_served")
		}
		if err := lockStaff(ctx, tx, who.ID); err != nil {
			return err
		}
		// After her last day nobody eats here on her account, neither she nor a guest of hers.
		if there, err := worksOn(ctx, tx, who.ID, day); err != nil || !there {
			return cmp.Or(err, refused("no_lunch_day"))
		}
		if eats {
			st, err := readAdult(ctx, tx, who, r, dayOf(now))
			if err != nil {
				return err
			}
			o := st.overrides[iso(day)]
			_, weekly := st.on(day)
			switch {
			case st.adult.away[iso(day)]:
				return refused("away")
			case weekly && o.HandAt != nil && !o.Extra:
				// The day of her weekly lunch is hers again.
				if _, err := tx.Exec(ctx, `DELETE FROM staff_meals WHERE staff_meal_id = $1::uuid`, o.ID); err != nil {
					return err
				}
			case weekly, o.Extra && o.HandAt == nil:
				return refused("already_booked")
			default:
				if err := bookOwn(ctx, tx, now, who, staffBooking{day: day, menu: own, site: site}); err != nil {
					return err
				}
			}
			if _, err := settleAdult(ctx, tx, now, who, r, p.UserID); err != nil {
				return err
			}
			if err := tellDay(ctx, tx, now, p, who, day, dayChange{audit.MealDayAdded, KindOwnAdded, "meal"}); err != nil {
				return err
			}
		}
		if brings {
			if err := s.bookGuest(ctx, tx, now, p, r, staffBooking{day: day, menu: theirs, site: site, guest: guest}); err != nil {
				return err
			}
		}
		if err := s.enqueue(ctx, tx, now); err != nil {
			return err
		}
		if err := announceStaff(ctx, tx, now, who, day, day); err != nil {
			return err
		}
		out.Meals, err = mine(ctx, tx, r, who.ID, now)
		return err
	}, func(tx pgx.Tx, now, _ time.Time) error {
		who, err := whose(ctx, tx, p, req.GetPersonId(), now)
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Meals, err = mine(ctx, tx, r, who.ID, now)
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

// bookOwn writes a single meal of a person; its line follows from it (settleAdult).
func bookOwn(ctx context.Context, tx pgx.Tx, now time.Time, who onsite.Person, b staffBooking) error {
	column := "user_id"
	if !who.Login() {
		column = "member_id"
	}
	_, err := tx.Exec(ctx, `INSERT INTO staff_meals (kind, `+column+`, meal_date, menu, site_id, created_at) VALUES ('STAFF', $1::uuid, $2, $3, NULLIF($4, '')::uuid, $5)`,
		who.ID, b.day, b.menu, b.site, now)
	return err
}

// bookGuest writes the meal of a guest and its line on the cost centre; there is none where nobody bills it.
func (s StaffMealService) bookGuest(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r rules, b staffBooking) error {
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO staff_meals (kind, user_id, guest_name, meal_date, menu, site_id, created_at)
		VALUES ('GUEST', $1::uuid, $2, $3, $4, NULLIF($5, '')::uuid, $6) RETURNING staff_meal_id::text`, p.UserID, b.guest, b.day, b.menu, b.site, now).Scan(&id); err != nil {
		return err
	}
	_, err := settleGuest(ctx, tx, now, r, id, b, p.UserID)
	return err
}

// settleGuest brings the line of a guest meal to what a single meal costs on its day, and reports whether it changed. A line that was exported or invoiced
// stays and gets its credit.
func settleGuest(ctx context.Context, tx pgx.Tx, now time.Time, r rules, id string, b staffBooking, actor string) (bool, error) {
	unit, billed := (&state{rules: r}).single(b.day)
	open, had, err := guestLine(ctx, tx, id)
	if err != nil || billed == (open != "") && unit == had {
		return false, err
	}
	if err := dropLine(ctx, tx, now, open, actor); err != nil {
		return false, err
	}
	if !billed {
		return true, nil
	}
	l := line{Kind: LineGuest, SourceID: id, Period: Span{b.day, b.day}, Service: Span{b.day, b.day}, Quantity: 1, Unit: unit, Amount: unit, Site: b.site}
	_, err = insertLine(ctx, tx, now, newLine{line: l, costCentre: r.CostCentre, actor: actor, text: i18n.T(i18n.DeCH, i18n.MealBillGuest, nil), calc: calculation(l)})
	return true, err
}

// guestLine is the line that bills a guest meal and what it bills; "" when there is none, or when a credit took it back.
func guestLine(ctx context.Context, tx pgx.Tx, id string) (lineID string, unit int64, err error) {
	rows, err := tx.Query(ctx, `SELECT line_id::text, kind, unit_rappen FROM billable_lines WHERE source_id = $1::uuid ORDER BY line_id FOR UPDATE`, id)
	if err != nil {
		return "", 0, err
	}
	var line, kind string
	var amount int64
	_, err = pgx.ForEachRow(rows, []any{&line, &kind, &amount}, func() error {
		// One bills it at a time: a credit always takes back the one before.
		if lineID, unit = "", 0; kind == LineGuest {
			lineID, unit = line, amount
		}
		return nil
	})
	return lineID, unit, err
}

// dropStaffMeal removes a booking, and of a guest its line; a line that was exported or invoiced stays and gets its credit. The lines of the staff follow
// with settleAdult.
func dropStaffMeal(ctx context.Context, tx pgx.Tx, now time.Time, id, actor string) error {
	lineID, _, err := guestLine(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := dropLine(ctx, tx, now, lineID, actor); err != nil {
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
	day, weekly := parseDay(req.GetDay())
	switch {
	case req.GetStaffMealId() == "" && !weekly:
		return nil, invalid("day")
	case req.GetStaffMealId() != "" && !isUUID(req.GetStaffMealId()):
		return nil, invalid("staff_meal_id")
	}
	weekly = req.GetStaffMealId() == ""
	out := &mealsv1.CancelStaffMealResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CancelStaffMeal", out, func(tx pgx.Tx, now time.Time) error {
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		who, err := whose(ctx, tx, p, req.GetPersonId(), now)
		if err != nil {
			return err
		}
		if err := lockStaff(ctx, tx, who.ID); err != nil {
			return err
		}
		told := false // she knows already: the day is cancelled
		guest := false
		if weekly {
			st, err := readAdult(ctx, tx, who, r, dayOf(now))
			if err != nil {
				return err
			}
			if st.overrides[iso(day)].HandAt != nil {
				told = true
			}
			if err := s.takeOut(ctx, tx, now, st, day); err != nil {
				return err
			}
		} else {
			var owner, kind string
			err = tx.QueryRow(ctx, `
				SELECT meal_date, coalesce(user_id, member_id)::text, kind FROM staff_meals WHERE staff_meal_id = $1::uuid AND cancelled_at IS NULL FOR UPDATE`, req.GetStaffMealId()).Scan(&day, &owner, &kind)
			if errors.Is(err, pgx.ErrNoRows) {
				return status.Error(codes.NotFound, "staff_meal")
			}
			if err != nil {
				return err
			}
			guest = kind == "GUEST"
			switch {
			case owner != who.ID:
				return status.Error(codes.PermissionDenied, "staff_meal")
			case day.Before(dayOf(now)):
				return refused("day_past")
			case r.closed(day, now):
				_, err = tx.Exec(ctx, `UPDATE staff_meals SET cancelled_at = $2, cancelled_late = true, row_version = row_version + 1 WHERE staff_meal_id = $1::uuid`, req.GetStaffMealId(), now)
			default:
				err = dropStaffMeal(ctx, tx, now, req.GetStaffMealId(), p.UserID)
			}
			if err != nil {
				return err
			}
		}
		if _, err := settleAdult(ctx, tx, now, who, r, p.UserID); err != nil {
			return err
		}
		if !told {
			if err := tellDay(ctx, tx, now, p, who, day, cancelledDay(guest)); err != nil {
				return err
			}
		}
		if err := announceStaff(ctx, tx, now, who, day, day); err != nil {
			return err
		}
		out.Meals, err = mine(ctx, tx, r, who.ID, now)
		return err
	}, func(tx pgx.Tx, now, _ time.Time) error {
		who, err := whose(ctx, tx, p, req.GetPersonId(), now)
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Meals, err = mine(ctx, tx, r, who.ID, now)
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
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &mealsv1.GetStaffMealOverviewResponse{MayEnter: keeps(p)}
	err = s.read(ctx, "reading the staff and guest meals", func(tx pgx.Tx, now time.Time) error {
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
		out.Month, out.Billing = wireDay(month), wireMode(r.mode(month).Name)
		if out.People, err = adults(ctx, tx, r, now, month); err != nil {
			return err
		}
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

// worksOn reports whether somebody belongs to the staff on a day.
func worksOn(ctx context.Context, db querier, personID string, day time.Time) (bool, error) {
	list, err := onsite.WorkersOn(ctx, db, day)
	return slices.ContainsFunc(list, func(w onsite.Person) bool { return w.ID == personID }), err
}

// settleBookings brings the coming single meals of a person whose lunch is locked, and those of her guests, to the settings as they are now, and reports
// whether something changed: one on a day without lunch or after her last day goes with its line, also that of a guest, and a guest costs what a single meal costs on the day. The
// lines of her own meals follow with settleAdult.
func settleBookings(ctx context.Context, tx pgx.Tx, now time.Time, who onsite.Person, r rules, calendar Calendar) (bool, error) {
	type booking struct {
		ID, Kind, Site string
		Day            time.Time
	}
	rows, err := tx.Query(ctx, `
		SELECT staff_meal_id::text, kind, coalesce(site_id::text, ''), meal_date FROM staff_meals
		WHERE `+ofPerson+` AND meal_date >= $2 AND cancelled_at IS NULL ORDER BY meal_date, staff_meal_id FOR UPDATE`, who.ID, dayOf(now))
	if err != nil {
		return false, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[booking])
	if err != nil {
		return false, err
	}
	moved := false
	for _, b := range list {
		stays := r.serves(calendar, r.place(b.Site), b.Day)
		if stays {
			if stays, err = worksOn(ctx, tx, who.ID, b.Day); err != nil {
				return false, err
			}
		}
		changed := !stays
		switch {
		case !stays:
			err = dropStaffMeal(ctx, tx, now, b.ID, "")
		case b.Kind == "GUEST":
			changed, err = settleGuest(ctx, tx, now, r, b.ID, staffBooking{day: b.Day, site: b.Site}, "")
		}
		if err != nil {
			return false, err
		}
		moved = moved || changed
	}
	return moved, nil
}
