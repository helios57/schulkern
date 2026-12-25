package meals

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/session"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The weekly lunch of the staff (REQ-CUST-OPS-014, slice 7B.6; UJ-03.S90): weekdays, menu and site from a day on, like the week in the staff plan. The
// facts are the subscriptions, the single days (staff_meals) and the absences in the staff plan; what is billed follows from them in the ledger of the
// pupils, with the staff amounts, except that a day cancelled before the cutoff or away in the staff plan is not billed per meal. Somebody of the staff
// plan without a login has no account that could be billed: her lunch goes to the cost centre of the guest meals.

// weeklyAhead is how many days of the weekly lunch the own page shows.
const weeklyAhead = 28

// adult is whose lunch a state is when it is no pupil's.
type adult struct {
	onsite.Person
	costCentre string
	away       map[string]bool // by day
}

// errPerson refuses the lunch of somebody else.
var errPerson = status.Error(codes.PermissionDenied, "person")

// keeps reports whether the caller keeps the lunch of every adult.
func keeps(p session.Principal) bool { return authz.Allow(subject(p), authz.ActionStaffMealsKeep) }

// whose finds the person a request is about: the caller, or for the office anybody of the staff.
func whose(ctx context.Context, db querier, p session.Principal, id string, now time.Time) (onsite.Person, error) {
	if id == "" {
		id = p.UserID
	}
	if !isUUID(id) {
		return onsite.Person{}, invalid("person_id")
	}
	if id != p.UserID && !keeps(p) {
		return onsite.Person{}, errPerson
	}
	list, err := onsite.Workers(ctx, db, now)
	if err != nil {
		return onsite.Person{}, err
	}
	i := slices.IndexFunc(list, func(w onsite.Person) bool { return w.ID == id })
	if i < 0 {
		return onsite.Person{}, status.Error(codes.NotFound, "person")
	}
	return list[i], nil
}

// ofPerson is the condition that names a person in staff_subscriptions and staff_meals, whose ID is $1.
const ofPerson = `$1::uuid IN (user_id, member_id)`

func readWeekly(ctx context.Context, db querier, where string, args ...any) ([]subscription, error) {
	rows, err := db.Query(ctx, `
		SELECT subscription_id::text, coalesce(user_id, member_id)::text, weekdays, menu, '`+PeriodMonth+`', first_day, last_day, coalesce(site_id::text, ''), 0::bigint, '', false, true, NULL::date
		FROM staff_subscriptions WHERE `+where+` ORDER BY coalesce(user_id, member_id), first_day`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[subscription])
}

// readAdult reads the lunch of an adult as a state of the ledger. She is at the school until her last day; a planned exit ends the lunch with the
// nightly run after it.
func readAdult(ctx context.Context, db querier, who onsite.Person, r rules, today time.Time) (*state, error) {
	st := &state{id: who.ID, firstName: who.First, lastName: who.Last, overrides: map[string]override{}, today: today, rules: r,
		adult: &adult{Person: who, costCentre: r.CostCentre, away: map[string]bool{}}}
	var err error
	if st.calendar, err = readCalendar(ctx, db); err != nil {
		return nil, err
	}
	st.served = r.served
	last := date(9999, time.December, 31)
	if !who.LastDay.IsZero() {
		last = who.LastDay
	}
	st.enrolled = []Span{{time.Time{}, last}}
	if st.subscriptions, err = readWeekly(ctx, db, ofPerson, who.ID); err != nil {
		return nil, err
	}
	for i := range st.subscriptions {
		st.subscriptions[i].Site = r.place(st.subscriptions[i].Site)
	}
	rows, err := db.Query(ctx, `
		SELECT staff_meal_id::text, meal_date, cancelled_at, cancelled_late, weekly, menu, coalesce(site_id::text, '') FROM staff_meals
		WHERE `+ofPerson+` AND kind = 'STAFF' ORDER BY meal_date, cancelled_at NULLS LAST`, who.ID)
	if err != nil {
		return nil, err
	}
	var o override
	var weekly bool
	if _, err := pgx.ForEachRow(rows, []any{&o.ID, &o.Day, &o.HandAt, &o.HandLate, &weekly, &o.Menu, &o.Site}, func() error {
		o.Extra, o.Site = !weekly, r.place(o.Site)
		if o.HandAt == nil {
			o.HandLate = false
		}
		st.overrides[iso(o.Day)] = o
		return nil
	}); err != nil {
		return nil, err
	}
	first, until := today, today
	for _, y := range st.calendar.Years {
		first, until = earlier(first, y.From), later(until, y.To)
	}
	away, err := onsite.AwayAtNoon(ctx, db, first, until, who.ID)
	if err != nil {
		return nil, err
	}
	for d := range away[who.ID] {
		st.adult.away[iso(d)] = true
	}
	st.lines, err = readAdultLines(ctx, db, who, "")
	return st, err
}

