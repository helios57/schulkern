package plans

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// NewAdminService returns the service; it shares the planner's database, clock and command store.
func NewAdminService(s *Service) *AdminService { return &AdminService{s: s} }

// NewCoachService returns the service; it shares the planner's database, clock and command store.
func NewCoachService(s *Service) *CoachService { return &CoachService{s: s} }

// CoachRenderers are the texts of the coach's three notices in the notification list: about a student,
// listed only while the reader may see her. A family reads the child's first name.
func CoachRenderers() map[string]notify.Renderer {
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlan, nil), Link: "/"}
			if v.Student == nil {
				return t
			}
			name := v.Student.Name()
			if v.Student.Sight.Own || v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			if key == i18n.NoticePlanConfirmed {
				// The plan it is about: the epoch, and for a guardian the child.
				t.Link = "/?epoch=" + v.Params.Before
				if !v.Student.Sight.Own {
					t.Link += "&student=" + v.Student.ID
				}
			}
			if v.Params.From != "" {
				name = i18n.T(l, i18n.NoticePlanBandFrom, map[string]string{"student": name, "epoch": v.Params.From})
			}
			k := key
			if k == i18n.NoticePlanConfirmed && v.Params.Message != "" {
				k = i18n.NoticePlanConfirmedNote
			}
			t.What = i18n.T(l, k, map[string]string{"student": name, "epoch": v.Params.Before, "note": v.Params.Message,
				"before": bandText(l, v.Params.Before), "after": bandText(l, v.Params.After)})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindPlanConfirmed: text(i18n.NoticePlanConfirmed),
		KindPlanReturned:  text(i18n.NoticePlanReturned),
		KindPlanBand:      text(i18n.NoticePlanBand),
		KindPlanBandOwn:   text(i18n.NoticePlanBandOwn),
	}
}

// NewCoachingService returns the service.
func NewCoachingService(s *Service) *CoachingService { return &CoachingService{s: s} }

// RegisterCoachingTopics names the coaching notices in the neutral email: the topic of the epoch plan.
func RegisterCoachingTopics() {
	for _, k := range []string{KindCoachingNew, KindCoachingChanged, KindCoachingRemoved} {
		notify.RegisterTopic(k, i18n.NoticeTopicPlan)
	}
}

// CoachingRenderers are the texts of the three notices in the notification list: about a student, listed only while the reader may
// see her.
func CoachingRenderers() map[string]notify.Renderer {
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			when, from := whenText(l, v.Params.After)
			old, _ := whenText(l, v.Params.Before)
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlan, nil), Link: "/",
				What: i18n.T(l, key, map[string]string{"when": when, "from": from, "coach": v.Params.Subject, "old": old})}
		}}
	}
	return map[string]notify.Renderer{
		KindCoachingNew: text(i18n.NoticeCoachingNew), KindCoachingChanged: text(i18n.NoticeCoachingChanged), KindCoachingRemoved: text(i18n.NoticeCoachingRemoved),
	}
}

// DecisionRenderers are the texts of the three notices of a decision in the notification list: about a
// student, listed only while the reader may see her. The student and her guardians read the first name.
func DecisionRenderers() map[string]notify.Renderer {
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicEnrolmentDecision, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			// The coach (or the office) reads it on the coach screen, the family on the plan.
			if !v.Student.Sight.Own && !v.Student.Sight.Guardian {
				t.Link = "/coachees?student=" + v.Student.ID
			}
			name := v.Student.Name()
			if v.Student.Sight.Own || v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			note := ""
			if v.Params.Message != "" {
				note = " «" + v.Params.Message + "»"
			}
			t.What = i18n.T(l, key, map[string]string{"student": name, "module": v.Params.Before, "note": note})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindEnrolmentAccepted:   text(i18n.NoticeEnrolmentAccepted),
		KindEnrolmentWaitlisted: text(i18n.NoticeEnrolmentWaitlisted),
		KindEnrolmentRejected:   text(i18n.NoticeEnrolmentRejected),
	}
}

