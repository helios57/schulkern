package plans_test

import (
	"context"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The texts of the two coach reminders in every locale: the list of the trials, one plan and several plans, with the link to the coach's page.
func TestCoachReminderRenderers(t *testing.T) {
	t.Parallel()
	r := plans.CoachReminderRenderers()
	for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
		trial := r[plans.KindTrialUndecided].Render(l, notify.View{Params: notify.Params{Before: "2", After: "Jonas Flury (Handarbeit)", Subject: "e1"}, RelatedID: "s1"})
		if !strings.Contains(trial.What, "Jonas Flury (Handarbeit)") || trial.Link != "/coachees?epoch=e1&student=s1" {
			t.Fatalf("%s: %+v", l, trial)
		}
		many := r[plans.KindPlansUnconfirmed].Render(l, notify.View{Params: notify.Params{Before: "2|26.10.2026", After: "A, B, C", Message: "3", Subject: "e1"}})
		one := r[plans.KindPlansUnconfirmed].Render(l, notify.View{Params: notify.Params{Before: "2|26.10.2026", After: "A", Message: "1", Subject: "e1"}})
		if !strings.Contains(many.What, "26.10.2026") || !strings.Contains(many.What, "3") || many.What == one.What || many.Link != "/coachees?epoch=e1" {
			t.Fatalf("%s: %+v %+v", l, many, one)
		}
	}
	if got := r[plans.KindPlansUnconfirmed].Render(i18n.DeCH, notify.View{Params: notify.Params{Before: "2|26.10.2026", After: "Nora Keller, Jonas Flury, Luca Bianchi", Message: "3", Subject: "e1"}}).What; got !=
		"Epoche 2 beginnt am 26.10.2026. Noch nicht bestätigt: 3 Pläne (Nora Keller, Jonas Flury, Luca Bianchi)." {
		t.Fatal(got)
	}
}