// readAdultLines are the lines of an adult: those she pays, or without a login those of the cost centre that name her.
func readAdultLines(ctx context.Context, db querier, who onsite.Person, lock string) ([]line, error) {
	where := `debtor_user_id = $1::uuid AND kind LIKE 'meals.%'`
	if !who.Login() {
		where = `cost_centre IS NOT NULL AND source_id = $1::uuid AND kind LIKE 'meals.%'`
	}
	rows, err := db.Query(ctx, `SELECT `+lineColumns+` FROM billable_lines WHERE `+where+` ORDER BY line_id`+lock, who.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanLine)
}

// free reports whether a day of the lunch of an adult is not billed: away in the staff plan, or cancelled before the cutoff.
func (st *state) free(d time.Time) bool {
	o := st.overrides[iso(d)]
	return st.adult.away[iso(d)] || o.HandAt != nil && !o.HandLate
}

// settleAdult brings the lines of an adult whose lunch is locked to the facts, and reports whether one changed.
func settleAdult(ctx context.Context, tx pgx.Tx, now time.Time, who onsite.Person, r rules, actor string) (bool, error) {
	st, err := readAdult(ctx, tx, who, r, dayOf(now))
	if err != nil {
		return false, err
	}
	if st.lines, err = readAdultLines(ctx, tx, who, " FOR UPDATE"); err != nil {
		return false, err
	}
	return st.settle(ctx, tx, now, actor, time.Time{})
}

// weeklyDays are the coming days of the weekly lunch, also those without lunch, because she cancelled or is away.
func (st *state) weeklyDays(now time.Time) (out []*mealsv1.StaffMeal) {
	for d := st.today; d.Before(st.today.AddDate(0, 0, weeklyAhead)); d = d.AddDate(0, 0, 1) {
		s, ok := st.on(d)
		if !ok {
			continue
		}
		m := &mealsv1.StaffMeal{Day: wireDay(d), Name: st.firstName + " " + st.lastName, Menu: wireMenu(s.Menu), SiteId: s.Site, Weekly: true, Away: st.adult.away[iso(d)],
			Cancelled: st.overrides[iso(d)].HandAt != nil, Open: !st.rules.closed(d, now)}
		if st.rules.mode(d).Name == modePerMeal {
			m.AmountRappen = st.price(d)
		}
		out = append(out, m)
	}
	return out
}

func wireWeekly(list []subscription, today time.Time) (out []*mealsv1.StaffSubscription) {
	for _, s := range list {
		if s.Last != nil && s.Last.Before(today) {
			continue
		}
		w := &mealsv1.StaffSubscription{SubscriptionId: s.ID, Weekdays: s.Weekdays.List(), Menu: wireMenu(s.Menu), SiteId: s.Site, FirstDay: wireDay(s.First)}
		if s.Last != nil {
			w.LastDay = wireDay(*s.Last)
		}
		out = append(out, w)
	}
	return out
}

