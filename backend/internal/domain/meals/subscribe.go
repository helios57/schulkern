package meals

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// plan reads what a subscription is made of and checks it against the rules and the calendar.
// home is the site of the student's class on the first day; before the subscription a change replaces, nil for a new one.
func plan(p *mealsv1.MealPlan, r rules, c Calendar, who caller, home string, before *subscription, now time.Time) (subscription, error) {
	s := subscription{Site: r.place(home)}
	if before != nil {
		s.Discount, s.Reason = before.Discount, before.Reason
		if before.Chosen {
			s.Site, s.Chosen = before.Site, true
		}
	}
	if err := reduce(&s, p, who); err != nil {
		return s, err
	}
	var ok bool
	if s.Weekdays, ok = ParseWeekdays(p.GetWeekdays()); !ok {
		return s, invalid("weekdays")
	}
	if s.Menu, ok = menuName(p.GetMenu()); !ok {
		return s, invalid("menu")
	}
	if s.Kind, ok = periodName(p.GetPeriod()); !ok {
		return s, invalid("period")
	}
	if s.First, ok = parseDay(p.GetFirstDay()); !ok {
		return s, invalid("first_day")
	}
	if who.staff && p.GetSiteId() != "" {
		if _, ok := r.site(p.GetSiteId()); !ok {
			return s, invalid("site_id")
		}
		s.Site, s.Chosen = p.GetSiteId(), p.GetSiteId() != r.place(home)
	}
	served := r.served(s.Site, s.First)
	if before != nil {
		// A weekday the school has given up since stays in the subscription that has it: it costs nothing, and the rest can be changed.
		served |= before.Weekdays
	}
	if s.Weekdays&^served != 0 {
		return s, refused("weekday_not_served")
	}
	// A period the school no longer offers stays with the subscription that has it.
	if !slices.Contains(r.Periods, s.Kind) && (before == nil || before.Kind != s.Kind) {
		return s, refused("period_not_offered")
	}
	if !who.staff && r.closed(s.First, now) {
		return s, refused("first_day_past")
	}
	if _, ok := c.Year(s.First); !ok {
		return s, refused("outside_year")
	}
	span, ok := c.Period(s.Kind, s.First)
	if !ok {
		return s, refused("period_over")
	}
	if !Rolling(s.Kind) {
		s.Last = &span.To
	}
	return s, nil
}

// homeOf is the site of the student's class on the first day of the plan, today while the plan names none.
func homeOf(ctx context.Context, db querier, studentID string, p *mealsv1.MealPlan, now time.Time) (string, error) {
	day, ok := parseDay(p.GetFirstDay())
	if !ok {
		day = dayOf(now)
	}
	return siteOf(ctx, db, studentID, day)
}

// QuoteMeals returns what a subscription would cost.
func (s *Service) QuoteMeals(ctx context.Context, req *mealsv1.QuoteMealsRequest) (*mealsv1.QuoteMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &mealsv1.QuoteMealsResponse{}
	err = s.read(ctx, "quoting a subscription", func(tx pgx.Tx, now time.Time) error {
		c, err := mayChange(ctx, tx, p, req.GetStudentId(), dayOf(now))
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		home, err := homeOf(ctx, tx, req.GetStudentId(), req.GetPlan(), now)
		if err != nil {
			return err
		}
		st, err := readFor(ctx, tx, c, req.GetStudentId(), r, dayOf(now))
		if err != nil {
			return err
		}
		// A change keeps the reduction that the caller does not name, and its price is quoted with it.
		var before *subscription
		if req.GetSubscriptionId() != "" {
			old, err := st.find(req.GetSubscriptionId())
			if err != nil {
				return err
			}
			before = &old
		}
		sub, err := plan(req.GetPlan(), r, st.calendar, c, home, before, now)
		if err != nil {
			return err
		}
		if before != nil {
			keepEnd(&sub, *before)
			st.bound(&sub, before.ID)
		} else {
			st.keepEnds(&sub, c)
		}
		if err := r.mayPlan(c, before, sub); err != nil {
			return err
		}
		for _, l := range st.quote(sub) {
			if a, ok := parseAccount(l.Account); ok && a.Kind == accountFlat {
				continue
			}
			out.Meals += int32(l.Quantity)
			// The amounts are for who pays them.
			if c.billing {
				out.Lines = append(out.Lines, st.wireLine(l))
				out.TotalRappen += l.Amount
			}
		}
		if amount, from := st.quoteFlat(sub); !from.IsZero() && c.billing {
			out.FlatRappen, out.FlatFrom = amount, wireDay(from)
		}
		return nil
	})
	return out, err
}

