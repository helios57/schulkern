package plans_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/jackc/pgx/v5"
)

// Trial at once and removal after the confirmation (slice 2F.8; REQ-CUST-ACAD-021, -008, -012; UJ-15.S28, S29, E13, UJ-16.S46,
// S47, S48, S49, E38, E39) against a clone of the fixtures.

func (w *decideWorld) convertAs(who, enrolment string) (*epochsv1.ConvertTrialResponse, error) {
	return w.svc.ConvertTrial(w.as(who), &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), StudentId: w.student, EnrolmentId: enrolment})
}

func (w *decideWorld) secretary() string {
	return w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
}

func (w *decideWorld) cancelReason(enrolment string) string {
	return w.id(`SELECT coalesce(cancel_reason, '') FROM enrolments WHERE enrolment_id = $1::uuid`, enrolment)
}

func message(err error) string { return status.Convert(err).Message() }

// UJ-15.S28: a trial is CONFIRMED at once whatever it meets: a clash, the closed window, a full offering.
func TestTrial_takesEffectAtOnce(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.students(1)[0])
	full := s.offer("Töpfern", 2, 3, 3, 1, true)
	other := s.students(2)[1]
	if _, err := s.enrol(s.as(other), full, ""); err != nil {
		t.Fatal(err)
	}
	clashing := s.offer("Zeichnen", 2, 3, 3, 0, true)
	if _, err := s.enrol(nora, clashing, ""); err != nil {
		t.Fatal(err)
	}
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Minute))
	got, err := s.trial(nora, full, "")
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || !got.Enrolment.Trial {
		t.Fatalf("a trial in a full offering after the window that clashes: %v %v", got, err)
	}
	for _, w := range []string{plans.WarnClash, plans.WarnWindowClosed} {
		found := false
		for _, x := range got.Enrolment.Warnings {
			found = found || x == w
		}
		if !found {
			t.Fatalf("the trial shows %s: %v", w, got.Enrolment.Warnings)
		}
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE status = 'PENDING'`) != 0 {
		t.Fatal("nobody has to decide a trial")
	}
}

// UJ-16.S46 UJ-16.E38: after the confirmation only the coach (and the deputy) and the school admin decide a trial.
func TestTrial_afterTheConfirmationOnlyTheCoachDecides(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 10)
	student := w.as(w.studentUser)
	kept, err := w.enrol(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	free := w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	tried, err := w.trial(student, free, "")
	if err != nil {
		t.Fatal(err)
	}
	trial := tried.Enrolment.Id
	w.confirmPlan(w.studentUser)

	secretary := w.secretary()
	// The offering's teacher and the secretary: PERMISSION_DENIED plan_confirmed; the student: FAILED_PRECONDITION plan_confirmed.
	teacher := w.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Geschichte: Entdeckungen'`)
	for _, who := range []string{teacher, secretary} {
		if _, err := w.convertAs(who, trial); code(err) != codes.PermissionDenied || message(err) != plans.ReasonPlanConfirmed {
			t.Fatalf("convert by %s: %v", who, err)
		}
		if _, err := w.withdraw(who, trial, nil); code(err) != codes.PermissionDenied || message(err) != plans.ReasonPlanConfirmed {
			t.Fatalf("withdraw by %s: %v", who, err)
		}
		own := w.teacher
		if who == secretary {
			own = secretary
		}
		if _, err := w.withdraw(own, kept.Enrolment.Id, nil); code(err) != codes.PermissionDenied || message(err) != plans.ReasonPlanConfirmed {
			t.Fatalf("withdraw a regular enrolment by %s: %v", own, err)
		}
	}
	if _, err := w.svc.ConvertTrial(student, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), EnrolmentId: trial}); code(err) != codes.FailedPrecondition ||
		message(err) != plans.ReasonPlanConfirmed {
		t.Fatalf("the student: %v", err)
	}
	if _, err := w.convertAs(w.outsider, trial); code(err) != codes.PermissionDenied || message(err) != "student" {
		t.Fatalf("a teacher with no part: %v", err)
	}
	if w.count(`SELECT count(*) FROM admin_audit_log WHERE action IN ('ENROLLED_ON_BEHALF', 'REMOVED_ON_BEHALF')`) != 0 ||
		w.noticeCount(plans.KindStaffEnrolment, w.studentUser) != 0 {
		t.Fatal("a refusal left an audit row or a notice")
	}

	// The coach enrols it definitively: the plan stays confirmed, the family, the teacher are told (never the coach).
	before := w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindStaffEnrolment)
	got, err := w.convertAs(w.coach, trial)
	if err != nil || got.Enrolment.Trial || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED ||
		got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED || got.Plan.TrialTenths != 0 || got.Plan.TotalTenths == 0 {
		t.Fatalf("the coach converts: %v %v", got, err)
	}
	if w.noticeCount(plans.KindStaffEnrolment, w.studentUser) != 1 || w.noticeCount(plans.KindStaffEnrolment, teacher) != 1 ||
		w.noticeCount(plans.KindStaffEnrolment, w.coach) != 0 {
		t.Fatal("who is told")
	}
	for _, g := range w.guardians() {
		if w.noticeCount(plans.KindStaffEnrolment, g) != 1 {
			t.Fatalf("guardian %s", g)
		}
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindStaffEnrolment) - before; n != 2+len(w.guardians()) {
		t.Fatalf("%d notices, nobody else is told", n)
	}
	if w.auditRows("ENROLLED_ON_BEHALF") != 1 {
		t.Fatal("one audit row")
	}
	// Twice is no trial any more.
	if _, err := w.convertAs(w.coach, trial); code(err) != codes.FailedPrecondition || message(err) != "not_trial" {
		t.Fatalf("again: %v", err)
	}
}