// SaveStaffSubscription enters the weekly lunch of a person from a day on.
func (s StaffMealService) SaveStaffSubscription(ctx context.Context, req *mealsv1.SaveStaffSubscriptionRequest) (*mealsv1.SaveStaffSubscriptionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	first, ok := parseDay(req.GetFirstDay())
	if !ok {
		return nil, invalid("first_day")
	}
	next := subscription{First: first}
	if len(req.GetWeekdays()) > 0 {
		if next.Weekdays, ok = ParseWeekdays(req.GetWeekdays()); !ok {
			return nil, invalid("weekdays")
		}
		if next.Menu, ok = menuName(req.GetMenu()); !ok {
			return nil, invalid("menu")
		}
	}
	out := &mealsv1.SaveStaffSubscriptionResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveStaffSubscription", out, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		who, err := whose(ctx, tx, p, req.GetPersonId(), now)
		if err != nil {
			return err
		}
		next.Site = r.place(req.GetSiteId())
		if _, known := r.site(next.Site); !known {
			return invalid("site_id")
		}
		switch {
		case !keeps(p) && r.ByOffice:
			return refused("weekdays_office")
		case first.Before(today), !keeps(p) && r.closed(first, now):
			return refused("first_day_past")
		case next.Weekdays&^r.served(next.Site, first) != 0:
			return refused("weekday_not_served")
		}
		if next.Weekdays != 0 {
			if there, err := worksOn(ctx, tx, who.ID, first); err != nil || !there {
				return cmp.Or(err, refused("no_lunch_day"))
			}
		}
		if err := lockStaff(ctx, tx, who.ID); err != nil {
			return err
		}
		st, err := readAdult(ctx, tx, who, r, today)
		if err != nil {
			return err
		}
		var seen []string
		for _, x := range st.coming(today) {
			seen = append(seen, x.ID)
		}
		asked := slices.Clone(req.GetSeenSubscriptionIds())
		slices.Sort(seen)
		slices.Sort(asked)
		if !slices.Equal(seen, asked) {
			return status.Error(codes.Aborted, "stale")
		}
		var was Weekdays
		for _, x := range st.subscriptions {
			if x.Last != nil && x.Last.Before(first) {
				continue
			}
			if x.span(first).Holds(first) {
				was = x.Weekdays
			}
			if last := first.AddDate(0, 0, -1); last.Before(x.First) {
				_, err = tx.Exec(ctx, `DELETE FROM staff_subscriptions WHERE subscription_id = $1::uuid`, x.ID)
			} else {
				_, err = tx.Exec(ctx, `UPDATE staff_subscriptions SET last_day = $2 WHERE subscription_id = $1::uuid`, x.ID, last)
			}
			if err != nil {
				return err
			}
		}
		if next.Weekdays != 0 {
			column := "user_id"
			if !who.Login() {
				column = "member_id"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO staff_subscriptions (`+column+`, weekdays, menu, site_id, first_day, created_by, created_at) VALUES ($1::uuid, $2, $3, NULLIF($4, '')::uuid, $5, $6::uuid, $7)`,
				who.ID, int16(next.Weekdays), next.Menu, next.Site, first, p.UserID, now); err != nil {
				return err
			}
		}
		if err := s.tidyWeekly(ctx, tx, who, r, first, next); err != nil {
			return err
		}
		if _, err := settleAdult(ctx, tx, now, who, r, p.UserID); err != nil {
			return err
		}
		if err := s.enqueue(ctx, tx, now); err != nil {
			return err
		}
		if who.ID != p.UserID {
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.StaffLunchSaved, SubjectKind: audit.KindStaff, SubjectID: who.ID,
				Field: "meals", Before: weekdayList(was), After: "days=" + weekdayList(next.Weekdays) + "; from=" + iso(first)}); err != nil {
				return err
			}
			if err := tellAdult(ctx, tx, now, p.UserID, who, was, next); err != nil {
				return err
			}
		}
		if err := announceStaff(ctx, tx, now, who, first, time.Time{}); err != nil {
			return err
		}
		out.Subscriptions, err = weeklyOf(ctx, tx, who, r, today)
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
		out.Subscriptions, err = weeklyOf(ctx, tx, who, r, dayOf(now))
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func weeklyOf(ctx context.Context, db querier, who onsite.Person, r rules, today time.Time) ([]*mealsv1.StaffSubscription, error) {
	list, err := readWeekly(ctx, db, ofPerson, who.ID)
	for i := range list {
		list[i].Site = r.place(list[i].Site)
	}
	return wireWeekly(list, today), err
}

// tidyWeekly brings the single days from a day on to the new weekly lunch: a single meal on one of its days becomes its meal, and a day taken out of a
// weekly lunch that does not have it any more is forgotten.
func (s StaffMealService) tidyWeekly(ctx context.Context, tx pgx.Tx, who onsite.Person, r rules, first time.Time, next subscription) error {
	st, err := readAdult(ctx, tx, who, r, first)
	if err != nil {
		return err
	}
	for _, o := range st.overrides {
		if o.Day.Before(first) || o.Extra != st.eats(next, o.Day) || (o.Extra && o.HandAt != nil) {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM staff_meals WHERE staff_meal_id = $1::uuid`, o.ID); err != nil {
			return err
		}
	}
	return nil
}

// tellAdult tells a member of the staff what the office entered: the weekdays before and after, and from when.
func tellAdult(ctx context.Context, tx pgx.Tx, now time.Time, actor string, who onsite.Person, was Weekdays, next subscription) error {
	if !who.Login() {
		return nil
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindWeekly, SubjectKind: notify.SubjectAccount, SubjectID: who.ID,
		Params: notify.Params{Before: weekdayList(was), After: weekdayList(next.Weekdays), Subject: iso(next.First)}}, who.ID); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// dayChange is what the office did for a member of the staff on a single day: the entry of the trail with its field, and the notice.
type dayChange struct {
	action      audit.Action
	kind, field string
}