// mayPlan refuses a guardian's plan in a school where the office alone enters the weekdays: she changes the menu of a subscription and nothing else.
func (r rules) mayPlan(c caller, before *subscription, s subscription) error {
	if c.staff || !r.ByOffice || before != nil && before.Weekdays == s.Weekdays && before.Kind == s.Kind {
		return nil
	}
	return refused("weekdays_office")
}

// reduce takes the reduction of a plan: finance and the school admin set it with a reason, for anyone else it stays as it is.
func reduce(s *subscription, p *mealsv1.MealPlan, who caller) error {
	percent := int64(p.GetDiscountHundredths())
	if !who.waives {
		if percent != 0 && percent != s.Discount {
			return status.Error(codes.PermissionDenied, "discount")
		}
		return nil
	}
	if percent < 0 || percent > 10000 {
		return invalid("discount")
	}
	reason, err := text("discount_reason", p.GetDiscountReason())
	if err != nil {
		return err
	}
	if percent == 0 {
		reason = ""
	} else if reason == "" {
		return invalid("discount_reason_required")
	}
	s.Discount, s.Reason = percent, reason
	return nil
}

// auditReduction records a reduction that was set, changed, given another reason or removed.
func auditReduction(ctx context.Context, tx pgx.Tx, now time.Time, c caller, studentID string, old, s subscription) error {
	if old.Discount == s.Discount && old.Reason == s.Reason {
		return nil
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: c.UserID, ActorRoles: c.Roles, Action: audit.MealReductionSet,
		SubjectKind: audit.KindStudent, SubjectID: studentID, Field: "meals", Before: Percent(old.Discount), After: Percent(s.Discount), Reason: s.Reason, Override: true})
}

// tellPlan tells the guardians what staff subscribed or changed: one entry per person for one action. Who pays reads the reduction in it, too;
// the others never learn of one. A change that leaves the plan as it is tells only what is new.
func tellPlan(ctx context.Context, tx pgx.Tx, now time.Time, c caller, studentID, kind string, old, s subscription, message string) error {
	params := notify.Params{Before: weekdayList(old.Weekdays), After: weekdayList(s.Weekdays), Subject: iso(s.First), Message: message}
	reduced := old.Discount != s.Discount
	samePlan := kind == KindChanged && old.Weekdays == s.Weekdays && old.Menu == s.Menu && old.Kind == s.Kind && old.Site == s.Site
	booking, billing, err := guardians(ctx, tx, studentID, dayOf(now))
	if err != nil {
		return err
	}
	batch := notify.NewBatch(c.UserID, now)
	add := func(kind string, p notify.Params, to []guardian) error {
		_, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: studentID, Params: p}, ids(to)...)
		return err
	}
	keeps := func(g guardian) bool {
		return slices.ContainsFunc(booking, func(b guardian) bool { return b.UserID == g.UserID })
	}
	switch {
	case !reduced && samePlan && message == "":
		return nil
	case !reduced:
		err = add(kind, params, booking)
	case samePlan:
		err = add(KindReduced, notify.Params{Before: Percent(old.Discount), After: Percent(s.Discount), Subject: iso(s.First), Message: message}, billing)
	default:
		// Who keeps the lunch and pays it reads both in one entry; who only pays reads the reduction, who only keeps it the plan.
		both := params
		both.After += ";" + Percent(s.Discount)
		err = cmp.Or(
			add(kind, both, slices.DeleteFunc(slices.Clone(billing), func(g guardian) bool { return !keeps(g) })),
			add(KindReduced, notify.Params{Before: Percent(old.Discount), After: Percent(s.Discount), Subject: iso(s.First)}, slices.DeleteFunc(slices.Clone(billing), keeps)),
			add(kind, params, slices.DeleteFunc(slices.Clone(booking), func(g guardian) bool { return g.Billing })),
		)
	}
	if err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// planText is a subscription in the audit trail.
func planText(s subscription) string {
	return fmt.Sprintf("days=%s; menu=%s; period=%s; from=%s", weekdayList(s.Weekdays), s.Menu, s.Kind, iso(s.First))
}

