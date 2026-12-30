package meals

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// find is the student's subscription with the ID.
func (st *state) find(id string) (subscription, error) {
	i := slices.IndexFunc(st.subscriptions, func(s subscription) bool { return s.ID == id })
	if i < 0 {
		return subscription{}, status.Error(codes.NotFound, "subscription")
	}
	return st.subscriptions[i], nil
}

// stop ends the subscription on the day, inclusive; one that ends before its first day is gone. settle credits what falls away.
func (st *state) stop(ctx context.Context, tx pgx.Tx, s subscription, last time.Time) error {
	if last.Before(s.First) {
		_, err := tx.Exec(ctx, `DELETE FROM meal_subscriptions WHERE subscription_id = $1::uuid`, s.ID)
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE meal_subscriptions SET last_day = $2, ended_on = NULL WHERE subscription_id = $1::uuid`, s.ID, last)
	return err
}

// keepEnd carries the end that somebody set over to what follows the subscription.
func keepEnd(s *subscription, old subscription) {
	if old.End == nil {
		return
	}
	s.End = old.End
	if s.Last == nil || old.End.Before(*s.Last) {
		s.Last = old.End
	}
}

// keepEnds carries the end that somebody set over to a new subscription of a guardian that begins before it; staff book past it.
func (st *state) keepEnds(s *subscription, who caller) {
	for _, x := range st.subscriptions {
		if !who.staff && x.End != nil && !x.End.Before(s.First) {
			keepEnd(s, x)
		}
	}
}

// bound ends the subscription where the next one begins that is planned already; old is the one it replaces.
func (st *state) bound(s *subscription, old string) {
	for _, x := range st.subscriptions {
		if x.ID == old || x.ID == s.ID || !x.First.After(s.First) {
			continue
		}
		if until := x.First.AddDate(0, 0, -1); s.Last == nil || until.Before(*s.Last) {
			s.Last, s.End = &until, nil // the planned one carries the end
		}
	}
}

// resumes is the subscription that goes on when a planned one is taken back: the one that ends the day before only because the planned one
// begins, never one that somebody ended. An end that was set on the planned one stays.
func (st *state) resumes(s subscription) (subscription, bool) {
	i := slices.IndexFunc(st.subscriptions, func(x subscription) bool {
		return x.Last != nil && !x.ends() && x.Last.Equal(s.First.AddDate(0, 0, -1))
	})
	if i < 0 {
		return subscription{}, false
	}
	x := st.subscriptions[i]
	ended := *x.Last
	x.Last, x.End = nil, nil
	keepEnd(&x, s)
	st.bound(&x, s.ID)
	return x, x.Last == nil || x.Last.After(ended)
}

// ends reports whether the last day is the end somebody set.
func (s subscription) ends() bool { return s.End != nil && s.Last.Equal(*s.End) }

// movesOnly reports whether the planned subscription is the one before it at the site of a class she changes to (follow): it is no booking of
// its own, and taking it back would change nothing.
func movesOnly(s, before subscription) bool {
	return !s.Chosen && !before.Chosen && s.Site != before.Site && s.Weekdays == before.Weekdays && s.Menu == before.Menu
}

// ChangeMeals changes a subscription from a day on.
func (s *Service) ChangeMeals(ctx context.Context, req *mealsv1.ChangeMealsRequest) (*mealsv1.ChangeMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	message, err := text("message", req.GetMessage())
	if err != nil {
		return nil, err
	}
	out := &mealsv1.ChangeMealsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ChangeMeals", out, func(tx pgx.Tx, now time.Time) error {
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
		old, err := st.find(req.GetSubscriptionId())
		if err != nil {
			return err
		}
		home, err := homeOf(ctx, tx, st.id, req.GetPlan(), now)
		if err != nil {
			return err
		}
		sub, err := plan(req.GetPlan(), r, st.calendar, c, home, &old, now)
		if err != nil {
			return err
		}
		sub.StudentID = st.id
		if old.Last != nil && old.Last.Before(sub.First) {
			return refused("subscription_over")
		}
		if slices.ContainsFunc(st.subscriptions, func(x subscription) bool { return x.First.After(sub.First) && x.First.Before(old.First) }) {
			// An earlier first day would jump over another planned subscription and end there.
			return refused("already_subscribed")
		}
		// The end somebody set stays, and so does a subscription that is planned after this one: the change holds until the day before it.
		keepEnd(&sub, old)
		st.bound(&sub, old.ID)
		if err := r.mayPlan(c, &old, sub); err != nil {
			return err
		}
		if !st.eatsAtAll(sub) {
			return refused("no_meals")
		}
		if err := st.stop(ctx, tx, old, sub.First.AddDate(0, 0, -1)); err != nil {
			return err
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
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.MealSubscriptionChanged,
				SubjectKind: audit.KindStudent, SubjectID: st.id, Field: "meals", Before: planText(old), After: planText(sub)}); err != nil {
				return err
			}
			if err := tellPlan(ctx, tx, now, c, st.id, KindChanged, old, sub, message); err != nil {
				return err
			}
		}
		if err := announce(ctx, tx, now, st.id, earlier(old.First, sub.First), time.Time{}); err != nil {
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

// canWithdraw reports whether the caller may take back a subscription that has not begun: what goes on then is the subscription before it. Where the office
// alone enters the weekdays, a guardian takes back a change of the menu only.
func (st *state) canWithdraw(s subscription, r rules, now time.Time, c caller) bool {
	if s.First.Before(r.openDay(now)) {
		return false
	}
	before, goesOn := st.resumes(s)
	if goesOn && movesOnly(s, before) {
		return false
	}
	return c.staff || !r.ByOffice || goesOn && r.mayPlan(c, &before, s) == nil
}

// withdraw removes a subscription that has not begun; the one before it goes on.
func (st *state) withdraw(ctx context.Context, tx pgx.Tx, now time.Time, s subscription, r rules) error {
	if err := st.stop(ctx, tx, s, s.First.AddDate(0, 0, -1)); err != nil {
		return err
	}
	x, ok := st.resumes(s)
	if !ok {
		return nil
	}
	return st.goOn(ctx, tx, now, x, s.First, r)
}

// goOn gives a subscription its new last day; its meals are more from the day on.
func (st *state) goOn(ctx context.Context, tx pgx.Tx, now time.Time, x subscription, from time.Time, r rules) error {
	if _, err := tx.Exec(ctx, `UPDATE meal_subscriptions SET last_day = $2, ended_on = $3 WHERE subscription_id = $1::uuid`, x.ID, x.Last, x.End); err != nil {
		return err
	}
	x.First = from
	if err := tidy(ctx, tx, st, x); err != nil {
		return err
	}
	return follow(ctx, tx, now, st.id, r)
}

// followed reports whether the subscription ends only because another one is planned after it.
func (st *state) followed(s subscription) bool {
	return !s.ends() && slices.ContainsFunc(st.subscriptions, func(x subscription) bool { return x.First.Equal(s.Last.AddDate(0, 0, 1)) })
}

// EndMeals ends the lunch subscription of a child on a day, takes back one that has not begun, or by staff takes back an end.
func (s *Service) EndMeals(ctx context.Context, req *mealsv1.EndMealsRequest) (*mealsv1.EndMealsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	last, ok := parseDay(req.GetLastDay())
	if !ok && req.GetWithdrawSubscriptionId() == "" && req.GetResumeSubscriptionId() == "" {
		return nil, invalid("last_day")
	}
	message, err := text("message", req.GetMessage())
	if err != nil {
		return nil, err
	}
	out := &mealsv1.EndMealsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "EndMeals", out, func(tx pgx.Tx, now time.Time) error {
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
		var sub subscription
		withdrawn, resumed := req.GetWithdrawSubscriptionId() != "", req.GetResumeSubscriptionId() != ""
		if resumed {
			if !c.staff {
				return status.Error(codes.PermissionDenied, "end")
			}
			if sub, err = st.find(req.GetResumeSubscriptionId()); err != nil {
				return err
			}
			if sub.End == nil || sub.End.Before(today) {
				return refused("not_ended")
			}
			last = *sub.End
			if _, err := tx.Exec(ctx, `UPDATE meal_subscriptions SET ended_on = NULL WHERE student_id = $1::uuid AND ended_on = $2`, st.id, last); err != nil {
				return err
			}
			// The one that reaches the end goes on; one that ended earlier still does.
			for _, x := range st.subscriptions {
				if x.End == nil || !x.End.Equal(last) || !x.ends() {
					continue
				}
				x.Last, x.End = nil, nil
				st.bound(&x, x.ID)
				if err := st.goOn(ctx, tx, now, x, last.AddDate(0, 0, 1), r); err != nil {
					return err
				}
			}
		} else if withdrawn {
			if sub, err = st.find(req.GetWithdrawSubscriptionId()); err != nil {
				return err
			}
			if before, ok := st.resumes(sub); !c.staff && r.ByOffice && (!ok || r.mayPlan(c, &before, sub) != nil) {
				return refused("weekdays_office")
			}
			if !st.canWithdraw(sub, r, now, c) {
				return refused("subscription_begun")
			}
			last = sub.First.AddDate(0, 0, -1)
			if err := st.withdraw(ctx, tx, now, sub, r); err != nil {
				return err
			}
		} else {
			if !c.staff && r.ByOffice {
				return refused("weekdays_office")
			}
			// The subscription that runs on the day ends there; the planned ones after it are gone.
			i := slices.IndexFunc(st.subscriptions, func(s subscription) bool {
				// The day before a planned one begins is an end, too: the planned one goes.
				return !last.Before(s.First) && (s.Last == nil || last.Before(*s.Last) || last.Equal(*s.Last) && st.followed(s))
			})
			if i < 0 {
				return refused("no_subscription")
			}
			sub = st.subscriptions[i]
			if !c.staff && (last.Before(today) || !last.Equal(monthOf(last).To)) {
				return refused("not_month_end")
			}
			for _, x := range st.subscriptions[i:] {
				if err := st.stop(ctx, tx, x, last); err != nil {
					return err
				}
			}
			// Every one up to the day carries it, so it holds whichever of them a guardian takes back; an end before it stays what it was.
			if _, err := tx.Exec(ctx, `UPDATE meal_subscriptions SET ended_on = $2 WHERE student_id = $1::uuid AND last_day <= $2 AND (ended_on IS NULL OR ended_on > $2)`, st.id, last); err != nil {
				return err
			}
		}
		if _, err := s.settle(ctx, tx, now, st.id, r, p.UserID); err != nil {
			return err
		}
		if c.staff {
			after, kind, told := iso(last), KindEnded, iso(last)
			switch {
			case withdrawn:
				after, kind, told = "", KindWithdrawn, iso(sub.First)
			case resumed:
				after, kind = "open", KindResumed
			}
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.MealSubscriptionEnded,
				SubjectKind: audit.KindStudent, SubjectID: st.id, Field: "meals", Before: planText(sub), After: after}); err != nil {
				return err
			}
			if err := tell(ctx, tx, now, p.UserID, st.id, kind, notify.Params{After: told, Message: message}, false); err != nil {
				return err
			}
		}
		if err := announce(ctx, tx, now, st.id, last, time.Time{}); err != nil {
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

// ListMealStudents returns the students who are at the school today or later (attending_stays): in the summer those of the next school year, and whoever is
// not in its classes yet.
func (s *Service) ListMealStudents(ctx context.Context, _ *mealsv1.ListMealStudentsRequest) (*mealsv1.ListMealStudentsResponse, error) {
	out := &mealsv1.ListMealStudentsResponse{}
	err := s.read(ctx, "listing the students", func(tx pgx.Tx, now time.Time) error {
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT ON (s.last_name, s.first_name, s.student_id) s.student_id::text, s.first_name, s.last_name, coalesce(c.name, '')
			FROM students s JOIN attending_stays($1::date) e USING (student_id) LEFT JOIN classes c USING (class_id)
			WHERE upper_inf(e.period) OR upper(e.period) > $1::date
			ORDER BY s.last_name, s.first_name, s.student_id, lower(e.period)`, iso(dayOf(now)))
		if err != nil {
			return err
		}
		out.Students, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*mealsv1.MealStudent, error) {
			var m mealsv1.MealStudent
			return &m, r.Scan(&m.StudentId, &m.FirstName, &m.LastName, &m.ClassName)
		})
		return err
	})
	return out, err
}
