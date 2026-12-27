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