// SubscribeMeals subscribes a child and bills the first period.
func (s *Service) SubscribeMeals(ctx context.Context, req *mealsv1.SubscribeMealsRequest) (*mealsv1.SubscribeMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	message, err := text("message", req.GetMessage())
	if err != nil {
		return nil, err
	}
	out := &mealsv1.SubscribeMealsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SubscribeMeals", out, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		c, err := mayChange(ctx, tx, p, req.GetStudentId(), today)
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		if err := lockStudent(ctx, tx, req.GetStudentId()); err != nil {
			return err
		}
		st, err := readFor(ctx, tx, c, req.GetStudentId(), r, today)
		if err != nil {
			return err
		}
		home, err := homeOf(ctx, tx, st.id, req.GetPlan(), now)
		if err != nil {
			return err
		}
		sub, err := plan(req.GetPlan(), r, st.calendar, c, home, nil, now)
		if err != nil {
			return err
		}
		st.keepEnds(&sub, c)
		sub.StudentID = st.id
		if err := r.mayPlan(c, nil, sub); err != nil {
			return err
		}
		if !st.eatsAtAll(sub) {
			return refused("no_meals")
		}
		if err := start(ctx, tx, now, st, &sub, p.UserID); err != nil {
			return err
		}
		if err := follow(ctx, tx, now, st.id, r); err != nil {
			return err
		}
		if _, err := s.settle(ctx, tx, now, st.id, r, p.UserID, time.Time{}); err != nil {
			return err
		}
		if err := s.enqueue(ctx, tx, now); err != nil {
			return err
		}
		if c.staff {
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.MealSubscribed,
				SubjectKind: audit.KindStudent, SubjectID: st.id, Field: "meals", After: planText(sub)}); err != nil {
				return err
			}
			if err := auditReduction(ctx, tx, now, c, st.id, subscription{}, sub); err != nil {
				return err
			}
			if err := tellPlan(ctx, tx, now, c, st.id, KindSubscribed, subscription{}, sub, message); err != nil {
				return err
			}
		}
		if err := announceFrom(ctx, tx, now, st.id, sub); err != nil {
			return err
		}
		out.Student, err = answer(ctx, tx, now, r, c, st.id)
		return err
	}, studentAgain(ctx, p, req.GetStudentId(), &out.Student))

	if err != nil {
		return nil, err
	}
	return out, nil
}

// start writes a new subscription.
func start(ctx context.Context, tx pgx.Tx, now time.Time, st *state, sub *subscription, actor string) error {
	if err := insert(ctx, tx, now, actor, sub); err != nil {
		return err
	}
	return tidy(ctx, tx, st, *sub)
}

// tidy brings the single days to a subscription that holds on them now: single meals on its days become its meals, and cancelled days that it
// does not cover are forgotten; a waived day stays waived whatever subscription holds on it.
func tidy(ctx context.Context, tx pgx.Tx, st *state, sub subscription) error {
	for _, o := range st.overrides {
		if o.Day.Before(sub.First) || (sub.Last != nil && o.Day.After(*sub.Last)) || o.Waived || o.Extra != st.eats(sub, o.Day) {
			continue
		}
		if err := forget(ctx, tx, o); err != nil {
			return err
		}
	}
	return nil
}

// insert writes a subscription; one that overlaps another of the student is refused.
func insert(ctx context.Context, tx pgx.Tx, now time.Time, actor string, sub *subscription) error {
	err := tx.QueryRow(ctx, `
		INSERT INTO meal_subscriptions (student_id, weekdays, menu, period_kind, first_day, last_day, created_by, created_at, site_id, discount_percent, discount_reason, weekdays_unconfirmed, site_chosen, ended_on)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, NULLIF($7, '')::uuid, $8, NULLIF($9, '')::uuid, $10::bigint / 100.0, NULLIF($11, ''), $12, $13, $14) RETURNING subscription_id::text`,
		sub.StudentID, int16(sub.Weekdays), sub.Menu, sub.Kind, sub.First, sub.Last, actor, now, sub.Site, sub.Discount, sub.Reason, sub.Unconfirmed, sub.Chosen, sub.End).Scan(&sub.ID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23P01" {
		return refused("already_subscribed")
	}
	return err
}

// announceFrom announces a subscription whose days changed.
func announceFrom(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, sub subscription) error {
	var last time.Time
	if sub.Last != nil {
		last = *sub.Last
	}
	return announce(ctx, tx, now, studentID, sub.First, last)
}