// UJ-16.S47 UJ-16.E39: before the confirmation the offering's teacher removes a trial; it disappears entirely.
func TestTrial_removedEntirelyByTheTeacherBeforeTheConfirmation(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	tried, err := w.trial(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	trial := tried.Enrolment.Id
	// Another teacher and the secretary have no say.
	for _, who := range []string{w.outsider, w.secretary()} {
		if _, err := w.withdraw(who, trial, nil); code(err) != codes.PermissionDenied {
			t.Fatalf("withdraw by %s: %v", who, err)
		}
	}
	// After the window, still without a warning, a request or a reason.
	_, closes := w.closes()
	w.clock.Set(closes.Add(48 * time.Hour))
	got, err := w.withdraw(w.teacher, trial, nil)
	if err != nil || len(got.Warnings) != 0 || got.Requested || len(got.Plan.Enrolments) != 0 {
		t.Fatalf("the teacher removes the trial: %v %v", got, err)
	}
	if w.cancelReason(trial) != "REMOVED" {
		t.Fatal("cancel_reason REMOVED, never WITHDRAWN")
	}
	if w.noticeCount(plans.KindStaffEnrolment, w.studentUser) != 1 || w.noticeCount(plans.KindStaffEnrolment, w.coach) != 1 ||
		w.noticeCount(plans.KindStaffEnrolment, w.teacher) != 0 {
		t.Fatal("the student and the coach are told, not the teacher who did it")
	}
	if w.auditRows("REMOVED_ON_BEHALF") != 1 || w.count(`SELECT count(*) FROM override_requests`) != 0 {
		t.Fatal("one audit row and no request")
	}
	// The same call again finds nothing.
	if _, err := w.withdraw(w.teacher, trial, nil); code(err) == codes.OK {
		t.Fatal("removed twice")
	}
}

// UJ-16.S48: the coach removes from a confirmed plan at once, the warning is a hint; the school admin gets the warning first.
func TestWithdraw_coachBelowTheMinimumRemovesAtOnce(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	held, err := w.enrol(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	w.confirmPlan(w.studentUser)
	got, err := w.withdraw(w.coach, held.Enrolment.Id, nil)
	if err != nil || len(got.Warnings) != 1 || got.Warnings[0] != plans.WarnWorkloadLow || got.MinTenths == 0 || got.TotalTenths >= got.MinTenths ||
		len(got.Plan.Enrolments) != 0 || got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("the coach's removal: %v %v", got, err)
	}
	if w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF' AND NOT override AND coalesce(reason, '') = ''`) != 1 ||
		w.count(`SELECT count(*) FROM admin_audit_log WHERE override AND action = 'REMOVED_ON_BEHALF'`) != 0 {
		t.Fatal("one audit row without a reason and without an override")
	}
	if w.cancelReason(held.Enrolment.Id) != "REMOVED" && w.cancelReason(held.Enrolment.Id) != "WITHDRAWN" {
		t.Fatal("removed")
	}
	if w.noticeCount(plans.KindStaffEnrolment, w.studentUser) != 1 || w.noticeCount(plans.KindStaffEnrolment, w.teacher) != 1 {
		t.Fatal("the student and the teacher are told")
	}
}

// UJ-16.S46: the coach's deputy decides a trial of the coach's coachee during her period, and only then.
func TestTrial_deputyDecidesDuringHerPeriod(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	tried, err := w.trial(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	w.confirmPlan(w.studentUser)
	w.mustExec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, daterange('2026-10-20', '2026-10-25', '[]'), $3)`,
		w.coach, w.outsider, w.clock.Now())
	if _, err := w.convertAs(w.outsider, tried.Enrolment.Id); code(err) != codes.PermissionDenied {
		t.Fatalf("before her period: %v", err)
	}
	w.clock.Set(time.Date(2026, 10, 21, 9, 0, 0, 0, clock.Zurich))
	if got, err := w.convertAs(w.outsider, tried.Enrolment.Id); err != nil || got.Enrolment.Trial || got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("during her period: %v %v", got, err)
	}
}

// A confirmation that commits first wins over a teacher's decision on the same plan: the plan lock is shared, and the state is read under it.
func TestTrial_teacherAndConfirmationShareThePlanLock(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	tried, err := w.trial(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM epoch_plans WHERE student_id = $1::uuid FOR UPDATE`, w.student); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var denied error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, denied = w.withdraw(w.teacher, tried.Enrolment.Id, nil)
	}()
	// The teacher's call waits for the plan: a backend is blocked on a lock.
	testfx.Eventually(t, "the teacher's call waits for the plan lock", func() bool {
		return w.count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0
	})
	if _, err := tx.Exec(ctx, `UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, w.student); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if code(denied) != codes.PermissionDenied || message(denied) != plans.ReasonPlanConfirmed {
		t.Fatalf("the plan was confirmed before the teacher got the lock: %v", denied)
	}
	if w.cancelReason(tried.Enrolment.Id) != "" {
		t.Fatal("the trial was removed")
	}
}

// The two reminders go out once per epoch (the plan reminder seven days before the epoch, the trial reminder after its first week),
// to the coach and her deputy only, and change no plan (REQ-CUST-ACAD-012, REQ-CUST-ACAD-021).
//
// @UJ-16.S49
func TestCoachReminders(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	ctx := context.Background()
	student := w.as(w.studentUser)
	tried, err := w.trial(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	// A second trial that is decided before the reminder is not listed.
	free := w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	decided, err := w.trial(student, free, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.convertAs(w.coach, decided.Enrolment.Id); err != nil {
		t.Fatal(err)
	}
	epoch, _ := w.closes()
	e, err := catalog.Get(ctx, w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.ScheduleReminders(ctx, w.pool, w.clock.Now(), epoch, e.Dates); err != nil {
		t.Fatal(err)
	}
	w.mustExec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, daterange($3::date, $4::date, '[]'), $5)`,
		w.coach, w.outsider, catalog.PlanReminderAt(e.Dates).Format(time.DateOnly), catalog.TrialReminderAt(e.Dates).Format(time.DateOnly), w.clock.Now())
	r := jobs.NewRunner(w.pool, w.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.Register(catalog.JobTrialReminder, w.svc.TrialReminderJob)
	r.Register(catalog.JobPlanReminder, w.svc.PlanReminderJob)
	run := func(at time.Time) {
		w.clock.Set(at)
		if _, err := r.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	mentions := func(kind, user, text string) int {
		return w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND position(convert_to($3, 'UTF8') in payload) > 0`, kind, user, text)
	}
	name := w.id(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, w.student)
	planBefore := w.id(`SELECT coalesce(string_agg(plan_id::text || state, ','), '') FROM epoch_plans`)

	// Seven days before the epoch: one notice to the coach and to her deputy (the plan is a draft), nobody else.
	week := catalog.PlanReminderAt(e.Dates)
	run(week.Add(6 * time.Hour))
	for _, who := range []string{w.coach, w.outsider} {
		if w.noticeCount(plans.KindPlansUnconfirmed, who) != 1 || mentions(plans.KindPlansUnconfirmed, who, name) != 1 {
			t.Fatalf("%s: the notice of unconfirmed plans", who)
		}
	}
	for _, who := range append(w.guardians(), w.studentUser) {
		if w.noticeCount(plans.KindPlansUnconfirmed, who) != 0 || w.noticeCount(plans.KindTrialUndecided, who) != 0 {
			t.Fatalf("%s is told, nobody else should be", who)
		}
	}
	run(week.Add(30 * time.Hour))
	if w.noticeCount(plans.KindPlansUnconfirmed, w.coach) != 1 || w.noticeCount(plans.KindPlansUnconfirmed, w.outsider) != 1 {
		t.Fatal("a second reminder")
	}
	// A confirmed plan is not listed: confirm it and run the reminder of another epoch? The plan is confirmed after the run, so
	// the epoch's reminder does not come again and nothing changes.
	w.confirmPlan(w.studentUser)
	if got := w.id(`SELECT coalesce(string_agg(plan_id::text || state, ','), '') FROM epoch_plans`); got == planBefore {
		t.Fatal("the plan is confirmed now")
	}

	// After the first week: the trial nobody decided, once; the decided one is not in it.
	after := catalog.TrialReminderAt(e.Dates)
	run(after.Add(6 * time.Hour))
	title := w.id(`SELECT title FROM modules WHERE module_id = (SELECT module_id FROM module_offerings WHERE offering_id = $1::uuid)`, w.offering)
	for _, who := range []string{w.coach, w.outsider} {
		if w.noticeCount(plans.KindTrialUndecided, who) != 1 || mentions(plans.KindTrialUndecided, who, title) != 1 || mentions(plans.KindTrialUndecided, who, "Geschichte") != 0 {
			t.Fatalf("%s: the notice of the undecided trial", who)
		}
	}
	run(after.Add(30 * time.Hour))
	if w.noticeCount(plans.KindTrialUndecided, w.coach) != 1 || w.noticeCount(plans.KindTrialUndecided, w.studentUser) != 0 {
		t.Fatal("a second trial reminder")
	}
	if w.count(`SELECT count(*) FROM epoch_reminders WHERE epoch_id = $1::uuid`, epoch) != 2 {
		t.Fatal("each reminder is recorded once")
	}
	// A late decision stays possible, without a warning.
	if got, err := w.withdraw(w.coach, tried.Enrolment.Id, nil); err != nil || len(got.Warnings) != 0 {
		t.Fatalf("a later decision: %v %v", got, err)
	}
	// A job for dates that moved since, or queued a second time, reminds nobody again.
	payload := jobPayload(t, w.site, epoch, week)
	if err := jobs.Enqueue(ctx, w.pool, w.clock.Now(), jobs.New{Feature: "epochs", Kind: catalog.JobPlanReminder, Payload: payload, IdempotencyKey: "again"}); err != nil {
		t.Fatal(err)
	}
	run(w.clock.Now().Add(time.Hour))
	if w.noticeCount(plans.KindPlansUnconfirmed, w.coach) != 1 {
		t.Fatal("reminded twice for the same epoch")
	}
}

// Epochs that existed before the reminders were built get theirs from the one backfill job a start of the feature queues, exactly once.
func TestCoachReminders_backfillForExistingEpochs(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	reminders := `SELECT count(*) FROM background_jobs WHERE kind IN ('epochs.trial_reminder', 'epochs.plan_reminder')`
	// An epoch saved before: nothing queued for it.
	s.mustExec(`DELETE FROM background_jobs WHERE kind IN ('epochs.trial_reminder', 'epochs.plan_reminder')`)
	// Every start of the feature asks for the backfill; the key makes it one job.
	for i := 0; i < 2; i++ {
		if err := catalog.EnqueueRemindersBackfill(ctx, s.pool, s.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED'`, catalog.JobRemindersBackfill) != 1 {
		t.Fatal("the backfill is queued once")
	}
	want := 0
	rows, err := s.pool.Query(ctx, `SELECT epoch_id::text FROM epochs`)
	if err != nil {
		t.Fatal(err)
	}
	epochs, _ := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, id := range epochs {
		d := mustDates(t, s, id)
		for _, at := range []time.Time{catalog.TrialReminderAt(d), catalog.PlanReminderAt(d)} {
			if at.After(s.clock.Now()) {
				want++
			}
		}
	}
	if want == 0 {
		t.Fatal("the fixtures hold no epoch with a reminder ahead")
	}
	r := jobs.NewRunner(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.Register(catalog.JobRemindersBackfill, s.svc.RemindersBackfillJob)
	for i := 0; i < 2; i++ {
		if _, err := r.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
		if got := s.count(reminders); got != want {
			t.Fatalf("run %d: %d reminder jobs, want %d", i+1, got, want)
		}
	}
	// Run by hand again: the keys make it a no-op.
	if err := s.svc.RemindersBackfillJob(ctx, jobs.Job{}); err != nil || s.count(reminders) != want {
		t.Fatalf("a rerun adds nothing: %v", err)
	}
}