// A reminder job for a payload that cannot be read, for an epoch that is gone and for dates that moved since does nothing.
func TestCoachReminders_staleJobsDoNothing(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	ctx := context.Background()
	epoch, _ := w.closes()
	e, err := catalog.Get(ctx, w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	at := catalog.PlanReminderAt(e.Dates)
	w.clock.Set(at.Add(time.Hour))
	for name, payload := range map[string][]byte{
		"unreadable": {0xff},
		"gone":       jobPayload(t, w.site, "00000000-0000-0000-0000-000000000000", at),
		"moved":      jobPayload(t, w.site, epoch, at.Add(24*time.Hour)),
	} {
		if err := w.svc.PlanReminderJob(ctx, jobs.Job{Payload: payload}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := w.svc.TrialReminderJob(ctx, jobs.Job{Payload: payload}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if w.count(`SELECT count(*) FROM epoch_reminders`) != 0 || w.count(`SELECT count(*) FROM notifications WHERE kind LIKE 'epochs.%unconfirmed' OR kind = 'epochs.trial_undecided'`) != 0 {
		t.Fatal("a stale job reminded somebody")
	}
	// A plan reminder on the first day of the epoch is too late: nothing goes out and nothing is recorded.
	w.clock.Set(e.First.Add(9 * time.Hour))
	if err := w.svc.PlanReminderJob(ctx, jobs.Job{Payload: jobPayload(t, w.site, epoch, at)}); err != nil || w.count(`SELECT count(*) FROM epoch_reminders`) != 0 {
		t.Fatalf("too late: %v", err)
	}
}

// ConvertTrial and Withdraw refuse what is no request, and a removal that takes no WS away (a pending enrolment) is no workload warning.
func TestTrial_refusalsAndNoWorkloadWarningForAPendingEnrolment(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	if _, err := w.svc.ConvertTrial(student, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), EnrolmentId: key(), StudentId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad student ID: %v", err)
	}
	if _, err := w.svc.ConvertTrial(student, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), EnrolmentId: key(), StudentId: key()}); code(err) != codes.PermissionDenied && code(err) != codes.NotFound {
		t.Fatalf("another student: %v", err)
	}
	// A confirmed plan with a pending enrolment (it waits, holds no WS): the coach removes it without any warning.
	w.rule(w.offering)
	pending, err := w.enrol(student, w.offering, "")
	if err != nil || pending.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING {
		t.Fatalf("a pending enrolment: %v %v", pending, err)
	}
	w.confirmPlan(w.studentUser)
	got, err := w.withdraw(w.coach, pending.Enrolment.Id, nil)
	if err != nil || len(got.Warnings) != 0 || len(got.Plan.Enrolments) != 0 {
		t.Fatalf("a pending enrolment goes without a warning: %v %v", got, err)
	}
}

// A removal that leaves the total at or above the minimum of an individual target is no workload warning, also for the school admin; the
// secretary decides no trial, before or after the confirmation.
func TestWithdraw_aboveTheMinimumIsNoWarningAndTheSecretaryDecidesNoTrial(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	kept, err := w.enrol(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	free := w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	other, err := w.enrol(student, free, "")
	if err != nil {
		t.Fatal(err)
	}
	extra := w.offer("Zeichnen", 3, 1, 1, 0, true)
	tried, err := w.trial(student, extra, "")
	if err != nil {
		t.Fatal(err)
	}
	// Before the confirmation the secretary decides no trial.
	secretary := w.secretary()
	if _, err := w.convertAs(secretary, tried.Enrolment.Id); code(err) != codes.PermissionDenied || message(err) != "student" {
		t.Fatalf("the secretary before the confirmation: %v", err)
	}
	if _, err := w.withdraw(secretary, tried.Enrolment.Id, nil); code(err) != codes.PermissionDenied {
		t.Fatalf("the secretary withdraws a trial: %v", err)
	}
	w.mustExec(`UPDATE epoch_plans SET target_min_ws = 0.1, target_individual = true WHERE student_id = $1::uuid`, w.student)
	w.confirmPlan(w.studentUser)
	got, err := w.withdraw(w.admin, kept.Enrolment.Id, func(r *epochsv1.WithdrawRequest) { r.StudentId = w.student })
	if err != nil || len(got.Warnings) != 0 || got.MinTenths != 0 {
		t.Fatalf("above the minimum: %v %v", got, err)
	}
	if got, err := w.withdraw(w.coach, other.Enrolment.Id, nil); err != nil || len(got.Warnings) != 1 || got.Warnings[0] != plans.WarnWorkloadLow {
		t.Fatalf("now below it: %v %v", got, err)
	}
}

// A write that fails in the middle of a trial decision, a removal or a reminder is INTERNAL (or a job error) and leaves everything as it was.
func TestTrialCoach_failingWrites(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	ctx := context.Background()
	student := w.as(w.studentUser)
	tried, err := w.trial(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ table, op string }{{"enrolments", "UPDATE"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"}} {
		undo := w.plant(c.table, c.op)
		if _, err := w.withdraw(w.teacher, tried.Enrolment.Id, nil); code(err) != codes.Internal {
			t.Errorf("a teacher removes a trial with %s %s failing: %v", c.table, c.op, err)
		}
		if _, err := w.convertAs(w.coach, tried.Enrolment.Id); code(err) != codes.Internal {
			t.Errorf("the coach converts with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if w.cancelReason(tried.Enrolment.Id) != "" {
		t.Fatal("a failed removal left a mark")
	}

	// The reminders: a failing record, a failing notice and a failing backfill are errors for the runner to retry.
	epoch, _ := w.closes()
	e, err := catalog.Get(ctx, w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Set(catalog.PlanReminderAt(e.Dates).Add(time.Hour))
	payload := jobPayload(t, w.site, epoch, catalog.PlanReminderAt(e.Dates))
	for _, c := range []struct{ table, op string }{{"epoch_reminders", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"}} {
		undo := w.plant(c.table, c.op)
		if err := w.svc.PlanReminderJob(ctx, jobs.Job{Payload: payload}); err == nil {
			t.Errorf("a plan reminder with %s failing was fine", c.table)
		}
		undo()
	}
	if w.count(`SELECT count(*) FROM epoch_reminders`) != 0 {
		t.Fatal("a failed reminder was recorded")
	}
	undo := w.plant("background_jobs", "INSERT")
	if err := w.svc.RemindersBackfillJob(ctx, jobs.Job{}); err == nil {
		t.Error("a backfill with failing jobs was fine")
	}
	undo()
}

// The participant list tells who may decide a trial row: the offering's teacher while the plan is not confirmed, the coach and the school
// admin always, no other teacher (UJ-16.E38, E39).
func TestTeacherOffering_trialRowsCarryWhoDecides(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	tried, err := w.trial(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	row := func(who string) *epochsv1.OfferingParticipant {
		t.Helper()
		got, err := plans.NewTeacherService(w.svc).GetTeacherOffering(w.as(who), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.offering})
		if err != nil || len(got.Participants) != 1 {
			t.Fatalf("%s: %v %v", who, got, err)
		}
		return got.Participants[0]
	}
	if r := row(w.teacher); !r.Trial || !r.CanDecideTrial || r.PlanConfirmed || r.EnrolmentId != tried.Enrolment.Id {
		t.Fatalf("the offering's teacher before the confirmation: %v", r)
	}
	if r := row(w.coach); !r.CanDecideTrial {
		t.Fatalf("the coach: %v", r)
	}
	if r := row(w.admin); !r.CanDecideTrial {
		t.Fatalf("the school admin: %v", r)
	}
	if r := row(w.outsider); r.CanDecideTrial {
		t.Fatalf("another teacher reads only: %v", r)
	}
	w.confirmPlan(w.studentUser)
	if r := row(w.teacher); r.CanDecideTrial || !r.PlanConfirmed {
		t.Fatalf("the offering's teacher after the confirmation: %v", r)
	}
	if r := row(w.coach); !r.CanDecideTrial || !r.PlanConfirmed {
		t.Fatalf("the coach after the confirmation: %v", r)
	}
	if r := row(w.admin); !r.CanDecideTrial {
		t.Fatalf("the school admin after the confirmation: %v", r)
	}
	// GetPlan tells the same for the plan as a whole.
	plan, err := w.svc.GetPlan(w.as(w.studentUser), &epochsv1.GetPlanRequest{})
	if err != nil || plan.CanDecideTrial {
		t.Fatalf("the student after the confirmation: %v %v", plan, err)
	}
	if plan, err := w.svc.GetPlan(w.as(w.coach), &epochsv1.GetPlanRequest{StudentId: w.student}); err != nil || !plan.CanDecideTrial {
		t.Fatalf("the coach: %v %v", plan, err)
	}
}

// The student takes her own trial back at any time without a warning (a change of her own, nobody is told), and the teacher of a limited
// offering turns another trial definitively: her own warning (the closed window) is accepted and the place is asked for or taken.
func TestTrial_studentRemovesAndTeacherConvertsInALimitedOffering(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 5)
	student := w.as(w.studentUser)
	tried, err := w.trial(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	_, closes := w.closes()
	w.clock.Set(closes.Add(time.Hour))
	got, err := w.svc.Withdraw(student, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: tried.Enrolment.Id})
	if err != nil || len(got.Warnings) != 0 || len(got.Plan.Enrolments) != 0 || w.cancelReason(tried.Enrolment.Id) != "REMOVED" {
		t.Fatalf("the student removes her trial: %v %v", got, err)
	}
	if w.noticeCount(plans.KindStaffEnrolment, w.coach) != 0 || w.noticeCount(plans.KindStaffEnrolment, w.teacher) != 0 {
		t.Fatal("her own change tells nobody")
	}
	w.clock.Set(closes.Add(-time.Hour))
	again, err := w.trial(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Set(closes.Add(time.Hour))
	conv, err := w.convertAs(w.teacher, again.Enrolment.Id)
	if err != nil || conv.Enrolment.Trial || conv.Enrolment.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING {
		t.Fatalf("the teacher turns the trial: %v %v", conv, err)
	}
	if w.auditRows("ENROLLED_ON_BEHALF") != 1 {
		t.Fatal("one audit row")
	}
}

// A write that fails in a removal from a confirmed plan (the coach's, the school admin's with a reason) or in a student's own trial is
// INTERNAL and leaves the enrolment where it was.
func TestTrialCoach_failingWritesOfRemovals(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	held, err := w.enrol(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	free := w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	tried, err := w.trial(student, free, "")
	if err != nil {
		t.Fatal(err)
	}
	undo := w.plant("enrolments", "UPDATE")
	if _, err := w.svc.Withdraw(student, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: tried.Enrolment.Id}); code(err) != codes.Internal {
		t.Errorf("the student removes her trial with the update failing: %v", err)
	}
	undo()
	w.confirmPlan(w.studentUser)
	for _, c := range []struct{ table, op string }{{"enrolments", "UPDATE"}, {"notifications", "INSERT"}, {"admin_audit_log", "INSERT"}, {"domain_events", "INSERT"}} {
		undo := w.plant(c.table, c.op)
		if _, err := w.withdraw(w.coach, held.Enrolment.Id, nil); code(err) != codes.Internal {
			t.Errorf("the coach removes with %s %s failing: %v", c.table, c.op, err)
		}
		if _, err := w.withdraw(w.admin, held.Enrolment.Id, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "besprochen" }); code(err) != codes.Internal {
			t.Errorf("the admin removes with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if w.cancelReason(held.Enrolment.Id) != "" || w.cancelReason(tried.Enrolment.Id) != "" {
		t.Fatal("a failed removal left a mark")
	}
}

// A student's own conversion with a wrong alternative or a failing write is refused or INTERNAL and leaves the trial as it was.
func TestTrial_conversionFailures(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 5)
	student := w.as(w.studentUser)
	tried, err := w.trial(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.ConvertTrial(student, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), EnrolmentId: tried.Enrolment.Id, AlternativeOfferingId: key()}); code(err) != codes.InvalidArgument {
		t.Fatalf("a wrong alternative: %v", err)
	}
	// A submitted plan: the student's change returns it to a draft and tells the coach, which can fail too.
	if _, err := w.svc.SubmitPlan(student, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ table, op string }{{"enrolments", "UPDATE"}, {"epoch_plans", "UPDATE"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"}} {
		undo := w.plant(c.table, c.op)
		if _, err := w.svc.ConvertTrial(student, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), EnrolmentId: tried.Enrolment.Id}); code(err) != codes.Internal {
			t.Errorf("the student converts with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if got, err := w.svc.ConvertTrial(student, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), EnrolmentId: tried.Enrolment.Id}); err != nil || got.Enrolment.Trial {
		t.Fatalf("converted after the failures: %v %v", got, err)
	}
}

// The student's own removal of a trial from a submitted plan returns it to a draft; a failing write there is INTERNAL and changes nothing.
func TestTrial_studentRemovalFromASubmittedPlanFails(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	tried, err := w.trial(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SubmitPlan(student, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ table, op string }{{"epoch_plans", "UPDATE"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"}} {
		undo := w.plant(c.table, c.op)
		if _, err := w.svc.Withdraw(student, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: tried.Enrolment.Id}); code(err) != codes.Internal {
			t.Errorf("with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if w.cancelReason(tried.Enrolment.Id) != "" {
		t.Fatal("a failed removal left a mark")
	}
	if _, err := w.svc.Withdraw(student, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: tried.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
}

// A coach whose coachees all have a confirmed plan gets no reminder, and a coach with an undecided trial after the first week gets it
// listed per student; a trial of another coach's coachee is not in hers.
func TestCoachReminders_onlyWhereSomethingIsOpen(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	ctx := context.Background()
	epoch, _ := w.closes()
	tried, err := w.trial(w.as(w.studentUser), w.offering, "")
	if err != nil || tried.Enrolment.Id == "" {
		t.Fatal(err)
	}
	// Every coachee of the coach has a confirmed plan for the epoch.
	w.mustExec(`INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at)
		SELECT se.student_id, $2::uuid, 'CONFIRMED', 16, 18, $3, $3
		FROM student_enrollments se JOIN classes c USING (class_id)
		WHERE coalesce(se.coach_user_id, c.class_teacher_user_id) = $1::uuid
		ON CONFLICT (student_id, epoch_id) DO UPDATE SET state = 'CONFIRMED'`, w.coach, epoch, w.clock.Now())
	e, err := catalog.Get(ctx, w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.ScheduleReminders(ctx, w.pool, w.clock.Now(), epoch, e.Dates); err != nil {
		t.Fatal(err)
	}
	r := jobs.NewRunner(w.pool, w.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.Register(catalog.JobTrialReminder, w.svc.TrialReminderJob)
	r.Register(catalog.JobPlanReminder, w.svc.PlanReminderJob)
	w.clock.Set(catalog.PlanReminderAt(e.Dates).Add(time.Hour))
	if _, err := r.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if w.noticeCount(plans.KindPlansUnconfirmed, w.coach) != 0 {
		t.Fatal("a coach with only confirmed plans is reminded")
	}
	if w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindPlansUnconfirmed) == 0 {
		t.Fatal("the other coaches are reminded")
	}
	// Her coachee's trial from before: after the first week it is told once.
	w.clock.Set(catalog.TrialReminderAt(e.Dates).Add(time.Hour))
	if _, err := r.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if w.noticeCount(plans.KindTrialUndecided, w.coach) != 1 || w.noticeCount(plans.KindTrialUndecided, w.outsider) != 0 {
		t.Fatal("only the coach of the student is told of her trial")
	}
}

// A child without a coach: her family cannot enrol her definitively after the window (REQ-CUST-ACAD-008), so the school admins, who can, hear of
// each of her undecided trials with the way to its offering, also one who is a teacher; the secretary, who cannot, does not. No notice of the
// reminders shows an ID.
func TestCoachReminders_aTrialWithoutACoach(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	ctx := context.Background()
	epoch, _ := w.closes()
	free := w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	for _, o := range []string{w.offering, free} {
		if _, err := w.trial(w.as(w.studentUser), o, ""); err != nil {
			t.Fatal(err)
		}
	}
	e, err := catalog.Get(ctx, w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	at := catalog.TrialReminderAt(e.Dates)
	w.clock.Set(at.Add(time.Hour))
	registry := notify.NewRegistry()
	for kind, r := range plans.CoachReminderRenderers() {
		registry.Register(kind, r)
	}
	remind := func() {
		t.Helper()
		if err := w.svc.TrialReminderJob(ctx, jobs.Job{Payload: jobPayload(t, w.site, epoch, at)}); err != nil {
			t.Fatal(err)
		}
	}
	list := func(user string, roles authz.Role) (links []string) {
		t.Helper()
		entries, _, err := notify.NewReader(registry).List(ctx, w.pool, authz.Subject{UserID: user, Roles: roles}, catalog.Day(w.clock.Now()), i18n.DeCH, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range entries {
			if n.Message != "" || anID.MatchString(n.What) {
				t.Errorf("%s shows an ID or a message nobody wrote: %q %q", n.Kind, n.What, n.Message)
			}
			links = append(links, n.Link)
		}
		slices.Sort(links)
		return links
	}

	// With a coach: her one notice, also with a single trial, and nothing to the school admins.
	undo := `UPDATE enrolments SET trial = $2 WHERE offering_id = $1::uuid`
	w.mustExec(undo, free, false)
	remind()
	if got := list(w.coach, authz.RoleTeacher); !slices.Equal(got, []string{"/coachees?epoch=" + epoch + "&student=" + w.student}) {
		t.Fatalf("the coach is led to %q", got)
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindTrialAlone); n != 0 {
		t.Fatalf("%d notices to the school admins of a child with a coach", n)
	}

	// Without one: each school admin gets one notice per trial, also one who is a teacher.
	w.mustExec(undo, free, true)
	w.mustExec(`DELETE FROM epoch_reminders`)
	w.mustExec(`DELETE FROM notifications WHERE kind = $1`, plans.KindTrialUndecided)
	w.mustExec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, w.student)
	w.mustExec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_id IN (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid)`, w.student)
	remind()
	want := []string{"/modules/offering/" + w.offering, "/modules/offering/" + free}
	slices.Sort(want)
	for _, roles := range []authz.Role{authz.RoleSchoolAdmin, authz.RoleSchoolAdmin | authz.RoleTeacher} {
		if got := list(w.admin, roles); !slices.Equal(got, want) {
			t.Fatalf("the school admin (%v) is led to %q, want %q", roles, got, want)
		}
	}
	admins := w.count(`SELECT count(*) FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE'`, int32(authz.RoleSchoolAdmin))
	told := w.count(`SELECT count(*) FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1 AND u.roles & $2 <> 0`, plans.KindTrialAlone, int32(authz.RoleSchoolAdmin))
	if all := w.count(`SELECT count(*) FROM notifications WHERE kind IN ($1, $2)`, plans.KindTrialAlone, plans.KindTrialUndecided); admins == 0 || told != 2*admins || all != told {
		t.Fatalf("%d notices, %d to the %d school admins", all, told, admins)
	}
	// A notice that cannot be written is an error for the runner to retry.
	w.mustExec(`DELETE FROM epoch_reminders`)
	defer w.plant("notifications", "INSERT")()
	if err := w.svc.TrialReminderJob(ctx, jobs.Job{Payload: jobPayload(t, w.site, epoch, at)}); err == nil {
		t.Fatal("a reminder with failing notices was fine")
	}
}

// anID is a UUID in a text.
var anID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-`)

// After the window the coach removes from a confirmed plan at once and without a reason (owner, 2026-12-18): the change is recorded as any
// removal on behalf, it is no override, and the hint WORKLOAD_LOW comes only when the total falls below the minimum.
func TestWithdraw_coachAfterTheWindowRemovesWithoutAReason(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	first, err := w.enrol(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.enrol(student, w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true), "")
	if err != nil {
		t.Fatal(err)
	}
	w.mustExec(`UPDATE epoch_plans SET target_min_ws = 0.1, target_individual = true WHERE student_id = $1::uuid`, w.student)
	w.confirmPlan(w.studentUser)
	_, closes := w.closes()
	w.clock.Set(closes.Add(time.Hour))

	// Above the minimum: removed at once, no warning at all.
	got, err := w.withdraw(w.coach, first.Enrolment.Id, nil)
	if err != nil || len(got.Warnings) != 0 || len(got.Plan.Enrolments) != 1 || got.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("the coach after the window: %v %v", got, err)
	}
	// Below it: removed at once too, with the hint.
	got, err = w.withdraw(w.coach, second.Enrolment.Id, nil)
	if err != nil || len(got.Warnings) != 1 || got.Warnings[0] != plans.WarnWorkloadLow || len(got.Plan.Enrolments) != 0 {
		t.Fatalf("below the minimum after the window: %v %v", got, err)
	}
	if w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF' AND NOT override AND coalesce(reason, '') = ''`) != 2 ||
		w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF' AND override`) != 0 {
		t.Fatal("two audit rows without a reason and no override")
	}
	if w.noticeCount(plans.KindStaffEnrolment, w.studentUser) != 2 {
		t.Fatal("the student is told of both removals")
	}
}

// A definitive enrolment removed while its epoch runs ends as WITHDRAWN (*abgebrochen*), one removed before the epoch as REMOVED, and a trial
// is always REMOVED (REQ-CUST-ACAD-021; UJ-16.S47, S48).
func TestWithdraw_causeFollowsTheEpoch(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	before, err := w.enrol(student, w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	running, err := w.enrol(student, w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true), "")
	if err != nil {
		t.Fatal(err)
	}
	trial, err := w.trial(student, w.offer("Zeichnen", 3, 1, 1, 0, true), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.withdraw(w.studentUser, before.Enrolment.Id, nil); err != nil {
		t.Fatal(err)
	}
	if w.cancelReason(before.Enrolment.Id) != "REMOVED" {
		t.Fatal("before the epoch: REMOVED")
	}
	epoch, _ := w.closes()
	e, err := catalog.Get(context.Background(), w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Set(e.First.Add(9 * time.Hour))
	// Her plan is not confirmed, so the window rule asks the coach for a reason.
	if _, err := w.withdraw(w.coach, running.Enrolment.Id, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "besprochen" }); err != nil {
		t.Fatal(err)
	}
	if _, err := w.withdraw(w.coach, trial.Enrolment.Id, nil); err != nil {
		t.Fatal(err)
	}
	if w.cancelReason(running.Enrolment.Id) != "WITHDRAWN" || w.cancelReason(trial.Enrolment.Id) != "REMOVED" {
		t.Fatalf("while the epoch runs: %s and %s", w.cancelReason(running.Enrolment.Id), w.cancelReason(trial.Enrolment.Id))
	}
}

// REQ-CUST-ACAD-021, DATA-MODEL (enrolments): while the epoch runs only a held place ends as WITHDRAWN. An entry that waited (PENDING,
// WAITLISTED) never took part and ends as REMOVED, and a pick that replaces a held place withdraws it as a removal does.
func TestCause_onlyAHeldPlaceIsWithdrawn(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	student := w.as(w.studentUser)
	pending := w.pending(w.studentUser)
	take := func(offering string) string {
		t.Helper()
		got, err := w.enrol(student, offering, "")
		if err != nil {
			t.Fatal(err)
		}
		return got.Enrolment.Id
	}
	waiting := take(w.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true))
	w.exec(`UPDATE enrolments SET status = 'WAITLISTED' WHERE enrolment_id = $1::uuid`, waiting)
	held := take(w.offer("Zeichnen", 3, 1, 1, 0, true))
	asked := take(w.offer("Holzwerkstatt II", 4, 1, 1, 0, true))
	w.exec(`UPDATE enrolments SET status = 'PENDING', warnings = '{RULE_AGREEMENT}' WHERE enrolment_id = $1::uuid`, asked)
	other, third := w.offer("Theater", 3, 2, 2, 0, true), w.offer("Geometrie: Dreiecke", 4, 2, 2, 0, true)

	// The epoch has begun and its window is still open.
	epoch, _ := w.closes()
	e, err := catalog.Get(context.Background(), w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	w.exec(`UPDATE epochs SET enrolment_window = tstzrange(lower(enrolment_window), $2) WHERE epoch_id = $1::uuid`, epoch, e.First.Add(72*time.Hour))
	w.clock.Set(e.First.Add(9 * time.Hour))
	for _, id := range []string{pending, waiting} {
		if _, err := w.withdraw(w.studentUser, id, nil); err != nil {
			t.Fatal(err)
		}
		if got := w.cancelReason(id); got != "REMOVED" {
			t.Errorf("an entry that held no place: %s", got)
		}
	}
	for id, c := range map[string]struct{ offering, want string }{held: {other, "WITHDRAWN"}, asked: {third, "REMOVED"}} {
		if _, err := w.enrol(student, c.offering, id); err != nil {
			t.Fatal(err)
		}
		if got := w.cancelReason(id); got != c.want {
			t.Errorf("a replaced pick: %s, want %s", got, c.want)
		}
	}
}
