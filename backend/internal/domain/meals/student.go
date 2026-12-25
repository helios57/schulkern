package meals

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// What the list of single days shows: the meals of the coming weeks and the cancelled ones of the last month (*Kulanz* comes later).
const (
	daysAhead = 60
	daysBack  = 31
)

// override is a row of meal_day_overrides: what was decided by hand about a day, and whether the child is absent. The two know nothing of each
// other; dayFor says what somebody reads of them, and target what is billed.
type override struct {
	ID  string
	Day time.Time
	// HandAt is when somebody cancelled the meal by hand, HandLate whether that was after the cutoff.
	HandAt   *time.Time
	HandLate bool
	// AbsentAt is since when the child is reported absent for all of the day, AbsentLate whether that was after the cutoff.
	AbsentAt   *time.Time
	AbsentLate bool
	// AbsenceOver: the absence was withdrawn after finance had credited the meal, which therefore does not come back by itself.
	AbsenceOver bool
	// Waived: finance credited it. Waits: not yet, because somebody who pays must not learn before the day is over that the child is absent.
	Waived, Waits bool
	// An extra day: a single meal with its own menu and site.
	Extra      bool
	Menu, Site string
}

// off reports whether the child does not eat on the day: cancelled by hand, or away.
func (o override) off() bool { return o.HandAt != nil || o.AbsentAt != nil }

// state is all of one student's lunch, read in one transaction.
type state struct {
	id, firstName, lastName string
	today                   time.Time
	rules                   rules
	child
	subscriptions []subscription
	overrides     map[string]override // by day
	lines         []line
	site          string // of the student's class
	// adult is whose lunch it is when it is no pupil's (weekly.go).
	adult *adult
	// hidden are the days whose absence the reader must not learn of (readFor); nil for whoever may know all of it.
	hidden map[string]bool
}

func readChild(ctx context.Context, db querier, studentID string, r rules) (child, error) {
	c := child{served: r.served}
	var err error
	if c.calendar, err = readCalendar(ctx, db); err != nil {
		return c, err
	}
	rows, err := db.Query(ctx, `
		SELECT lower(active_period), coalesce(upper(active_period) - 1, '9999-12-31'::date) FROM student_enrollments
		WHERE student_id = $1::uuid ORDER BY lower(active_period)`, studentID)
	if err != nil {
		return c, err
	}
	c.enrolled, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Span])
	return c, err
}

const subscriptionColumns = `subscription_id::text, student_id::text, weekdays, menu, period_kind, first_day, last_day, coalesce(site_id::text, ''),
	(discount_percent * 100)::bigint, coalesce(discount_reason, ''), weekdays_unconfirmed, site_chosen, ended_on`

