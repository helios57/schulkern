package meals

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// CancelMeal takes a child out of the kitchen count of one day.
func (s *Service) CancelMeal(ctx context.Context, req *mealsv1.CancelMealRequest) (*mealsv1.CancelMealResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	day, ok := parseDay(req.GetDay())
	if !ok {
		return nil, invalid("day")
	}
	out := &mealsv1.CancelMealResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CancelMeal", out, func(tx pgx.Tx, now time.Time) error {
		c, err := mayChange(ctx, tx, p, req.GetStudentId(), dayOf(now))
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
		st, err := readFor(ctx, tx, c, req.GetStudentId(), r, dayOf(now))
		if err != nil {
			return err
		}
		if err := st.dayFor(day).mayCancel(st.today); err != nil {
			return err
		}
		m, _ := st.meal(day)
		if o := st.overrides[iso(day)]; o.HandAt == nil {
			if m.extra && !r.closed(day, now) {
				err = forget(ctx, tx, o)
			} else {
				_, err = tx.Exec(ctx, `
					INSERT INTO meal_day_overrides (student_id, meal_date, cancelled_at, cancelled_late, changed_by)
					VALUES ($1::uuid, $2, $3, $4, $5::uuid)
					ON CONFLICT (student_id, meal_date) DO UPDATE
					SET cancelled_at = EXCLUDED.cancelled_at, cancelled_late = EXCLUDED.cancelled_late, changed_by = EXCLUDED.changed_by,
					    row_version = meal_day_overrides.row_version + 1`, st.id, day, now, r.closed(day, now), p.UserID)
			}
			if err == nil {
				_, err = s.settle(ctx, tx, now, st.id, r, p.UserID, time.Time{})
			}
			if err != nil {
				return err
			}
			if c.staff {
				if err := auditDay(ctx, tx, now, c, st.id, audit.MealDayCancelled, day); err != nil {
					return err
				}
				if err := tell(ctx, tx, now, p.UserID, st.id, KindCancelled, notify.Params{After: iso(day)}, false); err != nil {
					return err
				}
			}
			if err := announce(ctx, tx, now, st.id, day, day); err != nil {
				return err
			}
		}
		out.Student, err = answer(ctx, tx, now, r, c, st.id)
		return err
	}, studentAgain(ctx, p, req.GetStudentId(), &out.Student))

	if err != nil {
		return nil, err
	}
	return out, nil
}

// auditDay records a single day that staff changed for a child.
func auditDay(ctx context.Context, tx pgx.Tx, now time.Time, c caller, studentID string, action audit.Action, day time.Time) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: c.UserID, ActorRoles: c.Roles, Action: action, SubjectKind: audit.KindStudent, SubjectID: studentID, Field: "meal", After: iso(day)})
}

// forget removes the row of a day: a cancelled day is a meal again, a single meal is gone. settle brings the lines to it.
func forget(ctx context.Context, tx pgx.Tx, o override) error {
	_, err := tx.Exec(ctx, `DELETE FROM meal_day_overrides WHERE override_id = $1::uuid`, o.ID)
	return err
}

