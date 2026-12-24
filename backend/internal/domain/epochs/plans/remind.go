package plans

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The admin's reminder of the plans that are missing (slice 2C.5; REQ-CUST-ACAD-012; UJ-02.S5; PROFILES §3,
// "The enrolment window opens; the admin's reminder"): every student enrolled today whose plan for the epoch
// is missing or a draft is reminded through her own account and her guardians with custody or academic view
// (never an info-only one); a coach whose coachees submitted plans is told once that plans wait. Confirmed
// plans are left alone, nothing is assigned, and the notices carry no amount and, in the email, no name.

// The notices of the reminder: to the family (about a student) and to a coach (about her own account).
const (
	KindPlanReminder = "epochs.plan_reminder"
	KindPlansWaiting = "epochs.plans_waiting"
)

// ReminderPause is how long after a reminder of an epoch the next one is refused (recently_sent).
const ReminderPause = 10 * time.Minute

// SendPlanReminder sends the reminder of an epoch (the school admin).
func (a *AdminService) SendPlanReminder(ctx context.Context, req *epochsv1.SendPlanReminderRequest) (*epochsv1.SendPlanReminderResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forAdmin(p); err != nil {
		return nil, err
	}
	out := &epochsv1.SendPlanReminderResponse{}
	err = a.s.command(ctx, p, req.GetIdempotencyKey(), "SendPlanReminder", out, func(tx pgx.Tx, now time.Time) error {
		e, err := overviewEpoch(ctx, tx, now, req.GetEpochId())
		if err != nil {
			return err
		}
		switch st := e.StatusAt(now); {
		case st.State == catalog.Done:
			return status.Error(codes.FailedPrecondition, "epoch_done")
		case st.State == catalog.Planned && !st.EnrolmentClosed:
			return status.Error(codes.FailedPrecondition, "window_not_open")
		}
		// Sends of one epoch run one after the other, and a second reminder within ReminderPause of the
		// last one is refused, so a double click or two admins do not tell the families twice.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('remind:' || $1::text))`, e.ID); err != nil {
			return err
		}
		var recent bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plan_reminders WHERE epoch_id = $1::uuid AND sent_at > $2)`,
			e.ID, now.Add(-ReminderPause)).Scan(&recent); err != nil {
			return err
		}
		if recent {
			return status.Error(codes.FailedPrecondition, "recently_sent")
		}
		reminded, err := remindable(ctx, tx, catalog.Day(now), e.ID)
		if err != nil {
			return err
		}
		b := notify.NewBatch(p.UserID, now)
		number := fmt.Sprint(e.Number)
		// A student counts as reminded when at least one person of her family was told, a coach when told.
		var told []string
		for _, s := range reminded.students {
			got, err := b.Add(ctx, tx, notify.Notice{Kind: KindPlanReminder, SubjectKind: notify.SubjectStudent, SubjectID: s.id,
				Params: notify.Params{Before: number}}, s.family...)
			if err != nil {
				return err
			}
			if len(got) > 0 {
				told = append(told, s.id)
			}
		}
		var coaches []string
		for _, coach := range reminded.coaches() {
			got, err := b.Add(ctx, tx, notify.Notice{Kind: KindPlansWaiting, SubjectKind: notify.SubjectAccount, SubjectID: coach,
				Params: notify.Params{Before: number, After: fmt.Sprint(len(reminded.waiting[coach]))}}, coach)
			if err != nil {
				return err
			}
			if len(got) > 0 {
				coaches = append(coaches, coach)
			}
		}
		if len(told) == 0 && len(coaches) == 0 {
			return status.Error(codes.FailedPrecondition, "nobody")
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO plan_reminders (epoch_id, sent_at, sent_by, students, coaches) VALUES ($1::uuid, $2, $3::uuid, $4, $5)`,
			e.ID, now, p.UserID, len(told), len(coaches)); err != nil {
			return err
		}
		// The office's overview and the lists of the coaches told show the reminder live: one plan event per
		// student reminded, and per coachee whose submitted plan waits (the clients reload on it).
		for _, student := range told {
			if err := planChangedFor(ctx, tx, now, []string{events.ScopeOffice}, student); err != nil {
				return err
			}
		}
		for _, coach := range coaches {
			for _, student := range reminded.waiting[coach] {
				if err := planChangedFor(ctx, tx, now, []string{events.ScopeOffice, events.UserScope(coach)}, student); err != nil {
					return err
				}
			}
		}
		out.Reminder, err = lastReminder(ctx, tx, e.ID)
		return err
	})
	if err != nil {
		return nil, a.s.done("sending the reminder", err)
	}
	return out, nil
}