// NewEpochCopyService returns the service; it shares the planner's database, clock and command store.
func NewEpochCopyService(s *Service, off *offerings.Service) *EpochCopyService {
	return &EpochCopyService{s: s, off: off}
}

// EpochCopyRenderers are the texts of the notices about copies and about who prepares epochs in the notification list; none names a child.
func EpochCopyRenderers() map[string]notify.Renderer {
	text := func(key i18n.Key, link func(v notify.View) string, args func(p notify.Params) map[string]string) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicOfferings, nil), What: i18n.T(l, key, args(v.Params)), Link: link(v)}
		}}
	}
	taken := func(v notify.View) string { return "/modules/taken/" + v.RelatedID }
	modules := func(notify.View) string { return "/modules" }
	epochs := func(notify.View) string { return "/modules/epochs" }
	none := func(notify.Params) map[string]string { return nil }
	return map[string]notify.Renderer{
		KindTakenAlong: text(i18n.NoticeTakenAlong, taken, func(p notify.Params) map[string]string {
			return map[string]string{"epoch": p.Before, "n": p.After, "not": p.Subject}
		}),
		KindTakenDropped: text(i18n.NoticeTakenDropped, taken, func(p notify.Params) map[string]string {
			return map[string]string{"module": p.Before, "n": p.After}
		}),
		KindEpochCopyUndone: text(i18n.NoticeEpochCopyUndone, modules, func(p notify.Params) map[string]string {
			return map[string]string{"source": p.Before, "epoch": p.After}
		}),
		KindPreparerNamed:   text(i18n.NoticePreparerNamed, epochs, none),
		KindPreparerRemoved: text(i18n.NoticePreparerRemoved, modules, none),
	}
}

// NewEnrolmentRuleService returns the service.
func NewEnrolmentRuleService(s *Service) *EnrolmentRuleService { return &EnrolmentRuleService{s: s} }

// UseHalfDays sets what the installation knows about half-days.
func (s *Service) UseHalfDays(h *halfdays.Hooks) *Service {
	s.halfDays = h
	return s
}

// Renderer is the text of the notice in the notification list: it links to the planner.
func Renderer() notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicEnrolmentOpen, nil),
			What: i18n.T(l, i18n.NoticeEnrolmentOpen, map[string]string{"epoch": v.Params.Before, "until": v.Params.After}), Link: openLink(v.Reader.Roles)}
	}}
}

