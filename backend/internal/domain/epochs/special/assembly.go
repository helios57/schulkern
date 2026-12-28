// Package special serves schulkern.epochs.v1.SpecialDayService: special days and weeks inside an epoch with a timetable and enrolments of their own
// (issue #562; REQ-CUST-ACAD-110 to -114; UJ-17.S230 to S234, E230 to E232). What takes place on a day is answered by the SQL functions of migration 0650
// (student_lessons, teacher_lessons, offering_held); this package makes, releases and deletes the special days, their offerings and enrolments.
package special

// What a start of the server runs of this package, in one file (REQ-TECH-SYS-001).

import (
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// EventType is the live event of a change (scopes: the office and the teachers, the whole school for a released special day).
const EventType = "schulkern.epochs.v1.SpecialDaysChanged"

// JobDraw is the draw at the end of the window of a special day.
const JobDraw = "epochs.special_draw"

// The notices. About a child: a special day holds for her from now on, it changed, it holds no more; she has a place, waits, has none, was taken out; an
// offering she is in changed or was deleted; an enrolment waits for the reader; her usual offering is dropped on a day, or takes place after all. About the
// reader's own account: her offering in a special day, and who stands in for whom.
const (
	KindReleased        = "epochs.special_released"
	KindChanged         = "epochs.special_changed"
	KindWindow          = "epochs.special_window"
	KindEnded           = "epochs.special_ended"
	KindPlace           = "epochs.special_place"
	KindOfferingChanged = "epochs.special_offering_changed"
	KindPending         = "epochs.special_pending"
	KindDropped         = "epochs.special_dropped"
	KindTeacher         = "epochs.special_teacher"
	KindTeacherDay      = "epochs.special_teacher_day"
	KindCover           = "epochs.special_cover"
)

// What became of an enrolment, an offering or a cover (Params.After, or Before where After says the new value).
const (
	placeConfirmed  = "confirmed"
	placeWaitlisted = "waitlisted"
	placeRemoved    = "removed"
	gone            = "gone"
	on              = "on"
	kept            = "kept"
	unkept          = "unkept"
)

// Service implements SpecialDayService.
type Service struct {
	epochsv1.UnimplementedSpecialDayServiceServer
	run command.Runner
}

// NewService returns the service.
func NewService(run command.Runner) *Service { return &Service{run: run} }

// Jobs are the jobs of the package.
func (s *Service) Jobs() map[string]jobs.Handler {
	return map[string]jobs.Handler{JobDraw: s.drawJob}
}

// RegisterTopics names the topic of the neutral emails.
func RegisterTopics() {
	for _, k := range []string{KindReleased, KindChanged, KindWindow, KindEnded, KindPlace, KindOfferingChanged, KindPending, KindDropped, KindTeacher, KindTeacherDay, KindCover} {
		notify.RegisterTopic(k, i18n.NoticeTopicSpecial)
	}
}

// Renderers are the texts of the notices in the notification list.
func Renderers() map[string]notify.Renderer {
	text := func(about bool, link func(v notify.View) string, key func(p notify.Params) i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: about, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicSpecial, nil), Link: link(v)}
			if about && v.Student == nil {
				return t
			}
			p := v.Params
			args := map[string]string{"title": p.Subject, "before": p.Before, "after": p.After, "from": p.From, "until": p.Until, "extra": p.Message}
			if v.Student != nil {
				args["name"] = v.Student.Name()
			}
			t.What = i18n.T(l, key(p), args)
			return t
		}}
	}
	plan := func(notify.View) string { return "/plan" }
	staff := func(v notify.View) string { return "/modules/special/" + v.RelatedID }
	one := func(k i18n.Key) func(notify.Params) i18n.Key { return func(notify.Params) i18n.Key { return k } }
	either := func(when string, a, b i18n.Key) func(notify.Params) i18n.Key {
		return func(p notify.Params) i18n.Key {
			if p.After == when {
				return a
			}
			return b
		}
	}
	return map[string]notify.Renderer{
		KindReleased: text(true, plan, func(p notify.Params) i18n.Key {
			if p.Before != "" {
				return i18n.NoticeSpecialReleasedWindow
			}
			return i18n.NoticeSpecialReleased
		}),
		KindChanged: text(true, plan, one(i18n.NoticeSpecialChanged)),
		KindWindow:  text(true, plan, one(i18n.NoticeSpecialWindow)),
		KindEnded:   text(true, plan, one(i18n.NoticeSpecialEnded)),
		KindPlace: text(true, plan, func(p notify.Params) i18n.Key {
			switch p.After {
			case placeConfirmed:
				return i18n.NoticeSpecialConfirmed
			case placeWaitlisted:
				return i18n.NoticeSpecialWaitlisted
			}
			return i18n.NoticeSpecialRemoved
		}),
		KindOfferingChanged: text(true, plan, either(gone, i18n.NoticeSpecialOfferingGone, i18n.NoticeSpecialOfferingChanged)),
		KindPending:         text(true, staff, one(i18n.NoticeSpecialPending)),
		KindDropped:         text(true, plans.PlanLink, either(on, i18n.NoticeSpecialUndropped, i18n.NoticeSpecialDropped)),
		KindTeacher:         text(false, staff, either(gone, i18n.NoticeSpecialTeacherGone, i18n.NoticeSpecialTeacher)),
		KindTeacherDay: text(false, func(v notify.View) string {
			if v.Params.After == gone {
				return "/modules/special"
			}
			return staff(v)
		}, either(gone, i18n.NoticeSpecialDayGone, i18n.NoticeSpecialDayChanged)),
		KindCover: text(false, func(notify.View) string { return "/modules/daysheet" }, func(p notify.Params) i18n.Key {
			switch p.After {
			case kept:
				return i18n.NoticeSpecialKept
			case unkept:
				return i18n.NoticeSpecialUnkept
			case gone:
				return i18n.NoticeSpecialCoverGone
			}
			return i18n.NoticeSpecialCover
		}),
	}
}