func readState(ctx context.Context, db querier, studentID string, r rules, today time.Time) (*state, error) {
	st := &state{id: studentID, overrides: map[string]override{}, today: today, rules: r}
	if err := db.QueryRow(ctx, `SELECT first_name, last_name FROM students WHERE student_id = $1::uuid`, studentID).Scan(&st.firstName, &st.lastName); err != nil {
		return nil, err
	}
	var err error
	if st.child, err = readChild(ctx, db, studentID, r); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+subscriptionColumns+` FROM meal_subscriptions WHERE student_id = $1::uuid ORDER BY first_day`, studentID)
	if err != nil {
		return nil, err
	}
	if st.subscriptions, err = pgx.CollectRows(rows, pgx.RowToStructByPos[subscription]); err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT override_id::text, meal_date, cancelled_at, cancelled_late, absent_at, absent_late, absence_over, waived_at IS NOT NULL, waiver_untold IS NOT NULL,
		       extra, coalesce(menu, ''), coalesce(site_id::text, '')
		FROM meal_day_overrides WHERE student_id = $1::uuid`, studentID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[override])
	if err != nil {
		return nil, err
	}
	for i := range st.subscriptions {
		st.subscriptions[i].Site = r.place(st.subscriptions[i].Site)
	}
	for _, o := range list {
		o.Site = r.place(o.Site)
		st.overrides[iso(o.Day)] = o
	}
	if st.lines, err = readLines(ctx, db, studentID, ""); err != nil {
		return nil, err
	}
	st.site, err = siteOf(ctx, db, studentID, st.today)
	return st, err
}

// on is the subscription that gives the student a meal on the day.
func (st *state) on(d time.Time) (subscription, bool) {
	for _, s := range st.subscriptions {
		if st.eats(s, d) {
			return s, true
		}
	}
	return subscription{}, false
}

// coming are the subscriptions that have not ended: the one that runs or comes next, and those planned after it.
func (st *state) coming(today time.Time) []subscription {
	return slices.DeleteFunc(slices.Clone(st.subscriptions), func(s subscription) bool { return s.Last != nil && s.Last.Before(today) })
}

// current is the subscription that runs or comes next.
func (st *state) current(today time.Time) (subscription, bool) {
	if list := st.coming(today); len(list) > 0 {
		return list[0], true
	}
	return subscription{}, false
}

// meal is what the student eats on a day, whether cancelled or not: the meal of her subscription, or a single one.
type meal struct {
	menu, site string
	extra      bool
}

func (st *state) meal(d time.Time) (meal, bool) {
	if s, ok := st.on(d); ok {
		return meal{menu: s.Menu, site: s.Site}, true
	}
	if o := st.overrides[iso(d)]; o.Extra && st.lunch(o.Site, d) {
		return meal{menu: o.Menu, site: o.Site, extra: true}, true
	}
	return meal{}, false
}

func (st *state) wire(now time.Time, r rules, c caller) *mealsv1.StudentMeals {
	today := dayOf(now)
	out := &mealsv1.StudentMeals{StudentId: st.id, FirstName: st.firstName, LastName: st.lastName, ShowsBilling: c.billing, SiteId: st.site, MayWeekdays: (c.staff || !r.ByOffice) && !c.byPhone}
	list := st.coming(today)
	for _, x := range list {
		w := wireSubscription(x)
		w.CanWithdraw = st.canWithdraw(x, r, now, c)
		if c.staff {
			w.DiscountReason, w.NotServedWeekdays = x.Reason, notServed(r, x, today).List()
		}
		w.WeekdaysUnconfirmed = w.WeekdaysUnconfirmed && (c.staff || !r.ByOffice)
		if !c.billing {
			// What the lunch costs is for who pays it: neither the reduction nor a waiver shows to anyone else.
			w.DiscountHundredths = 0
		}
		out.Subscriptions = append(out.Subscriptions, w)
	}
	if len(list) > 0 && list[len(list)-1].Last == nil && (c.staff || !r.ByOffice) {
		out.EndDays = st.endDays(list[len(list)-1], r.openDay(now))
	}
	for d := today.AddDate(0, 0, -daysBack); !d.After(today.AddDate(0, 0, daysAhead)); d = d.AddDate(0, 0, 1) {
		v := st.dayFor(d)
		if !v.Has || (d.Before(today) && v.CancelledAt == nil) {
			continue
		}
		day := &mealsv1.MealDay{Day: wireDay(d), Menu: wireMenu(v.menu), State: mealsv1.MealDayState_MEAL_DAY_STATE_ON, CanCancel: v.mayCancel(today) == nil, Extra: v.extra}
		if v.CancelledAt != nil {
			day.State, day.CancelledAt, day.Waived, day.CanCancel = mealsv1.MealDayState_MEAL_DAY_STATE_CANCELLED, timestamppb.New(*v.CancelledAt), v.Waived && c.billing, false
			if v.Late {
				day.State = mealsv1.MealDayState_MEAL_DAY_STATE_CANCELLED_LATE
			}
			if amount, billed := st.credit(d); c.waives && !v.Waived && billed {
				day.CanWaive, day.CreditRappen = true, amount
			}
			// Who does not pay gets the button also for a waived meal: without it she would learn of the waiver.
			why := v.maySignIn(c, r, now)
			day.CanSignIn = why == nil || errors.Is(why, errAskOffice)
		}
		out.Days = append(out.Days, day)
	}
	out.SingleMeals = st.singles(today)
	if c.billing {
		out.Lines, out.TotalRappen = st.wireLines(today, c.waives)
	}
	if c.byPhone {
		out.ByPhone, out.EndDays = true, nil
		for _, x := range out.Subscriptions {
			x.CanWithdraw, x.WeekdaysUnconfirmed = false, false
		}
		for _, d := range out.Days {
			d.CanCancel, d.CanSignIn = false, false
		}
	}
	return out
}

// endDays are the next two days on which a guardian may end the subscription, from the first open day on.
func (st *state) endDays(s subscription, open time.Time) (out []*commonv1.LocalDate) {
	for p, ok := st.calendar.Period(s.Kind, later(open, s.First)); ok && len(out) < 2; p, ok = st.calendar.Period(s.Kind, p.To.AddDate(0, 0, 1)) {
		if st.endsOn(s, p.To, open) {
			out = append(out, wireDay(p.To))
		}
	}
	return out
}

// wireLines are the lines since the school year before the one of today ended, with their sum.
func (st *state) wireLines(today time.Time, waives bool) (out []*mealsv1.MealLine, total int64) {
	floor := st.floor(today)
	for _, l := range st.lines {
		if l.Service.To.Before(floor) {
			continue
		}
		w := st.wireLine(l)
		if w.FlatWeekdays > 0 && l.Unit > 0 && l.Kind == LineSubscription {
			_, open := st.billedMonth(l.Service.From)
			w.CanWaive = waives && open
		}
		out = append(out, w)
		total += l.Amount
	}
	return out, total
}

func (st *state) wireLine(l line) *mealsv1.MealLine {
	w := &mealsv1.MealLine{FirstDay: wireDay(l.Service.From), LastDay: wireDay(l.Service.To), Quantity: int32(l.Quantity), UnitRappen: l.Unit, AmountRappen: l.Amount,
		QuantityFull: int32(l.Full), DiscountHundredths: int32(l.Discount)}
	if l.Discount > 0 {
		w.DiscountRappen = l.taken()
	}
	switch l.Kind {
	case LineSubscription:
		w.Kind = mealsv1.MealLineKind_MEAL_LINE_KIND_SUBSCRIPTION
	case LineAdjustment:
		w.Kind = mealsv1.MealLineKind_MEAL_LINE_KIND_ADJUSTMENT
	case LineGoodwill:
		w.Kind = mealsv1.MealLineKind_MEAL_LINE_KIND_GOODWILL
	case LineSingle:
		w.Kind = mealsv1.MealLineKind_MEAL_LINE_KIND_SINGLE
	}
	a, ok := parseAccount(l.Account)
	if ok && a.Kind == accountFlat {
		w.Period = mealsv1.MealPeriod_MEAL_PERIOD_MONTH
		w.FlatWeekdays = int32(max(1, st.flatDays(l.Service.From)))
		return w
	}
	if !ok || a.Kind == accountDay || l.Kind == LineGoodwill {
		return w
	}
	w.Period = wirePeriod(a.Kind)
	i := slices.IndexFunc(st.subscriptions, func(s subscription) bool { return s.ID == l.SourceID })
	switch {
	case a.Weekday != 0:
		w.Weekdays = []int32{int32(a.Weekday)}
	case i >= 0:
		w.Weekdays = st.subscriptions[i].Weekdays.List()
	}
	if i >= 0 && l.Kind == LineAdjustment && l.Unit < 0 {
		if s := st.subscriptions[i]; s.Last != nil && l.Period.Holds(*s.Last) && st.ends(s) {
			w.EndsOn = wireDay(*s.Last)
		}
	}
	return w
}

// ends reports whether the subscription is the end of the lunch: it stops before its billing period does, and none follows it.
func (st *state) ends(s subscription) bool {
	p, ok := st.calendar.Period(s.Kind, *s.Last)
	return ok && s.Last.Before(p.To) && !slices.ContainsFunc(st.subscriptions, func(x subscription) bool { return x.First.Equal(s.Last.AddDate(0, 0, 1)) })
}

func wireSubscription(s subscription) *mealsv1.MealSubscription {
	out := &mealsv1.MealSubscription{SubscriptionId: s.ID, Weekdays: s.Weekdays.List(), Menu: wireMenu(s.Menu), Period: wirePeriod(s.Kind), FirstDay: wireDay(s.First), SiteId: s.Site}
	out.DiscountHundredths, out.WeekdaysUnconfirmed = int32(s.Discount), s.Unconfirmed
	if s.End != nil {
		out.EndedOn = wireDay(*s.End)
	}
	if s.Last != nil {
		out.LastDay = wireDay(*s.Last)
	}
	return out
}

// answer reads the student's lunch as the caller sees it.
func answer(ctx context.Context, db querier, now time.Time, r rules, c caller, studentID string) (*mealsv1.StudentMeals, error) {
	st, err := readFor(ctx, db, c, studentID, r, dayOf(now))
	if err != nil {
		return nil, err
	}
	out := st.wire(now, r, c)
	if c.staff {
		booking, billing, err := guardians(ctx, db, studentID, dayOf(now))
		if err != nil {
			return nil, err
		}
		out.ToldNames, out.BillingNames = names(booking), names(billing)
	}
	return out, nil
}

// GetFamilyMeals returns the lunch of the caller's own children.
func (s *Service) GetFamilyMeals(ctx context.Context, _ *mealsv1.GetFamilyMealsRequest) (*mealsv1.GetFamilyMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &mealsv1.GetFamilyMealsResponse{}
	err = s.read(ctx, "reading the family's lunch", func(tx pgx.Tx, now time.Time) error {
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Rules = r.wire(now)
		rows, err := tx.Query(ctx, `
			SELECT s.student_id::text, bool_or(sg.billing), pickup_restricted(s.student_id, $1::uuid, daterange($2::date, NULL)) FROM students s JOIN student_guardians sg USING (student_id) JOIN guardians g USING (guardian_id)
			WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.academic_view)
			GROUP BY s.student_id, s.first_name, s.last_name ORDER BY s.first_name, s.last_name, s.student_id`, p.UserID, iso(dayOf(now)))
		if err != nil {
			return err
		}
		type kid struct {
			ID               string
			Billing, ByPhone bool
		}
		kids, err := pgx.CollectRows(rows, pgx.RowToStructByPos[kid])
		if err != nil {
			return err
		}
		if !p.Roles.Has(authz.RoleGuardian) {
			kids = nil
		}
		for _, k := range kids {
			c := caller{Principal: p, billing: k.Billing, byPhone: k.ByPhone}
			st, err := readFor(ctx, tx, c, k.ID, r, dayOf(now))
			if err != nil {
				return err
			}
			out.Children = append(out.Children, st.wire(now, r, c))
		}
		return nil
	})
	return out, err
}

// GetStudentMeals returns the lunch of one child.
func (s *Service) GetStudentMeals(ctx context.Context, req *mealsv1.GetStudentMealsRequest) (*mealsv1.GetStudentMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &mealsv1.GetStudentMealsResponse{}
	err = s.read(ctx, "reading a child's lunch", func(tx pgx.Tx, now time.Time) error {
		c, err := access(ctx, tx, p, req.GetStudentId(), dayOf(now))
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Rules = r.wire(now)
		out.Student, err = answer(ctx, tx, now, r, c, req.GetStudentId())
		return err
	})
	return out, err
}

// ListMealSubscriptions returns the subscriptions that run or come.
func (s *Service) ListMealSubscriptions(ctx context.Context, _ *mealsv1.ListMealSubscriptionsRequest) (*mealsv1.ListMealSubscriptionsResponse, error) {
	out := &mealsv1.ListMealSubscriptionsResponse{}
	err := s.read(ctx, "listing the subscriptions", func(tx pgx.Tx, now time.Time) error {
		rules, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Rules = rules.wire(now)
		today := iso(dayOf(now))
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT ON (s.last_name, s.first_name, s.student_id) s.first_name, s.last_name,
			       coalesce((SELECT c.name FROM student_enrollments e JOIN classes c USING (class_id)
			                 WHERE e.student_id = s.student_id AND e.active_period @> $1::date LIMIT 1), ''),
			       m.subscription_id::text, m.student_id::text, m.weekdays, m.menu, m.period_kind, m.first_day, m.last_day, coalesce(m.site_id::text, ''),
			       (m.discount_percent * 100)::bigint, coalesce(m.discount_reason, ''), m.weekdays_unconfirmed, m.ended_on
			FROM meal_subscriptions m JOIN students s USING (student_id)
			WHERE m.last_day IS NULL OR m.last_day >= $1::date
			ORDER BY s.last_name, s.first_name, s.student_id, m.first_day`, today)
		if err != nil {
			return err
		}
		out.Rows, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*mealsv1.MealSubscriptionRow, error) {
			w := &mealsv1.MealSubscriptionRow{}
			var m subscription
			err := r.Scan(&w.FirstName, &w.LastName, &w.ClassName, &m.ID, &m.StudentID, &m.Weekdays, &m.Menu, &m.Kind, &m.First, &m.Last, &m.Site, &m.Discount, &m.Reason, &m.Unconfirmed, &m.End)
			m.Site = rules.place(m.Site)
			w.StudentId, w.Subscription = m.StudentID, wireSubscription(m)
			w.Subscription.DiscountReason = m.Reason
			w.Subscription.NotServedWeekdays = notServed(rules, m, dayOf(now)).List()
			return w, err
		})
		return err
	})
	return out, err
}