// RegisterTopic names the topic of the neutral email of the notice.
func RegisterTopic() {
	notify.RegisterTopic(KindCoachRemark, i18n.NoticeTopicReport)
	for _, kind := range []string{KindTakenAlong, KindTakenDropped, KindEpochCopyUndone, KindPreparerNamed, KindPreparerRemoved} {
		notify.RegisterTopic(kind, i18n.NoticeTopicOfferings)
	}
	notify.RegisterTopic(KindCoachRemarkGone, i18n.NoticeTopicReport)
	notify.RegisterTopic(KindEnrolmentOpen, i18n.NoticeTopicEnrolmentOpen)
	for _, kind := range []string{KindEnrolmentAccepted, KindEnrolmentWaitlisted, KindEnrolmentRejected} {
		notify.RegisterTopic(kind, i18n.NoticeTopicEnrolmentDecision)
	}
	notify.RegisterTopic(KindDrawResult, i18n.NoticeTopicDraw)
	notify.RegisterTopic(KindDrawUnplaced, i18n.NoticeTopicDraw)
	notify.RegisterTopic(KindStaffEnrolment, i18n.NoticeTopicStaffEnrolment)
	notify.RegisterTopic(KindPromoted, i18n.NoticeTopicDraw)
	notify.RegisterTopic(KindMoved, i18n.NoticeTopicStaffEnrolment)
	notify.RegisterTopic(KindSeriesRemoved, i18n.NoticeTopicStaffEnrolment)
	notify.RegisterTopic(KindSeriesEpochRemoved, i18n.NoticeTopicStaffEnrolment)
	notify.RegisterTopic(KindSeriesAdded, i18n.NoticeTopicStaffEnrolment)
	notify.RegisterTopic(KindSeriesLoosened, i18n.NoticeTopicStaffEnrolment)
	notify.RegisterTopic(KindSeriesLoosenedStaff, i18n.NoticeTopicStaffEnrolment)
	notify.RegisterTopic(KindStaffEnrolments, i18n.NoticeTopicStaffEnrolment)
	notify.RegisterTopic(KindPlanSubmitted, i18n.NoticeTopicPlan)
	notify.RegisterTopic(KindPlanReopened, i18n.NoticeTopicPlan)
	notify.RegisterTopic(KindPlanConfirmed, i18n.NoticeTopicPlan)
	notify.RegisterTopic(KindPlanReturned, i18n.NoticeTopicPlan)
	notify.RegisterTopic(KindPlanBand, i18n.NoticeTopicPlan)
	notify.RegisterTopic(KindPlanBandOwn, i18n.NoticeTopicPlan)
	RegisterCoachingTopics()
	for _, kind := range []string{KindSelfProposed, KindSelfResubmitted, KindSelfApproved, KindSelfRevision} {
		notify.RegisterTopic(kind, i18n.NoticeTopicSelfModule)
	}
	notify.RegisterTopic(KindGridRule, i18n.NoticeTopicUnlock)
	notify.RegisterTopic(KindGridUnlock, i18n.NoticeTopicUnlock)
	notify.RegisterTopic(KindGridUnlocks, i18n.NoticeTopicUnlock)
	notify.RegisterTopic(KindPlanReminder, i18n.NoticeTopicPlanReminder)
	notify.RegisterTopic(KindPlansWaiting, i18n.NoticeTopicPlanReminder)
	registerReminderTopics()
}