// AddMeal adds a single meal, or signs the child in again for a cancelled day.
func (s *Service) AddMeal(ctx context.Context, req *mealsv1.AddMealRequest) (*mealsv1.AddMealResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	day, ok := parseDay(req.GetDay())
	if !ok {
		return nil, invalid("day")
	}
	out := &mealsv1.AddMealResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "AddMeal", out, func(tx pgx.Tx, now time.Time) error {
		c, err := mayChange(ctx, tx, p, req.GetStudentId(), dayOf(now))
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
		st, err := readFor(ctx, tx, c, req.GetStudentId(), r, dayOf(now))
		if err != nil {
			return err
		}
		if err := s.add(ctx, tx, now, st, r, c, day, req.GetMenu()); err != nil {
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

// add signs the student in for the day; a day on which she eats already stays as it is.
func (s *Service) add(ctx context.Context, tx pgx.Tx, now time.Time, st *state, r rules, c caller, day time.Time, wanted mealsv1.MealMenu) error {
	v, o := st.dayFor(day), st.overrides[iso(day)]
	why := v.maySignIn(c, r, now)
	// For whom the absence is hidden she always ate: he hears nothing of her sign-in either.
	var silent []string
	if v.Over && o.HandAt == nil {
		var err error
		if silent, err = unaware(ctx, tx, now, st.id, day, day); err != nil {
			return err
		}
	}
	switch {
	case why != nil:
		return why
	case v.Has && v.CancelledAt == nil:
		return nil
	case v.Over && o.Extra:
		if _, err := tx.Exec(ctx, `
			UPDATE meal_day_overrides SET cancelled_at = NULL, cancelled_late = false, absent_at = NULL, absent_late = false, absence_over = false, waived_at = NULL,
			       waiver_untold = NULL, changed_by = $2::uuid, row_version = row_version + 1
			WHERE override_id = $1::uuid`, o.ID, c.UserID); err != nil {
			return err
		}
	case v.Has && !v.Over && (o.Extra || o.AbsentAt != nil):
		// Only what was cancelled by hand is taken back. The line of a single meal stands; she eats after all.
		if _, err := tx.Exec(ctx, `
			UPDATE meal_day_overrides SET cancelled_at = NULL, cancelled_late = false, changed_by = $2::uuid, row_version = row_version + 1
			WHERE override_id = $1::uuid`, o.ID, c.UserID); err != nil {
			return err
		}
	case v.Has:
		if err := forget(ctx, tx, o); err != nil {
			return err
		}
	default:
		menu, ok := menuName(wanted)
		if !ok {
			return invalid("menu")
		}
		site := r.place(st.site)
		if s, ok := st.current(day); ok {
			site = s.Site
		}
		if !EveryWeekday.Has(day) || !st.calendar.SchoolDay(day) || !st.attends(day) {
			return refused("no_lunch_day")
		}
		if !r.served(site, day).Has(day) {
			return refused("weekday_not_served")
		}
		away, err := s.absences.Presence.AbsentOn(ctx, tx, st.id, []time.Time{day})
		if err != nil {
			return err
		}
		if away[day] {
			named, err := people.RestrictedFor(ctx, tx, people.Days{From: day}, c.UserID)
			if err != nil {
				return err
			}
			if c.staff || !named[st.id] {
				return refused("absent") // the way forward is the absence
			}
		}
		if o.ID != "" { // a leftover of another subscription
			if err := forget(ctx, tx, o); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO meal_day_overrides (student_id, meal_date, extra, menu, site_id, changed_by)
			VALUES ($1::uuid, $2, true, $3, NULLIF($4, '')::uuid, $5::uuid)`, st.id, day, menu, site, c.UserID); err != nil {
			return err
		}
	}
	if _, err := s.settle(ctx, tx, now, st.id, r, c.UserID, time.Time{}); err != nil {
		return err
	}
	if c.staff {
		if err := auditDay(ctx, tx, now, c, st.id, audit.MealDayAdded, day); err != nil {
			return err
		}
		if err := tell(ctx, tx, now, c.UserID, st.id, KindAdded, notify.Params{After: iso(day)}, false, silent...); err != nil {
			return err
		}
	}
	return announce(ctx, tx, now, st.id, day, day, silent...)
}

// WaiveMeal credits a cancelled meal (Kulanz).
func (s *Service) WaiveMeal(ctx context.Context, req *mealsv1.WaiveMealRequest) (*mealsv1.WaiveMealResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	day, ok := parseDay(req.GetDay())
	if !ok {
		return nil, invalid("day")
	}
	reason, err := text("reason", req.GetReason())
	if err != nil {
		return nil, err
	}
	message, err := text("message", req.GetMessage())
	if err != nil {
		return nil, err
	}
	out := &mealsv1.WaiveMealResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "WaiveMeal", out, func(tx pgx.Tx, now time.Time) error {
		c, err := mayChange(ctx, tx, p, req.GetStudentId(), dayOf(now))
		if err != nil {
			return err
		}
		if !c.waives {
			return status.Error(codes.PermissionDenied, "goodwill")
		}
		if reason == "" {
			return invalid("reason_required")
		}
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		if err := lockStudent(ctx, tx, req.GetStudentId()); err != nil {
			return err
		}
		st, err := readState(ctx, tx, req.GetStudentId(), r, dayOf(now))
		if err != nil {
			return err
		}
		if month, ok := st.billedMonth(day); ok {
			return s.waiveMonth(ctx, tx, now, st, r, p, month, reason, message, func() (err error) {
				out.Student, err = answer(ctx, tx, now, r, c, st.id)
				return err
			})
		}
		v, o := st.dayFor(day), st.overrides[iso(day)]
		switch {
		case v.CancelledAt == nil:
			return refused("not_cancelled")
		case v.Waived:
			return refused("already_waived")
		}
		amount, ok := st.credit(day)
		if !ok {
			return refused("not_billed")
		}
		// A waiver that rests on the absence alone waits for whoever pays and must not learn of it: until the day is over it is on no bill, and she gets no
		// notice: her page says it then.
		var silent []string
		if o.HandAt == nil {
			if silent, err = unaware(ctx, tx, now, st.id, day, day); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE meal_day_overrides SET waived_at = $2, waiver_untold = $3::uuid[], row_version = row_version + 1 WHERE override_id = $1::uuid`, o.ID, now, silent); err != nil {
			return err
		}
		credited := day
		if len(silent) > 0 {
			credited = time.Time{} // the nightly run credits it (creditWaived)
		}
		if _, err := s.settle(ctx, tx, now, st.id, r, p.UserID, credited); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.MealWaived, SubjectKind: audit.KindStudent,
			SubjectID: st.id, Field: "meal", Before: iso(day), After: strconv.FormatInt(-amount, 10), Reason: reason, Override: true}); err != nil {
			return err
		}
		// The reason stays in the audit trail: it can be why the child was absent.
		if err := tell(ctx, tx, now, p.UserID, st.id, KindWaived, notify.Params{After: iso(day), Message: message}, true, silent...); err != nil {
			return err
		}
		if err := announce(ctx, tx, now, st.id, day, day, silent...); err != nil {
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

// waiveMonth takes a month at the flat rate back as a whole. It is about no day, so nobody learns of an absence by it.
func (s *Service) waiveMonth(ctx context.Context, tx pgx.Tx, now time.Time, st *state, r rules, p session.Principal, month account, reason, message string, answer func() error) error {
	b := st.balance(month)
	span, _ := st.calendar.span(month)
	if _, err := s.settle(ctx, tx, now, st.id, r, p.UserID, span.From); err != nil {
		return err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.MealWaived, SubjectKind: audit.KindStudent,
		SubjectID: st.id, Field: "meal", Before: month.Start[:len("2006-01")], After: strconv.FormatInt(-b.total, 10), Reason: reason, Override: true}); err != nil {
		return err
	}
	if err := tell(ctx, tx, now, p.UserID, st.id, KindWaivedMonth, notify.Params{After: month.Start, Message: message}, true); err != nil {
		return err
	}
	if err := announce(ctx, tx, now, st.id, span.From, span.To); err != nil {
		return err
	}
	return answer()
}
