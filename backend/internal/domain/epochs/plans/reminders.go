package plans

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The two reminders of the coach (slice 2F.8; REQ-CUST-ACAD-021, REQ-CUST-ACAD-012; UJ-16.S47, S49; PROFILES §3, "Changes and
// who is informed"): at the start of the eighth day of an epoch each coach (and her deputy of the day) gets one notice of the
// trials of her coachees that nobody decided, and at the start of the seventh day before an epoch one notice of the coachees who
// have no confirmed plan for it. Each runs once per epoch (epoch_reminders), reaches nobody else and changes no plan; a later
// decision stays possible without a warning.

// The notices of the two reminders (about the coach's own account).
const (
	KindTrialUndecided   = "epochs.trial_undecided"
	KindPlansUnconfirmed = "epochs.plans_unconfirmed"
)

// The kinds of epoch_reminders.
const (
	reminderTrial = "TRIAL"
	reminderPlans = "PLANS"
)

// TrialReminderJob is the handler of catalog.JobTrialReminder.
func (s *Service) TrialReminderJob(ctx context.Context, job jobs.Job) error {
	return s.reminderJob(ctx, job, reminderTrial, catalog.TrialReminderAt, func(e catalog.Epoch, today time.Time) bool {
		return !today.After(e.Last)
	}, s.trialReminder)
}

// PlanReminderJob is the handler of catalog.JobPlanReminder.
func (s *Service) PlanReminderJob(ctx context.Context, job jobs.Job) error {
	return s.reminderJob(ctx, job, reminderPlans, catalog.PlanReminderAt, func(e catalog.Epoch, today time.Time) bool {
		return today.Before(e.First)
	}, s.planReminder)
}

// reminderJob runs a reminder once per epoch: a job for dates that were moved since, one that is not due yet and one outside the
// time the reminder is useful (`useful` on the day of today) do nothing.
func (s *Service) reminderJob(ctx context.Context, job jobs.Job, kind string, at func(catalog.Dates) time.Time,
	useful func(catalog.Epoch, time.Time) bool, run func(context.Context, pgx.Tx, time.Time, catalog.Epoch) error) error {
	epochID, instant, ok := catalog.OpenPayload(job.Payload)
	if !ok {
		s.log.Error("plans: a reminder job cannot be read", "class", "payload")
		return nil
	}
	now := s.clock.Now()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		e, err := catalog.Get(ctx, tx, epochID)
		if err != nil {
			return nil // the epoch is gone
		}
		if due := at(e.Dates); !due.Equal(instant) || now.Before(due) || !useful(e, catalog.Day(now)) {
			return nil
		}
		tag, err := tx.Exec(ctx, `INSERT INTO epoch_reminders (epoch_id, kind, sent_at) VALUES ($1::uuid, $2, $3) ON CONFLICT DO NOTHING`, e.ID, kind, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // reminded already
		}
		return run(ctx, tx, now, e)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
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

// coachee is a student of a coach with what the reminder says of her.
type coachee struct {
	id, name, detail string
}

// byCoach groups coachees by their coach of the day (the coach of the enrolment, else the class teacher), coaches in a fixed order.
type byCoach struct {
	order []string
	list  map[string][]coachee
}

func (b *byCoach) add(coach string, c coachee) {
	if b.list == nil {
		b.list = map[string][]coachee{}
	}
	if _, ok := b.list[coach]; !ok {
		b.order = append(b.order, coach)
	}
	b.list[coach] = append(b.list[coach], c)
}

// remind writes the notice to each coach and her deputy of the day, never twice to one person, and tells their pages.
func (s *Service) remind(ctx context.Context, tx pgx.Tx, now time.Time, kind string, groups byCoach, params func([]coachee) notify.Params) error {
	b := notify.NewBatch("", now)
	slices.Sort(groups.order)
	type told struct {
		user string
		of   []coachee
	}
	var all []told
	for _, coach := range groups.order {
		all = append(all, told{coach, groups.list[coach]})
		// Her deputy hears of those she stands in at.
		hers := map[string][]coachee{}
		for _, c := range groups.list[coach] {
			d, err := deputyOf(ctx, tx, now, coach, c.id)
			if err != nil {
				return err
			}
			if d != "" {
				hers[d] = append(hers[d], c)
			}
		}
		for d, list := range hers {
			all = append(all, told{d, list})
		}
	}
	// A deputy who stands in for two coaches, or is a coach herself, gets one notice with all her coachees.
	merged := map[string][]coachee{}
	var users []string
	for _, t := range all {
		if _, ok := merged[t.user]; !ok {
			users = append(users, t.user)
		}
		merged[t.user] = append(merged[t.user], t.of...)
	}
	for _, u := range users {
		list := merged[u]
		n := notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: u, Params: params(list)}
		if len(list) == 1 {
			n.RelatedID = list[0].id
		}
		if _, err := b.Add(ctx, tx, n, u); err != nil {
			return err
		}
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	for _, u := range users {
		for _, c := range merged[u] {
			if err := planChangedFor(ctx, tx, now, []string{events.UserScope(u)}, c.id); err != nil {
				return err
			}
		}
	}
	return nil
}

// trialReminder tells each coach of the active trials of her coachees in the epoch (CONFIRMED with the trial flag).
func (s *Service) trialReminder(ctx context.Context, tx pgx.Tx, now time.Time, e catalog.Epoch) error {
	rows, err := tx.Query(ctx, `
		SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text, st.student_id::text, st.first_name || ' ' || st.last_name,
		       m.title || coalesce(' · ' || o.group_label, '')
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		JOIN classes c ON c.class_id = se.class_id
		WHERE pl.epoch_id = $1::uuid AND en.trial AND en.status = 'CONFIRMED'
		  AND coalesce(se.coach_user_id, c.class_teacher_user_id) IS NOT NULL
		ORDER BY 1, st.last_name, st.first_name, st.student_id, m.title`, e.ID, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return err
	}
	var groups byCoach
	var coach string
	var c coachee
	if _, err := pgx.ForEachRow(rows, []any{&coach, &c.id, &c.name, &c.detail}, func() error {
		groups.add(coach, c)
		return nil
	}); err != nil {
		return err
	}
	return s.remind(ctx, tx, now, KindTrialUndecided, groups, func(list []coachee) notify.Params {
		parts := make([]string, len(list))
		for i, x := range list {
			parts[i] = x.name + " (" + x.detail + ")"
		}
		return notify.Params{Before: fmt.Sprint(e.Number), After: strings.Join(parts, ", "), Subject: e.ID}
	})
}

// planReminder tells each coach of her coachees enrolled today who have no confirmed plan for the epoch (missing, draft or submitted), and
// the office of the children whom only a coach enrols and who have none.
func (s *Service) planReminder(ctx context.Context, tx pgx.Tx, now time.Time, e catalog.Epoch) error {
	rows, err := tx.Query(ctx, `
		SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text, st.student_id::text, st.first_name || ' ' || st.last_name
		FROM student_enrollments se JOIN students st ON st.student_id = se.student_id JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN epoch_plans pl ON pl.student_id = st.student_id AND pl.epoch_id = $1::uuid
		WHERE se.active_period @> $2::date AND coalesce(pl.state, 'DRAFT') <> 'CONFIRMED'
		  AND coalesce(se.coach_user_id, c.class_teacher_user_id) IS NOT NULL
		ORDER BY 1, st.last_name, st.first_name, st.student_id`, e.ID, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return err
	}
	var groups byCoach
	var coach string
	var c coachee
	if _, err := pgx.ForEachRow(rows, []any{&coach, &c.id, &c.name}, func() error {
		groups.add(coach, c)
		return nil
	}); err != nil {
		return err
	}
	// A child whom only a coach enrols and who has none is the office's: without it nobody would hear that the plan is missing.
	rows, err = tx.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name
		FROM student_enrollments se JOIN students st ON st.student_id = se.student_id JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN epoch_plans pl ON pl.student_id = st.student_id AND pl.epoch_id = $1::uuid
		WHERE se.active_period @> $2::date AND coalesce(pl.state, 'DRAFT') <> 'CONFIRMED'
		  AND coalesce(se.coach_user_id, c.class_teacher_user_id) IS NULL AND student_enrolled_by(st.student_id, $2::date) = 'COACH'
		ORDER BY st.last_name, st.first_name, st.student_id`, e.ID, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return err
	}
	var alone []coachee
	if _, err := pgx.ForEachRow(rows, []any{&c.id, &c.name}, func() error { alone = append(alone, c); return nil }); err != nil {
		return err
	}
	if len(alone) > 0 {
		office, err := officeOf(ctx, tx, now)
		if err != nil {
			return err
		}
		for _, u := range office {
			for _, c := range alone {
				groups.add(u, c)
			}
		}
	}
	date := e.First.Format("02.01.2006")
	return s.remind(ctx, tx, now, KindPlansUnconfirmed, groups, func(list []coachee) notify.Params {
		names := make([]string, len(list))
		for i, x := range list {
			names[i] = x.name
		}
		return notify.Params{Before: fmt.Sprint(e.Number) + "|" + date, After: strings.Join(names, ", "), Message: fmt.Sprint(len(list)), Subject: e.ID}
	})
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