// DrawRenderers are the texts of the notices of the draw in the notification list: the result for the
// student herself ("Du …") and for her guardians (the child's first name), and the note to the coach.
// Both are about a student and listed only while the reader may see her.
func DrawRenderers() map[string]notify.Renderer {
	pick := func(own, other i18n.Key) func(l i18n.Locale, v notify.View) (string, bool) {
		return func(l i18n.Locale, v notify.View) (string, bool) {
			if v.Student == nil {
				return "", false
			}
			key, name := other, v.Student.Name()
			if v.Student.Sight.Own {
				key = own
			} else if v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			return i18n.T(l, key, map[string]string{"student": name, "module": v.Params.After, "alt": v.Params.Message, "actor": v.Params.Message, "epoch": v.Params.After, "other": v.Params.Subject}), true
		}
	}
	result := map[string]func(l i18n.Locale, v notify.View) (string, bool){
		outcomeConfirmed:  pick(i18n.NoticeDrawConfirmedOwn, i18n.NoticeDrawConfirmed),
		outcomeWaitlisted: pick(i18n.NoticeDrawWaitlistedOwn, i18n.NoticeDrawWaitlisted),
		outcomeMoved:      pick(i18n.NoticeDrawMovedOwn, i18n.NoticeDrawMoved),
	}
	staff := map[string][2]i18n.Key{
		outcomeOver:     {i18n.NoticeStaffOverOwn, i18n.NoticeStaffOver},
		outcomeWaitlist: {i18n.NoticeStaffWaitlistOwn, i18n.NoticeStaffWaitlist},

		outcomeBehalf:               {i18n.NoticeStaffBehalfOwn, i18n.NoticeStaffBehalf},
		outcomeBehalfPending:        {i18n.NoticeStaffBehalfWaitOwn, i18n.NoticeStaffBehalfWait},
		outcomeBehalfRequested:      {i18n.NoticeStaffBehalfRequestedOwn, i18n.NoticeStaffBehalfRequested},
		outcomeBehalfRequestedClash: {i18n.NoticeStaffBehalfRequestedClashOwn, i18n.NoticeStaffBehalfRequestedClash},
		outcomeBehalfRemoved:        {i18n.NoticeStaffRemovedOwn, i18n.NoticeStaffRemoved},
		outcomeBehalfSubmitted:      {i18n.NoticeStaffSubmittedOwn, i18n.NoticeStaffSubmitted},
		outcomeTrialEnrolled:        {i18n.NoticeTrialEnrolledOwn, i18n.NoticeTrialEnrolled},
		outcomeTrialRemoved:         {i18n.NoticeTrialRemovedOwn, i18n.NoticeTrialRemoved},
		outcomeTrialBack:            {i18n.NoticeTrialBackOwn, i18n.NoticeTrialBack},
		outcomeBehalfClash:          {i18n.NoticeStaffBehalfClashOwn, i18n.NoticeStaffBehalfClash},
		outcomeBehalfSwapped:        {i18n.NoticeStaffSwappedOwn, i18n.NoticeStaffSwapped},
		outcomeBehalfSwappedPending: {i18n.NoticeStaffSwappedWaitOwn, i18n.NoticeStaffSwappedWait},
	}
	return map[string]notify.Renderer{
		KindStaffEnrolment: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStaffEnrolment, nil), Link: "/plan"}
			if keys, ok := staff[v.Params.Before]; ok {
				t.What, _ = pick(keys[0], keys[1])(l, v)
			}
			return t
		}},
		// Told to a teacher of the offering once for a whole run of several students (slice 2D.5).
		KindStaffEnrolments: {Children: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStaffEnrolment, nil), Link: "/",
				What: staffEnrolments(l, v)}
		}},
		KindMoved: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStaffEnrolment, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			key, name := i18n.NoticeMoved, v.Student.Name()
			if v.Student.Sight.Own {
				key = i18n.NoticeMovedOwn
			} else if v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			note := ""
			if v.Params.Message != "" {
				note = " «" + v.Params.Message + "»"
			}
			t.What = i18n.T(l, key, map[string]string{"student": name, "module": v.Params.Before, "alt": v.Params.After, "note": note})
			return t
		}},
		KindSeriesRemoved: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStaffEnrolment, nil), Link: "/plan"}
			if v.Student != nil {
				t.What = i18n.T(l, i18n.NoticeSeriesRemoved, map[string]string{"actor": v.Params.Message, "student": v.Student.FirstName,
					"epoch": v.Params.Before, "module": v.Params.After, "reason": v.Params.Subject})
			}
			return t
		}},
		KindSeriesEpochRemoved: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStaffEnrolment, nil), Link: "/plan"}
			if v.Student != nil {
				t.What = i18n.T(l, i18n.NoticeSeriesEpochRemoved, map[string]string{"actor": v.Params.Message, "student": v.Student.FirstName,
					"epoch": v.Params.Before, "module": v.Params.After, "reason": v.Params.Subject})
			}
			return t
		}},
		KindSeriesAdded: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStaffEnrolment, nil), Link: "/plan"}
			if v.Student != nil {
				t.What = i18n.T(l, i18n.NoticeSeriesAdded, map[string]string{"module": v.Params.Before, "student": v.Student.FirstName,
					"epoch": v.Params.After, "time": offerings.TimeText(l, v.Params.Subject)})
			}
			return t
		}},
		KindSeriesLoosened: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStaffEnrolment, nil), Link: "/plan"}
			if v.Student != nil {
				key := i18n.NoticeSeriesLoosened
				if v.Params.Subject == subjectLeft {
					key = i18n.NoticeSeriesLeft
				}
				t.What = i18n.T(l, key, map[string]string{"module": v.Params.Before, "student": v.Student.FirstName, "epochs": v.Params.After})
			}
			return t
		}},
		KindSeriesLoosenedStaff: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStaffEnrolment, nil), Link: "/",
				What: i18n.T(l, i18n.NoticeSeriesLoosenedStaff, map[string]string{"module": v.Params.Before, "n": v.Params.After})}
		}},
		KindPromoted: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDraw, nil), Link: "/plan"}
			t.What, _ = pick(i18n.NoticePromotedOwn, i18n.NoticePromoted)(l, v)
			return t
		}},
		KindDrawResult: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDraw, nil), Link: planLink(v)}
			if f := result[v.Params.Before]; f != nil {
				t.What, _ = f(l, v)
			}
			if v.Params.Subject != "" && t.What != "" {
				t.What = behindPriority(l, v, t.What)
			}
			return t
		}},
		KindDrawUnplaced: {AboutStudent: true, View: authz.RoleTeacher, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDraw, nil), Link: "/"}
			if v.Student != nil {
				t.What = i18n.T(l, i18n.NoticeDrawUnplaced, map[string]string{"student": v.Student.Name(), "module": v.Params.After})
			}
			return t
		}},
	}
}

