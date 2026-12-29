// Package safety is the feature of the attendance and the emergencies (ADR-24, PLAN Phase 7): the check-in, who is there,
// the alarm and a missing child. It imports only core and the shared libraries; disabled, its services answer UNIMPLEMENTED and its data stays.
package safety

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "safety"

// Feature is the safety feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		Services:   []*grpc.ServiceDesc{&safetyv1.AttendanceService_ServiceDesc, &safetyv1.MissingCaseService_ServiceDesc, &safetyv1.RollCallService_ServiceDesc},
		SchoolYear: feature.SchoolYear{Nothing: "who is at the school is asked on the day, and cases and drills belong to no school year"},
		Register: func(r *feature.Registrar) error {
			attendance := NewAttendance(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.WakeJobs}, r.Onsite, r.Duty)
			r.Service(&safetyv1.AttendanceService_ServiceDesc, attendance)
			r.Job(JobQuiet, attendance.Quiet)
			missing := NewMissing(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.WakeJobs}).WithPresence(r.Presence)
			r.Service(&safetyv1.MissingCaseService_ServiceDesc, missing)
			r.Job(JobUndecided, missing.Undecided)
			r.Job(JobWindow, missing.Silent)
			calls := NewRollCalls(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.WakeJobs}, r.Onsite, r.Duty, r.FieldKeys)
			r.Service(&safetyv1.RollCallService_ServiceDesc, calls)
			r.Job(JobRollDay, calls.PlanDay)
			r.Job(JobRollDue, calls.Due)
			if r.Onsite != nil {
				r.Onsite.SetCheckIn(calls)
			}
			if r.Pool != nil {
				if err := rollDay(context.Background(), r.Pool, r.Clock.Now(), command.Today(r.Clock.Now())); err != nil {
					return err
				}
			}
			if r.Notices != nil {
				r.Notices.Register(KindAlarm, notify.Renderer{Render: renderAlarm})
				r.Notices.Register(KindMissing, notify.Renderer{MessageInText: true, Render: renderMissing})
				r.Notices.Register(KindRollCall, notify.Renderer{MessageInText: true, Render: renderRollCall})
			}
			// Nobody mutes an alarm, and its push does not wait until the phone wakes up.
			notify.RegisterUrgent(KindMissing)
			notify.RegisterUrgent(KindAlarm)
			notify.RegisterTopic(KindMissing, i18n.NoticeTopicMissing)
			notify.RegisterCategory(KindMissing, notify.CategoryPeople)
			notify.RegisterTopic(KindRollCall, i18n.NoticeTopicRollCall)
			notify.RegisterCategory(KindRollCall, notify.CategoryPeople)
			notify.RegisterTopic(KindAlarm, i18n.NoticeTopicAlarm)
			notify.RegisterCategory(KindAlarm, notify.CategoryPeople)
			// An absence and changed half-days move somebody on the open lists.
			r.OnFact(presence.FactAbsenceChanged, func(ctx context.Context, tx pgx.Tx, fact feature.Fact) error {
				f, ok := fact.(presence.AbsenceChanged)
				if !ok {
					return nil
				}
				if err := reported(ctx, tx, r.Presence, f); err != nil {
					return err
				}
				if err := calls.expected(ctx, tx, f.At, f.StudentID); err != nil {
					return err
				}
				return onsite.Announce(ctx, tx, f.At)
			})
			if r.HalfDays != nil {
				r.HalfDays.AddFollower(follower{calls})
			}
			return nil
		},
	}
}

// follower tells the open attendance lists of changed half-days, and looks at the finished ones of today at once.
type follower struct{ calls *RollCalls }

// HalfDaysChanged implements halfdays.Follower.
func (f follower) HalfDaysChanged(ctx context.Context, tx pgx.Tx, now time.Time, _ string, c halfdays.Change) error {
	if err := f.calls.expected(ctx, tx, now, c.StudentID); err != nil {
		return err
	}
	return onsite.Announce(ctx, tx, now)
}
