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
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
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
		reminded, err := remindable(ctx, tx, catalog.Day(now), e.ID)
		if err != nil {
			return err
		}
		if len(reminded.students) == 0 && len(reminded.waiting) == 0 {
			return status.Error(codes.FailedPrecondition, "nobody")
		}
		b := notify.NewBatch(p.UserID, now)
		number := fmt.Sprint(e.Number)
		for _, s := range reminded.students {
			if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindPlanReminder, SubjectKind: notify.SubjectStudent, SubjectID: s.id,
				Params: notify.Params{Before: number}}, s.family...); err != nil {
				return err
			}
		}
		for _, coach := range reminded.coaches() {
			if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindPlansWaiting, SubjectKind: notify.SubjectAccount, SubjectID: coach,
				Params: notify.Params{Before: number, After: fmt.Sprint(len(reminded.waiting[coach]))}}, coach); err != nil {
				return err
			}
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO plan_reminders (epoch_id, sent_at, sent_by, students, coaches) VALUES ($1::uuid, $2, $3::uuid, $4, $5)`,
			e.ID, now, p.UserID, len(reminded.students), len(reminded.waiting)); err != nil {
			return err
		}
		// The office's overview (and the lists of the coaches told) show the reminder live.
		payload, _ := proto.Marshal(&epochsv1.PlanChanged{})
		scopes := []string{events.ScopeOffice}
		for _, coach := range reminded.coaches() {
			scopes = append(scopes, events.UserScope(coach))
		}
		if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: PlanEventType, EntityID: e.ID, RowVersion: 1, Payload: payload}); err != nil {
			return err
		}
		out.Reminder, err = lastReminder(ctx, tx, e.ID)
		return err
	})
	if err != nil {
		return nil, a.s.done("sending the reminder", err)
	}
	return out, nil
}

// overviewEpoch is the epoch of an overview: the one named, else the one the catalog lists first (the one
// being enrolled in).
func overviewEpoch(ctx context.Context, db catalog.DB, now time.Time, id string) (catalog.Epoch, error) {
	if id != "" && !isUUID(id) {
		return catalog.Epoch{}, status.Error(codes.InvalidArgument, "epoch_id")
	}
	year, ok, err := catalog.YearOf(ctx, db, catalog.Day(now))
	if err != nil {
		return catalog.Epoch{}, err
	}
	if !ok {
		return catalog.Epoch{}, status.Error(codes.NotFound, "epoch")
	}
	list, err := catalog.List(ctx, db, year.ID)
	if err != nil {
		return catalog.Epoch{}, err
	}
	eps := make([]*epochsv1.Epoch, len(list))
	for i, e := range list {
		eps[i] = catalog.EpochProto(e, now)
	}
	if id == "" {
		id = offerings.DefaultEpoch(eps)
	}
	for _, e := range list {
		if e.ID == id {
			return e, nil
		}
	}
	return catalog.Epoch{}, status.Error(codes.NotFound, "epoch")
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

// remindable reads who a reminder of an epoch reaches today.
func remindable(ctx context.Context, tx pgx.Tx, today time.Time, epochID string) (toRemind, error) {
	out := toRemind{waiting: map[string][]string{}}
	day := today.Format(time.DateOnly)
	rows, err := tx.Query(ctx, `
		SELECT e.student_id::text, coalesce(pl.state, ''), coalesce(coalesce(se.coach_user_id, c.class_teacher_user_id)::text, '')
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
	// The family: the student's own account and the guardians with custody or academic view, not info-only.
	rows, err = tx.Query(ctx, `
		SELECT student_id::text, user_id::text FROM (
		    SELECT student_id, user_id FROM students WHERE student_id = ANY($1::uuid[]) AND user_id IS NOT NULL
		    UNION
		    SELECT sg.student_id, g.user_id FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		    WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view)
		      AND NOT sg.info_only AND g.user_id IS NOT NULL) f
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
		KindPlansWaiting: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanReminder, nil), Link: "/coachees",
				What: i18n.T(l, i18n.NoticePlansWaiting, map[string]string{"n": v.Params.After, "epoch": v.Params.Before})}
		}},
	}
}