// UseOverrides sets the registry of the requests and registers the kinds of this feature there: the one of the installation
// (internal/app) or, in a test, one of its own.
func (s *Service) UseOverrides(reg *override.Registry) *Service {
	s.overrides = reg
	a := &AdminService{s: s}
	reg.Register(override.Kind{
		Name: KindWithdrawRequest, Owner: corev1.OwnerRole_OWNER_ROLE_COACH, Requested: KindWithdrawRequested, RequestedSelf: KindWithdrawRequestedSelf, Decided: KindWithdrawDecided,
		Owners: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) ([]string, error) {
			coach, err := coachOf(ctx, db, r.StudentID, now)
			if coach == "" || err != nil {
				return nil, err
			}
			// The coach's deputy of the day decides as the coach does (slice 2D.19).
			deputy, err := deputyOf(ctx, db, now, coach, r.StudentID)
			if deputy == "" || err != nil {
				return []string{coach}, err
			}
			return []string{coach, deputy}, nil
		},
		Describe: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) (override.Detail, error) {
			// A removal takes the student's own confirmed place, if she holds one.
			return describe(ctx, db, r, `-(SELECT count(*) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
				WHERE en.offering_id = o.offering_id AND pl.student_id = $2::uuid AND en.status = 'CONFIRMED' AND NOT en.trial)::integer`)
		},
		Lock:   lockPlanOf,
		Replay: s.replayWithdraw,
		// Open pages of the student's circle drop the chip *Anfrage gesendet* whatever the owner decided.
		Settled: func(ctx context.Context, tx pgx.Tx, now time.Time, r override.Request) error {
			return s.requestChanged(ctx, tx, now, r.StudentID, r.RequestedBy)
		},
	})
	reg.Register(override.Kind{
		Name: KindOverMaximumRequest, Owner: corev1.OwnerRole_OWNER_ROLE_TEACHER, Requested: KindCapacityRequested, Decided: KindCapacityDecided,
		Owners: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) ([]string, error) {
			return teachersOf(ctx, db, r.TargetID)
		},
		Describe: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) (override.Detail, error) {
			// A place over the maximum is one more confirmed student.
			return describe(ctx, db, r, `coalesce((SELECT 1 WHERE $2::uuid IS NOT NULL), 1)`)
		},
		Lock:   lockPlanOf,
		Replay: a.replayOverMaximum,
	})
	return s
}