// cancelledDay is a cancellation of her own meal or of that of a guest of hers.
func cancelledDay(guest bool) dayChange {
	if guest {
		return dayChange{audit.MealGuestCancelled, KindOwnGuestCancelled, "guest_meal"}
	}
	return dayChange{audit.MealDayCancelled, KindOwnCancelled, "meal"}
}

// tellDay tells a member of the staff the single day the office changed for her, and the audit trail; what she does herself is neither.
func tellDay(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, who onsite.Person, day time.Time, c dayChange) error {
	if who.ID == p.UserID {
		return nil
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: c.action, SubjectKind: audit.KindStaff, SubjectID: who.ID,
		Field: c.field, After: iso(day)}); err != nil || !who.Login() {
		return err
	}
	batch := notify.NewBatch(p.UserID, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: c.kind, SubjectKind: notify.SubjectAccount, SubjectID: who.ID, Params: notify.Params{After: iso(day)}}, who.ID); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// takeOut cancels a day of the weekly lunch of a person whose lunch is locked.
func (s StaffMealService) takeOut(ctx context.Context, tx pgx.Tx, now time.Time, st *state, day time.Time) error {
	sub, ok := st.on(day)
	o := st.overrides[iso(day)]
	switch {
	case day.Before(st.today):
		return refused("day_past")
	case !ok:
		return refused("no_meal")
	case o.HandAt != nil:
		return nil
	}
	column := "user_id"
	if !st.adult.Login() {
		column = "member_id"
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO staff_meals (kind, `+column+`, meal_date, menu, site_id, weekly, cancelled_at, cancelled_late, created_at)
		VALUES ('STAFF', $1::uuid, $2, $3, NULLIF($4, '')::uuid, true, $5, $6, $5)`, st.id, day, sub.Menu, sub.Site, now, st.rules.closed(day, now))
	return err
}

// StaffAway follows an absence in the staff plan that was entered, changed or taken away, in its transaction: the bill of the person and the kitchen. A
// visit that changes is only the kitchen's.
func (s *Service) StaffAway(ctx context.Context, tx pgx.Tx, now time.Time, m onsite.Moved) error {
	if m.PersonID != "" {
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		list, err := onsite.Workers(ctx, tx, now)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(list, func(w onsite.Person) bool { return w.ID == m.PersonID }); i >= 0 {
			if err := lockStaff(ctx, tx, m.PersonID); err != nil {
				return err
			}
			if _, err := settleAdult(ctx, tx, now, list[i], r, ""); err != nil {
				return err
			}
			return announceStaff(ctx, tx, now, list[i], m.First, m.Last)
		}
	}
	return announceKitchen(ctx, tx, now, m.First, m.Last)
}

// adultsToSettle are the people whose lunch the nightly run looks at: those with a weekly lunch, a coming single meal or guest, or a line of the running year.
func adultsToSettle(ctx context.Context, db querier, today time.Time) ([]onsite.Person, error) {
	calendar, err := readCalendar(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		WITH people AS (SELECT coalesce(user_id, member_id) AS id FROM staff_subscriptions WHERE last_day IS NULL OR last_day >= $1
		                UNION SELECT coalesce(user_id, member_id) FROM staff_meals WHERE meal_date >= $1
		                UNION SELECT coalesce(debtor_user_id, source_id) FROM billable_lines
		                      WHERE kind LIKE 'meals.%' AND service_to >= $1 AND (debtor_user_id IS NOT NULL OR source_id IN (SELECT member_id FROM staff_members)))
		SELECT id::text, coalesce(u.first_name, m.first_name), coalesce(u.last_name, m.last_name), m.last_day
		FROM people LEFT JOIN users u ON u.user_id = id LEFT JOIN staff_members m ON m.member_id = id ORDER BY id`, child{calendar: calendar}.floor(today))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (onsite.Person, error) {
		var w onsite.Person
		var last *time.Time
		err := row.Scan(&w.ID, &w.First, &w.Last, &last)
		if last != nil {
			w.LastDay = *last
		}
		return w, err
	})
}

