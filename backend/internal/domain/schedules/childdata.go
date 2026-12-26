package schedules

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// formReason is the reason of a request that comes from the form of the families: there nobody is asked for one.
const formReason = "Formular der Familie"

// ChildData is the week of a child in the directory of core (REQ-CUST-GOV-074). A change is a request of the guardian that the office approves at once, so it
// follows the same rules, tells the same people and stands among the requests of the child.
func (s *Service) ChildData(hooks *people.Hooks) childdata.Field {
	return childdata.Field{Key: "schedules.week", Block: "HALF_DAYS", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN,
		Dated: true, ReadBy: childdata.Teachers(hooks), ReadByEach: childdata.TeachersEach(hooks),
		Read: func(ctx context.Context, tx pgx.Tx, now time.Time, _, student string) (*corev1.ChildValue, error) {
			t, err := loadTimetable(ctx, tx, student)
			if err != nil {
				return nil, err
			}
			parts, err := settings.ReadParts(ctx, tx)
			if err != nil {
				return nil, err
			}
			day, err := childdata.AsOf(ctx, tx, dayOf(now), student)
			if err != nil {
				return nil, err
			}
			return weekValue(t.latest(day), parts.HasMidday()), nil
		},
		Check: func(ctx context.Context, tx pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
			parts, err := settings.ReadParts(ctx, tx)
			if err != nil {
				return nil, err
			}
			w, err := weekOf(v)
			if err != nil {
				return nil, err
			}
			return weekValue(w, parts.HasMidday()), nil
		},
		Take: s.takeWeek}
}

// latest is the week that holds last from the day on, also in a coming school year: a half-day nobody has decided about is one she attends. A day after her
// last enrolment has none, and she attends every half-day.
func (t timetable) latest(day time.Time) week {
	if n := len(t.enrolments); n > 0 && t.enrolments[n-1].to.After(day) {
		if weeks := t.from(later(day, t.enrolments[n-1].from)); len(weeks) > 0 {
			return weeks[len(weeks)-1].week
		}
	}
	return week{mask: halfdays.All}
}

func weekValue(w week, midday bool) *corev1.ChildValue {
	out := &corev1.ChildWeek{HalfDays: w.mask.String()}
	if midday {
		out.Middays = w.added.String()
	}
	return &corev1.ChildValue{Value: &corev1.ChildValue_Week{Week: out}}
}

func weekOf(v *corev1.ChildValue) (week, error) {
	middays := v.GetWeek().GetMiddays()
	if middays == "" {
		middays = halfdays.Middays(0).String()
	}
	w, err := parseWeek(v.GetWeek().GetHalfDays(), middays)
	if err != nil || w.mask == 0 {
		return w, command.Invalid("half_days")
	}
	if w.mask.Keep(w.added) != w.added {
		return w, command.Invalid("midday")
	}
	return w, nil
}

func (s *Service) takeWeek(ctx context.Context, tx pgx.Tx, t childdata.Taking) error {
	wished, err := weekOf(t.After)
	if err != nil {
		return err
	}
	if err := lockStudent(ctx, tx, t.Student); err != nil {
		return err
	}
	have, err := loadTimetable(ctx, tx, t.Student)
	if err != nil {
		return err
	}
	if _, ok := have.enrolment(t.From); !ok {
		return command.Refused("not_enrolled")
	}
	// The family saw one week and wants another one from the day on: every week from then on follows, also one that was decided for later. The request begins
	// with the first of them that is another one.
	p := proposal{wished: wished, from: t.From, through: true, keepMiddays: t.After.GetWeek().GetMiddays() == ""}
	weeks := p.weeks(have)
	i := slices.IndexFunc(weeks, func(sp span) bool { return p.over(sp.week) != sp.week })
	if i < 0 {
		return nil
	}
	first, base := weeks[i].from, weeks[i].week
	wished = p.over(base)
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO schedule_change_requests (student_id, requested_by, requested_at, base_mask, wished_mask, effective_from, reason, base_middays, wished_middays)
		VALUES ($1::uuid, $2::uuid, $3, $4::text::bit(10), $5::text::bit(10), $6::date, $7, $8::text::bit(5), $9::text::bit(5)) RETURNING request_id::text`,
		t.Student, t.Asker, t.AskedAt, base.mask.String(), wished.mask.String(), iso(first), formReason, base.added.String(), wished.added.String()).Scan(&id)
	if pg := (*pgconn.PgError)(nil); errors.As(err, &pg) && pg.Code == "23505" {
		return command.Refused("open_request")
	}
	if err != nil {
		return err
	}
	r, err := loadRequest(ctx, tx, t.Actor, id)
	if err != nil {
		return err
	}
	r.through, r.keepMiddays = true, p.keepMiddays
	// A week that breaks a rule of the school is for a school admin (PROFILES §3), whatever reason somebody else gives.
	admin, reason := authz.Allow(authz.Subject{UserID: t.Actor.UserID, Roles: t.Actor.Roles}, authz.ActionScheduleDecide), t.Reason
	if !admin {
		reason = ""
	}
	if _, err = s.approve(ctx, tx, t.Now, t.Actor, r, nil, reason); !admin && status.Convert(err).Message() == "reason_required" {
		return command.Refused("admin_only")
	}
	return err
}