// RequestRenderers are the texts of the notices of the requests in the notification list.
func RequestRenderers() map[string]notify.Renderer {
	topic := func(l i18n.Locale, k i18n.Key) string { return i18n.T(l, k, nil) }
	requested := func(key i18n.Key, with func(notify.View) map[string]string) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: topic(l, i18n.NoticeTopicRequest), Link: "/"}
			if v.Student != nil {
				t.What = i18n.T(l, key, with(v))
			}
			return t
		}}
	}
	decided := func(topicKey, approved, declined i18n.Key, link string) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: topic(l, topicKey), Link: link}
			if v.Student == nil {
				return t
			}
			key := declined
			if v.Params.Before == "approved" {
				key = approved
			}
			t.What = i18n.T(l, key, map[string]string{"decider": v.Params.Message, "student": v.Student.Name(), "module": v.Params.After, "reason": v.Params.Subject})
			return t
		}}
	}
	asked := func(v notify.View) map[string]string {
		return map[string]string{"requester": v.Params.Message, "student": v.Params.Before, "module": v.Params.After, "reason": v.Params.Subject}
	}
	return map[string]notify.Renderer{
		KindWithdrawRequested: requested(i18n.NoticeWithdrawRequested, asked),
		// A student who asks for herself is not named twice.
		KindWithdrawRequestedSelf: requested(i18n.NoticeWithdrawRequestedSelf, asked),
		KindCapacityRequested:     requested(i18n.NoticeCapacityRequested, asked),
		KindWithdrawDecided:       decided(i18n.NoticeTopicPlanChanged, i18n.NoticeWithdrawApproved, i18n.NoticeWithdrawDeclined, "/plan"),
		KindCapacityDecided:       decided(i18n.NoticeTopicRequest, i18n.NoticeCapacityApproved, i18n.NoticeCapacityDeclined, "/"),
		KindPlanRemoved: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: topic(l, i18n.NoticeTopicPlanChanged), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			key, name := i18n.NoticePlanRemoved, v.Student.Name()
			if v.Student.Sight.Own {
				key = i18n.NoticePlanRemovedOwn
			} else if v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			t.What = i18n.T(l, key, map[string]string{"actor": v.Params.Message, "student": name, "module": v.Params.After, "reason": v.Params.Subject})
			return t
		}},
	}
}

// RegisterRequestTopics names the topics of the neutral emails of the notices of the requests.
func RegisterRequestTopics() {
	notify.RegisterTopic(KindWithdrawRequested, i18n.NoticeTopicRequest)
	notify.RegisterTopic(KindWithdrawRequestedSelf, i18n.NoticeTopicRequest)
	notify.RegisterTopic(KindCapacityRequested, i18n.NoticeTopicRequest)
	notify.RegisterTopic(KindWithdrawDecided, i18n.NoticeTopicPlanChanged)
	notify.RegisterTopic(KindCapacityDecided, i18n.NoticeTopicRequest)
	notify.RegisterTopic(KindPlanRemoved, i18n.NoticeTopicPlanChanged)
}

// NewPlanOverviewService returns the service.
func NewPlanOverviewService(s *Service) *PlanOverviewService { return &PlanOverviewService{s: s} }

// NewPlanTextService returns the service.
func NewPlanTextService(s *Service) *PlanTextService { return &PlanTextService{s: s} }

// RemarkRenderers are the texts of the two notices; they lead to the report.
func RemarkRenderers() map[string]notify.Renderer {
	render := func(own, child i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicReport, nil), Link: "/plan/report?epoch=" + v.RelatedID}
			if v.Student == nil {
				return t
			}
			key := child
			if v.Student.Sight.Own {
				key = own
			} else {
				t.Link = "/plan/report?student=" + v.Student.ID + "&epoch=" + v.RelatedID
			}
			t.What = i18n.T(l, key, map[string]string{"student": v.Student.FirstName, "epoch": v.Params.Before})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindCoachRemark:     render(i18n.NoticeCoachRemark, i18n.NoticeCoachRemarkChild),
		KindCoachRemarkGone: render(i18n.NoticeCoachRemarkGone, i18n.NoticeCoachRemarkGoneChild),
	}
}

// ReminderRenderers are the texts of the two notices of the reminder in the notification list: the family's
// is about a student (the student herself reads "Dein Plan", a guardian the child's first name), the coach's
// about her own account.
func ReminderRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		KindPlanReminder: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanReminder, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			key, name := i18n.NoticePlanReminder, v.Student.Name()
			if v.Student.Sight.Own {
				key = i18n.NoticePlanReminderOwn
			} else if v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			t.What = i18n.T(l, key, map[string]string{"student": name, "epoch": v.Params.Before})
			return t
		}},
		KindPlansWaiting: {Children: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanReminder, nil), Link: "/coachees",
				What: i18n.T(l, i18n.NoticePlansWaiting, map[string]string{"n": v.Params.After, "epoch": v.Params.Before})}
		}},
	}
}