// overviewEpoch is the epoch of an overview: the one named, else the epoch being planned (catalog.Planning).
func overviewEpoch(ctx context.Context, db catalog.DB, now time.Time, id string) (catalog.Epoch, error) {
	return epochOf(ctx, db, now, id)
}

// remindedStudent is a student whose plan is missing or a draft, with the accounts of her family.
type remindedStudent struct {
	id     string
	family []string
}

// toRemind is what a reminder reaches: the students with a missing or draft plan and, per coach, the
// students whose submitted plan waits.
type toRemind struct {
	students []remindedStudent
	waiting  map[string][]string
}

// coaches lists the coaches to tell, in a fixed order.
func (r toRemind) coaches() []string {
	out := make([]string, 0, len(r.waiting))
	for c := range r.waiting {
		out = append(out, c)
	}
	slices.Sort(out)
	return out
}

// remindable reads who a reminder of an epoch reaches today. The missing plan of a student whom only the coach enrols waits for the coach
// like a submitted one (REQ-CUST-ACAD-085).
func remindable(ctx context.Context, tx querier, today time.Time, epochID string) (toRemind, error) {
	out := toRemind{waiting: map[string][]string{}}
	day := today.Format(time.DateOnly)
	rows, err := tx.Query(ctx, `
		SELECT e.student_id::text, CASE WHEN pl.state IS NULL OR pl.state = 'DRAFT' THEN
		           CASE WHEN student_enrolled_by(e.student_id, $1::date) = 'COACH' THEN 'SUBMITTED' ELSE '' END ELSE pl.state END,
		       coalesce(coalesce(se.coach_user_id, c.class_teacher_user_id)::text, '')
		FROM (SELECT DISTINCT student_id FROM student_enrollments WHERE active_period @> $1::date) e
		LEFT JOIN student_enrollments se ON se.student_id = e.student_id AND se.active_period @> $1::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN epoch_plans pl ON pl.student_id = e.student_id AND pl.epoch_id = $2::uuid
		ORDER BY e.student_id`, day, epochID)
	if err != nil {
		return out, err
	}
	type row struct{ id, state, coach string }
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.id, &x.state, &x.coach)
		return x, err
	})
	if err != nil {
		return out, err
	}
	var ids []string
	for _, r := range found {
		switch r.state {
		case "CONFIRMED":
		case "SUBMITTED":
			if r.coach != "" {
				out.waiting[r.coach] = append(out.waiting[r.coach], r.id)
			}
		default:
			ids = append(ids, r.id)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	// The family: the student's own account and the guardians who are told, whose account was invited (a notice reaches no other).
	rows, err = tx.Query(ctx, `
		SELECT student_id::text, user_id::text FROM (
		    SELECT st.student_id, st.user_id FROM students st JOIN users u ON u.user_id = st.user_id
		    WHERE st.student_id = ANY($1::uuid[]) AND u.status <> 'NOT_INVITED'
		    UNION
		    SELECT sg.student_id, g.user_id FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		    JOIN users u ON u.user_id = g.user_id
		    WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view)
		      AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL)) AND u.status <> 'NOT_INVITED') f
		ORDER BY 1, 2`, ids, day)
	if err != nil {
		return out, err
	}
	family := map[string][]string{}
	var student, user string
	if _, err := pgx.ForEachRow(rows, []any{&student, &user}, func() error {
		family[student] = append(family[student], user)
		return nil
	}); err != nil {
		return out, err
	}
	for _, id := range ids {
		out.students = append(out.students, remindedStudent{id: id, family: family[id]})
	}
	return out, nil
}

// lastReminder is the newest reminder of an epoch; nil before one went out.
func lastReminder(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, epochID string) (*epochsv1.PlanReminder, error) {
	var at time.Time
	var r epochsv1.PlanReminder
	err := db.QueryRow(ctx, `
		SELECT r.sent_at, coalesce(u.first_name || ' ' || u.last_name, ''), r.students, r.coaches
		FROM plan_reminders r LEFT JOIN users u ON u.user_id = r.sent_by
		WHERE r.epoch_id = $1::uuid ORDER BY r.sent_at DESC, r.reminder_id DESC LIMIT 1`, epochID).Scan(&at, &r.SentByName, &r.Students, &r.Coaches)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	z := at.In(clock.Zurich)
	r.SentOn = &commonv1.LocalDate{Year: int32(z.Year()), Month: int32(z.Month()), Day: int32(z.Day())}
	r.SentAt = z.Format("15:04")
	return &r, nil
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