// settlePerson is the nightly run for one adult, in a transaction of its own that holds her lunch before anything of it, like every command: the lunch of
// whoever has left ends with the day before, her single meals and guests follow the settings, and her lines the facts.
func (s *Service) settlePerson(ctx context.Context, tx pgx.Tx, now time.Time, who onsite.Person, r rules) error {
	if err := lockStaff(ctx, tx, who.ID); err != nil {
		return err
	}
	today := dayOf(now)
	calendar, err := readCalendar(ctx, tx)
	if err != nil {
		return err
	}
	workers, err := onsite.Workers(ctx, tx, now)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(workers, func(w onsite.Person) bool { return w.ID == who.ID }) {
		yesterday := today.AddDate(0, 0, -1)
		if _, err := tx.Exec(ctx, `DELETE FROM staff_subscriptions WHERE `+ofPerson+` AND first_day > $2`, who.ID, yesterday); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_subscriptions SET last_day = $2 WHERE `+ofPerson+` AND (last_day IS NULL OR last_day > $2)`, who.ID, yesterday); err != nil {
			return err
		}
	}
	moved, err := settleBookings(ctx, tx, now, who, r, calendar)
	if err != nil {
		return err
	}
	changed, err := settleAdult(ctx, tx, now, who, r, "")
	if err != nil || !changed && !moved {
		return err
	}
	return announceStaff(ctx, tx, now, who, today, time.Time{})
}

// weeklyEaters are the adults with a weekly lunch on the day who neither cancelled it nor are away.
func weeklyEaters(ctx context.Context, db querier, day time.Time) ([]guest, error) {
	rows, err := db.Query(ctx, `
		SELECT coalesce(u.first_name, m.first_name), coalesce(u.last_name, m.last_name), s.menu, coalesce(s.site_id::text, ''), coalesce(s.user_id, s.member_id)::text
		FROM staff_subscriptions s LEFT JOIN users u USING (user_id) LEFT JOIN staff_members m USING (member_id)
		WHERE s.first_day <= $1 AND (s.last_day IS NULL OR s.last_day >= $1) AND s.weekdays & $2 <> 0
		  AND NOT EXISTS (SELECT 1 FROM staff_meals x WHERE x.meal_date = $1 AND x.kind = 'STAFF' AND (x.weekly OR x.cancelled_at IS NULL) AND coalesce(x.user_id, x.member_id) = coalesce(s.user_id, s.member_id))`,
		day, int16(1)<<((int(day.Weekday())+6)%7))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (guest, error) {
		g := guest{Kind: mealsv1.KitchenGuestKind_KITCHEN_GUEST_KIND_STAFF}
		err := row.Scan(&g.FirstName, &g.LastName, &g.Menu, &g.Site, &g.PersonID)
		g.Name = g.FirstName + " " + g.LastName
		return g, err
	})
}

// notAway leaves out the adults who are away at midday and the weekly lunch of whoever does not work at the school on the day.
func notAway(ctx context.Context, db querier, day time.Time, guests []guest) ([]guest, error) {
	away, err := onsite.AwayAtNoon(ctx, db, day, day, "")
	if err != nil {
		return nil, err
	}
	workers, err := onsite.WorkersOn(ctx, db, day)
	if err != nil {
		return nil, err
	}
	works := map[string]bool{}
	for _, w := range workers {
		works[w.ID] = true
	}
	return slices.DeleteFunc(guests, func(g guest) bool { return g.PersonID != "" && (away[g.PersonID][day] || !works[g.PersonID]) }), nil
}

// adults are the staff with their weekly lunch and what it costs in the month, for the overview.
func adults(ctx context.Context, db querier, r rules, now, month time.Time) ([]*mealsv1.StaffMealPerson, error) {
	workers, err := onsite.Workers(ctx, db, now)
	if err != nil {
		return nil, err
	}
	today := dayOf(now)
	list, err := readWeekly(ctx, db, `last_day IS NULL OR last_day >= $1`, today)
	if err != nil {
		return nil, err
	}
	of := map[string][]subscription{}
	for _, s := range list {
		s.Site = r.place(s.Site)
		of[s.StudentID] = append(of[s.StudentID], s)
	}
	costs := map[string]int64{}
	rows, err := db.Query(ctx, `
		SELECT coalesce(debtor_user_id, source_id)::text, sum(amount_rappen)::bigint FROM billable_lines
		WHERE kind LIKE 'meals.%' AND account_key = ANY($1) AND student_id IS NULL GROUP BY 1`,
		[]string{account{Kind: PeriodMonth, Start: month.Format("2006-01")}.String(), flatAccount(month).String()})
	if err != nil {
		return nil, err
	}
	var id string
	var sum int64
	if _, err := pgx.ForEachRow(rows, []any{&id, &sum}, func() error { costs[id] = sum; return nil }); err != nil {
		return nil, err
	}
	out := make([]*mealsv1.StaffMealPerson, 0, len(workers))
	for _, w := range workers {
		out = append(out, &mealsv1.StaffMealPerson{PersonId: w.ID, Name: w.First + " " + w.Last, WithoutLogin: !w.Login(), Subscriptions: wireWeekly(of[w.ID], today), AmountRappen: costs[w.ID]})
	}
	return out, nil
}