// RemindersBackfillJob is the handler of catalog.JobRemindersBackfill: it queues the two reminders of every epoch of every school
// year, as saving the epoch does (once per epoch and instant, so a rerun adds nothing).
func (s *Service) RemindersBackfillJob(ctx context.Context, _ jobs.Job) error {
	now := s.clock.Now()
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return catalog.ScheduleAllReminders(ctx, tx, now) }); err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// registerReminderTopics names the topic of the neutral email of the two notices.
func registerReminderTopics() {
	notify.RegisterTopic(KindTrialUndecided, i18n.NoticeTopicPlanReminder)
	notify.RegisterTopic(KindPlansUnconfirmed, i18n.NoticeTopicPlanReminder)
}

// CoachReminderRenderers are the texts of the two notices of the coach reminders in the notification list.
func CoachReminderRenderers() map[string]notify.Renderer {
	link := func(v notify.View) string {
		if v.Reader.Roles&authz.Office != 0 && !v.Reader.Roles.Has(authz.RoleTeacher) {
			if v.RelatedID != "" {
				return "/plan?student=" + v.RelatedID
			}
			return "/modules/enrolments?epoch=" + v.Params.Subject
		}
		l := "/coachees?epoch=" + v.Params.Subject
		if v.RelatedID != "" {
			l += "&student=" + v.RelatedID
		}
		return l
	}
	return map[string]notify.Renderer{
		KindTrialUndecided: {Children: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanReminder, nil), Link: link(v),
				What: i18n.T(l, i18n.NoticeTrialUndecided, map[string]string{"epoch": v.Params.Before, "list": v.Params.After})}
		}},
		KindPlansUnconfirmed: {Children: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			number, date, _ := strings.Cut(v.Params.Before, "|")
			key := i18n.NoticePlansUnconfirmed
			if v.Params.Message == "1" {
				key = i18n.NoticePlansUnconfirmedOne
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanReminder, nil), Link: link(v),
				What: i18n.T(l, key, map[string]string{"epoch": number, "date": date, "n": v.Params.Message, "list": v.Params.After})}
		}},
	}
}

// NewRuleService returns the service on the plan service.
func NewRuleService(s *Service) *RuleService { return &RuleService{s: s} }

// GridRuleRenderers is the text of the notice in the notification list: «Für Mael sind jetzt auch die Angebote von «Oberstufe
// Spielhausen» sichtbar (Regel der Schule für die 4. Klasse).» or, when the rule ended, the text of a removed unlock.
func GridRuleRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		KindGridRule: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicUnlock, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			own := v.Student.Sight.Own
			params := map[string]string{"student": v.Student.FirstName, "grid": v.Params.After, "grade": gradeName(l, v.Params.Subject)}
			key := i18n.NoticeGridRule
			switch {
			case v.Params.Before == outcomeRuleHidden && own:
				key = i18n.NoticeUnlockRemovedOwn
			case v.Params.Before == outcomeRuleHidden:
				key = i18n.NoticeUnlockRemoved
			case own:
				key = i18n.NoticeGridRuleOwn
			}
			t.What = i18n.T(l, key, params)
			return t
		}},
	}
}

// NewSelfModuleService returns the service; it shares the planner's database, clock and command store.
func NewSelfModuleService(s *Service) *SelfModuleService { return &SelfModuleService{s: s} }

