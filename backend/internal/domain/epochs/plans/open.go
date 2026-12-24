package plans

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindEnrolmentOpen is the notice that an enrolment window has opened (PROFILES §3, "The enrolment
// window opens"): subject the reader's own account; before the epoch's number, after the closing
// time as "09.10.2026, 18:00". It names no child and no module.
const KindEnrolmentOpen = "epochs.enrolment_open"

// Renderer is the text of the notice in the notification list: it links to the planner.
func Renderer() notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicEnrolmentOpen, nil),
			What: i18n.T(l, i18n.NoticeEnrolmentOpen, map[string]string{"epoch": v.Params.Before, "until": v.Params.After}), Link: openLink(v.Reader.Roles)}
	}}
}

// openLink is where the opening of a window leads: the family to the planner, a coach to her coachees, the office to the enrolments.
func openLink(roles authz.Role) string {
	switch {
	case roles&(authz.RoleGuardian|authz.RoleStudentOS) != 0:
	case roles.Has(authz.RoleTeacher):
		return "/coachees"
	case roles&authz.Office != 0:
		return "/modules/enrolments"
	}
	return "/plan"
}

// planLink is where a notice about a student's plan leads: her family to the planner, her coach to the coachee, the office to her plan.
func planLink(v notify.View) string {
	switch {
	case v.Student == nil || v.Student.Sight.Own || v.Student.Sight.Guardian:
	case v.Reader.Roles.Has(authz.RoleTeacher):
		return "/coachees?student=" + v.Student.ID
	case v.Reader.Roles&authz.Office != 0:
		return "/plan?student=" + v.Student.ID
	}
	return "/plan"
}

// RegisterTopic names the topic of the neutral email of the notice.
func RegisterTopic() {
	notify.RegisterTopic(KindCoachRemark, i18n.NoticeTopicReport)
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

// OpenJob is the handler of catalog.JobEnrolmentOpen: when the enrolment window of an epoch has
// opened it tells the students with a login and the guardians of every student, or her coach where only the coach enrols her (the office for a child without one), once (the job is
// queued once per epoch and opening instant). A job for a window that was moved or has closed since
// does nothing.
func (s *Service) OpenJob(ctx context.Context, job jobs.Job) error {
	epochID, opens, ok := catalog.OpenPayload(job.Payload)
	if !ok {
		s.log.Error("plans: an enrolment-open job cannot be read", "class", "payload")
		return nil
	}
	now := s.clock.Now()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		e, err := catalog.Get(ctx, tx, epochID)
		if err != nil {
			return nil // the epoch is gone
		}
		from, until := e.Window()
		if !from.Equal(opens) || !now.Before(until) {
			return nil
		}
		// An epoch of the next school year takes no enrolments yet: nobody is told (slice 2D.26).
		// The opening comes again on the day its year begins to hold today, when the dates of the current year moved meanwhile.
		if ahead, again, err := catalog.YearAheadUntil(ctx, tx, e.YearID, now); err != nil || ahead {
			if err == nil {
				err = catalog.Postpone(ctx, tx, now, catalog.JobEnrolmentOpen, job.Payload, again)
			}
			return err
		}
		today := now.In(clock.Zurich).Format(time.DateOnly)
		rows, err := tx.Query(ctx, `
			SELECT s.user_id::text FROM students s JOIN student_enrollments en ON en.student_id = s.student_id
			WHERE s.user_id IS NOT NULL AND en.active_period @> $1::date AND student_enrolled_by(s.student_id, $1::date) <> 'COACH'
			UNION
			SELECT g.user_id::text FROM guardians g
			JOIN student_guardians sg ON sg.guardian_id = g.guardian_id AND sg.valid_period @> $1::date
			JOIN student_enrollments en ON en.student_id = sg.student_id AND en.active_period @> $1::date
			WHERE student_enrolled_by(sg.student_id, $1::date) <> 'COACH'
			UNION
			SELECT x.coach::text FROM (SELECT `+catalog.CoachSQL("en.student_id", "$1::date")+` AS coach FROM student_enrollments en
			    WHERE en.active_period @> $1::date AND student_enrolled_by(en.student_id, $1::date) = 'COACH') x WHERE x.coach IS NOT NULL
			UNION
			SELECT u.user_id::text FROM users u WHERE roles_at(u.user_id, u.roles, $3) & $2 <> 0 AND u.status = 'ACTIVE' AND EXISTS (SELECT 1 FROM student_enrollments en
			    WHERE en.active_period @> $1::date AND student_enrolled_by(en.student_id, $1::date) = 'COACH' AND `+catalog.CoachSQL("en.student_id", "$1::date")+` IS NULL)
			ORDER BY 1`, today, int32(authz.Office), now)
		if err != nil {
			return err
		}
		people, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		b := notify.NewBatch("", now)
		params := notify.Params{Before: fmt.Sprint(e.Number), After: until.In(clock.Zurich).Format("02.01.2006, 15:04")}
		for _, id := range people {
			if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindEnrolmentOpen, SubjectKind: notify.SubjectAccount, SubjectID: id, Params: params}, id); err != nil {
				return err
			}
		}
		return b.Close(ctx, tx)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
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

// behindPriority is the result of a draw for a student on the waitlist whose places went to grades with priority first (Params.Subject;
// REQ-CUST-ACAD-090): the grades, then where she is; what the draw gave her instead is said as always.
func behindPriority(l i18n.Locale, v notify.View, result string) string {
	key := i18n.NoticeDrawFirst
	if strings.Contains(v.Params.Subject, ",") {
		key = i18n.NoticeDrawFirstMany
	}
	first := i18n.T(l, key, map[string]string{"grades": offerings.GradeNames(l, v.Params.Subject)})
	if v.Params.Before != outcomeWaitlisted {
		return first + " " + result
	}
	list, name := i18n.NoticeDrawList, v.Student.Name()
	if v.Student.Sight.Own {
		list = i18n.NoticeDrawListOwn
	} else if v.Student.Sight.Guardian {
		name = v.Student.FirstName
	}
	return "«" + v.Params.After + "»: " + first + " " + i18n.T(l, list, map[string]string{"student": name})
}

// staffEnrolments is the one notice of a run for a teacher of the offering: who enrolled whom, which entries wait for her decision
// and who asked for a place that the draw decides (Params.Subject, slice 2D.20).
func staffEnrolments(l i18n.Locale, v notify.View) string {
	waiting, requested, _ := strings.Cut(v.Params.Subject, runSeparator)
	vals := map[string]string{"actor": v.Params.Message, "students": v.Params.Before, "module": v.Params.After, "waiting": waiting, "requested": requested}
	var parts []string
	if v.Params.Before != "" {
		key := i18n.NoticeStaffEnrolments
		if waiting != "" {
			key = i18n.NoticeStaffEnrolmentsWait
		}
		parts = append(parts, i18n.T(l, key, vals))
	}
	if requested != "" {
		parts = append(parts, i18n.T(l, i18n.NoticeStaffEnrolmentsRequested, vals))
	}
	return strings.Join(parts, " ")
}
