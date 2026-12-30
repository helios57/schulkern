package meals

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// plan reads what a subscription is made of and checks it against the rules and the calendar.
// home is the site of the student's class on the first day; before the subscription a change replaces, nil for a new one.
func plan(p *mealsv1.MealPlan, r rules, c Calendar, who caller, home string, before *subscription, now time.Time) (subscription, error) {
	s := subscription{Site: r.place(home)}
	if before != nil && before.Chosen {
		s.Site, s.Chosen = before.Site, true
	}
	var ok bool
	if s.Weekdays, ok = ParseWeekdays(p.GetWeekdays()); !ok {
		return s, invalid("weekdays")
	}
	if s.Menu, ok = menuName(p.GetMenu()); !ok {
		return s, invalid("menu")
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
	if !who.staff && r.closed(s.First, now) {
		return s, refused("first_day_past")
	}
	if _, ok := c.Year(s.First); !ok {
		return s, refused("outside_year")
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

// QuoteMeals returns what a month of a subscription would cost, for who pays it.
func (s *Service) QuoteMeals(ctx context.Context, req *mealsv1.QuoteMealsRequest) (*mealsv1.QuoteMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &mealsv1.QuoteMealsResponse{}
	err = s.read(ctx, "quoting a subscription", func(tx pgx.Tx, now time.Time) error {
		c, err := access(ctx, tx, p, req.GetStudentId(), dayOf(now))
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
		st, err := readState(ctx, tx, req.GetStudentId(), r, dayOf(now))
		if err != nil {
			return err
		}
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
		if amount, from := st.quoteFlat(sub); !from.IsZero() && c.billing {
			out.FlatRappen, out.FlatFrom = amount, wireDay(from)
		}
		return nil
	})
	return out, err
}

// mayPlan refuses a guardian's plan in a school where the office alone enters the weekdays: she changes the menu of a subscription and nothing else.
func (r rules) mayPlan(c caller, before *subscription, s subscription) error {
	if c.staff || !r.ByOffice || before != nil && before.Weekdays == s.Weekdays {
		return nil
	}
	return refused("weekdays_office")
}

// tellPlan tells the guardians who keep the lunch what staff subscribed or changed. A change that leaves the plan as it is tells only a message.
func tellPlan(ctx context.Context, tx pgx.Tx, now time.Time, c caller, studentID, kind string, old, s subscription, message string) error {
	if kind == KindChanged && old.Weekdays == s.Weekdays && old.Menu == s.Menu && old.Site == s.Site && message == "" {
		return nil
	}
	return tell(ctx, tx, now, c.UserID, studentID, kind, notify.Params{Before: weekdayList(old.Weekdays), After: weekdayList(s.Weekdays), Subject: iso(s.First), Message: message}, false)
}

// planText is a subscription in the audit trail.
func planText(s subscription) string {
	return fmt.Sprintf("days=%s; menu=%s; from=%s", weekdayList(s.Weekdays), s.Menu, iso(s.First))
}

// SubscribeMeals subscribes a child and bills the first month.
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
		c, err := access(ctx, tx, p, req.GetStudentId(), today)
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
		st, err := readState(ctx, tx, req.GetStudentId(), r, today)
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
		if _, err := s.settle(ctx, tx, now, st.id, r, p.UserID); err != nil {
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
// does not cover are forgotten.
func tidy(ctx context.Context, tx pgx.Tx, st *state, sub subscription) error {
	for _, o := range st.overrides {
		if o.Day.Before(sub.First) || (sub.Last != nil && o.Day.After(*sub.Last)) || o.Extra != st.eats(sub, o.Day) {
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
		INSERT INTO meal_subscriptions (student_id, weekdays, menu, first_day, last_day, created_by, created_at, site_id, site_chosen, ended_on)
		VALUES ($1::uuid, $2, $3, $4, $5, NULLIF($6, '')::uuid, $7, NULLIF($8, '')::uuid, $9, $10) RETURNING subscription_id::text`,
		sub.StudentID, int16(sub.Weekdays), sub.Menu, sub.First, sub.Last, actor, now, sub.Site, sub.Chosen, sub.End).Scan(&sub.ID)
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