// SelfRenderers are the texts of the four notices of a self module in the notification list: about a student,
// listed only while the reader may see her. The family reads the child's first name and opens the self module
// in the plan, the coach and the office on the coach screen.
func SelfRenderers() map[string]notify.Renderer {
	staff := map[i18n.Key]i18n.Key{i18n.NoticeSelfProposed: i18n.NoticeSelfProposedStaff, i18n.NoticeSelfResubmitted: i18n.NoticeSelfResubmittedStaff}
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicSelfModule, nil), Link: "/plan/self-module/" + v.RelatedID}
			if v.Student == nil {
				return t
			}
			name := v.Student.Name()
			if v.Student.Sight.Own || v.Student.Sight.Guardian {
				name = v.Student.FirstName
			} else {
				t.Link = "/coachees/self-modules/" + v.RelatedID
			}
			note := ""
			if v.Params.Message != "" {
				note = " «" + v.Params.Message + "»"
			}
			// A proposal or resubmission by staff carries the staff member's name instead of a comment. The key
			// is this notice's own: the renderer is shared by every list that is read at the same time.
			k := key
			if staff[k] != "" && v.Params.Message != "" {
				k, note = staff[k], ""
			}
			t.What = i18n.T(l, k, map[string]string{"student": name, "module": v.Params.Before, "note": note, "actor": v.Params.Message})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindSelfProposed:    text(i18n.NoticeSelfProposed),
		KindSelfResubmitted: text(i18n.NoticeSelfResubmitted),
		KindSelfApproved:    text(i18n.NoticeSelfApproved),
		KindSelfRevision:    text(i18n.NoticeSelfRevision),
	}
}

// OnFactsChanged sets what a change of what a student sees tells the live streams of her family (slice 2D.13).
func (s *Service) OnFactsChanged(f func(ctx context.Context, userIDs []string)) *Service {
	s.factsChanged = f
	return s
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return NewServiceOn(pool, c, log)
}

// NewServiceOn returns the service on a pool or a transaction.
func NewServiceOn(db Conn, c clock.Clock, log *slog.Logger) *Service {
	s := &Service{pool: db, clock: c, log: log}
	return s.UseOverrides(override.NewRegistry())
}

// PlanRenderers are the texts of the two notices to the coach in the notification list: about a student,
// listed only while the reader may see her.
func PlanRenderers() map[string]notify.Renderer {
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, View: authz.RoleTeacher, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlan, nil), Link: "/"}
			if v.Student != nil {
				t.What = i18n.T(l, key, map[string]string{"student": v.Student.Name(), "epoch": v.Params.Before})
			}
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindPlanSubmitted: text(i18n.NoticePlanSubmitted),
		KindPlanReopened:  text(i18n.NoticePlanReopened),
	}
}

// NewTeacherService returns the service; it shares the planner's database and clock.
func NewTeacherService(s *Service) *TeacherService { return &TeacherService{s: s} }

// NewTimetableService returns the service.
func NewTimetableService(s *Service) *TimetableService { return &TimetableService{s: s} }

// GridUnlockRenderers is the text of the notice in the notification list: «Für Leo sind jetzt auch die Angebote von «Oberstufe
// Spielhausen» sichtbar, bis Ende Schuljahr 2026/27.» The child is named by her first name; the student reads «Für dich».
func GridUnlockRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		// Told to a coach once for a whole run of several students (slice 2D.18).
		KindGridUnlocks: {Children: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicUnlock, nil), Link: "/coachees",
				What: i18n.T(l, i18n.NoticeUnlocks, map[string]string{"students": v.Params.Before, "grid": v.Params.After, "year": v.Params.Subject})}
		}},
		KindGridUnlock: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicUnlock, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			own := v.Student.Sight.Own
			key := i18n.NoticeUnlock
			switch {
			case v.Params.Before == outcomeRemoved && own:
				key = i18n.NoticeUnlockRemovedOwn
			case v.Params.Before == outcomeRemoved:
				key = i18n.NoticeUnlockRemoved
			case own:
				key = i18n.NoticeUnlockOwn
			}
			t.What = i18n.T(l, key, map[string]string{"student": v.Student.FirstName, "grid": v.Params.After, "year": v.Params.Subject})
			return t
		}},
	}
}
