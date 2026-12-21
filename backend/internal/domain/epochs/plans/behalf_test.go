package plans_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Enrolling on a student's behalf (slice 2C.3) against a clone of the fixtures: who may act, the coach's own
// entry accepted in the same call, the secretary's waiting, the mark, the audit rows and the notices, the
// rejected enrolment brought back by staff who decide, and removing and submitting for the student.

func (w *decideWorld) behalf(who, offering, note string, trial bool) (*epochsv1.EnrolResponse, error) {
	return w.svc.Enrol(w.as(who), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: w.student, OfferingId: offering, StudentNote: note, Trial: trial})
}

func (w *decideWorld) rule(offering string) {
	w.exec(`INSERT INTO module_rules (module_id, kind) SELECT module_id, 'AGREEMENT' FROM module_offerings WHERE offering_id = $1::uuid`, offering)
}

func TestEnrolOnBehalf(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	secretary := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	w.rule(w.offering)
	free := w.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)

	// Anyone else is refused: a teacher who is neither the coach nor the student, a student for another.
	if _, err := w.behalf(w.outsider, free, "", false); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher of someone else's coachee: %v", err)
	}
	if _, err := w.svc.GetPlan(w.as(w.outsider), &epochsv1.GetPlanRequest{StudentId: w.student}); code(err) != codes.PermissionDenied {
		t.Fatalf("the plan of someone else's coachee: %v", err)
	}
	if _, err := w.svc.Enrol(w.as(w.studentUser), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: w.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid LIMIT 1`, w.student), OfferingId: free}); code(err) != codes.PermissionDenied {
		t.Fatalf("a student for another: %v", err)
	}
	if _, err := w.behalf(w.admin, "00000000-0000-0000-0000-000000000000", "", false); code(err) != codes.NotFound {
		t.Fatalf("an unknown offering: %v", err)
	}

	// The coach enrols her coachee with the rule unmet: accepted in the same call, with her comment.
	got, err := w.behalf(w.coach, w.offering, "mit der Familie besprochen", false)
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || len(got.Enrolment.Warnings) == 0 ||
		got.Enrolment.DecisionComment != "mit der Familie besprochen" || got.Enrolment.DecidedByName == "" || got.Enrolment.EnteredByName == "" {
		t.Fatalf("a decider's own entry: %v %v", got, err)
	}
	if w.auditRows("ENROLLED_ON_BEHALF") != 1 || w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLLED_ON_BEHALF' AND override AND reason = 'mit der Familie besprochen'`) != 1 {
		t.Fatal("the audit row of the entry")
	}
	if w.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.staff_enrolment' AND user_id = $1::uuid`, w.studentUser) != 1 ||
		w.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.staff_enrolment' AND user_id = $1::uuid`, w.coach) != 0 {
		t.Fatal("the student is told, the actor is not")
	}
	plan, err := w.svc.GetPlan(w.as(w.coach), &epochsv1.GetPlanRequest{StudentId: w.student})
	if err != nil || !plan.OnBehalf || !plan.CanAct || !plan.Decides || plan.StudentName == "" {
		t.Fatalf("the plan on behalf: %v %v", plan, err)
	}

	// The secretary's entry with a warning waits; her note is kept for the deciders.
	w.rule(free)
	pending, err := w.behalf(secretary, free, "wünscht die Familie", false)
	if err != nil || pending.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || pending.Enrolment.StudentNote != "wünscht die Familie" {
		t.Fatalf("the secretary's entry: %v %v", pending, err)
	}
	if p, err := w.svc.GetPlan(w.as(secretary), &epochsv1.GetPlanRequest{StudentId: w.student}); err != nil || !p.OnBehalf || p.Decides {
		t.Fatalf("the secretary does not decide: %v %v", p, err)
	}
	// She cannot change or convert what only the student may.
	if _, err := w.svc.ConvertTrial(w.as(secretary), &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), StudentId: w.student, EnrolmentId: pending.Enrolment.Id}); code(err) != codes.PermissionDenied {
		t.Fatalf("convert a trial: %v", err)
	}
	// Staff leave the state of the plan as it is.
	if _, err := w.svc.SubmitPlan(w.as(w.coach), &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: w.student}); err != nil {
		t.Fatalf("submit on behalf: %v", err)
	}
	if _, err := w.behalf(w.admin, w.offer("Theater", 2, 1, 1, 0, true), "", false); err != nil {
		t.Fatal(err)
	}
	if p, _ := w.svc.GetPlan(w.as(w.coach), &epochsv1.GetPlanRequest{StudentId: w.student}); p.Plan.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED {
		t.Fatalf("the plan stays submitted: %v", p.Plan.State)
	}

	// Removing for the student is told and audited.
	if _, err := w.svc.Withdraw(w.as(w.coach), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: w.student, EnrolmentId: pending.Enrolment.Id}); err != nil {
		t.Fatalf("withdraw on behalf: %v", err)
	}
	if w.auditRows("REMOVED_ON_BEHALF") != 1 {
		t.Fatal("the audit row of the removal")
	}
}

func TestEnrolOnBehalf_rejectedAndTrialAndLimit(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 2)
	secretary := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	id := w.pending(w.studentUser)
	rej, err := w.decide(w.coach, id, false, "nächstes Jahr")
	if err != nil {
		t.Fatal(err)
	}
	// The student and the secretary stay refused; the coach, a teacher of the offering and the admin may.
	if _, err := w.enrol(w.as(w.studentUser), w.offering, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("the student: %v", err)
	}
	if _, err := w.behalf(secretary, w.offering, "", false); code(err) != codes.FailedPrecondition {
		t.Fatalf("the secretary: %v", err)
	}
	w.exec(`INSERT INTO module_rules (module_id, kind) SELECT module_id, 'AGREEMENT' FROM modules WHERE title = 'Töpfern'`)
	got, err := w.behalf(w.coach, w.offering, "wieder dabei", false)
	if err != nil {
		t.Fatalf("the coach brings it back: %v", err)
	}
	if st := got.Enrolment.Status; st != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED && st != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
		t.Fatalf("revived state: %v", st)
	}
	if got.Enrolment.DecidedByName != rej.Decided.DecidedByName || got.Enrolment.DecisionComment != "wieder dabei" {
		t.Fatalf("her own decision: %v", got.Enrolment)
	}
	if len(got.Plan.Rejected) != 0 || w.count(`SELECT count(*) FROM enrolments WHERE plan_id = (SELECT plan_id FROM epoch_plans WHERE student_id = $1::uuid) AND offering_id = $2::uuid`, w.student, w.offering) != 1 {
		t.Fatal("one row, no longer rejected")
	}
	if w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLLED_ON_BEHALF' AND before_value = 'REJECTED'`) != 1 {
		t.Fatal("the audit row names the rejection")
	}
	if _, err := w.svc.Withdraw(w.as(w.coach), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: w.student, EnrolmentId: got.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	// A teacher of the offering who does not coach her may not act for her.
	if _, err := w.svc.Enrol(w.as(w.teacher), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: w.student, OfferingId: w.offering}); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher who does not coach her may not act for her: %v", err)
	}
	// A trial and an alternative stay with the student and her guardians.
	if _, err := w.behalf(w.admin, w.offering, "", true); code(err) != codes.PermissionDenied {
		t.Fatalf("a trial on behalf: %v", err)
	}
	if _, err := w.svc.Enrol(w.as(w.admin), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: w.student, OfferingId: w.offering,
		AlternativeOfferingId: "00000000-0000-0000-0000-000000000001"}); code(err) != codes.PermissionDenied {
		t.Fatalf("an alternative on behalf: %v", err)
	}
	asked, err := w.behalf(w.admin, w.offering, "", false)
	if err != nil || asked.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
		t.Fatalf("a limited offering: %v %v", asked, err)
	}
	// The same call again answers the same; the replace path removes with a notice.
	if again, err := w.behalf(w.admin, w.offering, "", false); err != nil || again.Enrolment.Id != asked.Enrolment.Id {
		t.Fatalf("again: %v %v", again, err)
	}
	other := w.offer("Theater", 2, 3, 3, 0, true)
	if swapped, err := w.svc.Enrol(w.as(w.admin), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: w.student, OfferingId: other, ReplaceEnrolmentId: asked.Enrolment.Id}); err != nil || swapped.Enrolment.OfferingId != other {
		t.Fatalf("a swap: %v %v", swapped, err)
	}
	if w.auditRows("REMOVED_ON_BEHALF") < 2 {
		t.Fatal("the swap is audited as a removal")
	}
	_ = context.Background
}

// A write that fails while staff enrol, remove or look at a plan on a student's behalf is INTERNAL and rolls the change back.
func TestEnrolOnBehalf_failures(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	free := w.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	other := w.offer("Theater", 2, 1, 1, 0, true)
	first, err := w.behalf(w.coach, free, "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"admin_audit_log", "notifications", "domain_events"} {
		undo := w.plant(table, "INSERT")
		if _, err := w.behalf(w.coach, other, "", false); code(err) != codes.Internal {
			t.Errorf("enrol with %s failing: %v", table, err)
		}
		if _, err := w.svc.Withdraw(w.as(w.coach), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: w.student, EnrolmentId: first.Enrolment.Id}); code(err) != codes.Internal {
			t.Errorf("withdraw with %s failing: %v", table, err)
		}
		if _, err := w.svc.Enrol(w.as(w.coach), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: w.student, OfferingId: other, ReplaceEnrolmentId: first.Enrolment.Id}); code(err) != codes.Internal {
			t.Errorf("swap with %s failing: %v", table, err)
		}
		undo()
	}
	if p, err := w.svc.GetPlan(w.as(w.coach), &epochsv1.GetPlanRequest{StudentId: w.student}); err != nil || len(p.Plan.Enrolments) != 1 {
		t.Fatalf("nothing changed: %v %v", p, err)
	}
	// The plan of a student who does not exist is refused, as for a guardian.
	if _, err := w.svc.GetPlan(w.as(w.admin), &epochsv1.GetPlanRequest{StudentId: "00000000-0000-0000-0000-000000000000"}); code(err) != codes.PermissionDenied {
		t.Fatalf("an unknown student: %v", err)
	}
}

// Staff read the plan of every student but change it only for one whose enrolment is active today or starts
// later: a student who left can be read (reports), not planned for; one admitted for next year can be planned for.
func TestActOnBehalf_activeOrFutureEnrolment(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	free := w.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	if _, err := w.behalf(w.admin, free, "", false); err != nil {
		t.Fatalf("an enrolled student: %v", err)
	}
	day := w.clock.Now()
	// The enrolment starts tomorrow: planning ahead is allowed.
	w.exec(`UPDATE student_enrollments SET active_period = daterange($2::date, NULL) WHERE student_id = $1::uuid`, w.student, day.AddDate(0, 0, 1).Format(time.DateOnly))
	other := w.offer("Theater", 2, 1, 1, 0, true)
	if _, err := w.behalf(w.admin, other, "", false); err != nil {
		t.Fatalf("a student admitted for later: %v", err)
	}
	// The enrolment ended yesterday: reads stay, writes are refused.
	w.exec(`UPDATE student_enrollments SET active_period = daterange($2::date, $3::date) WHERE student_id = $1::uuid`,
		w.student, day.AddDate(-1, 0, 0).Format(time.DateOnly), day.AddDate(0, 0, -1).Format(time.DateOnly))
	got, err := w.svc.GetPlan(w.as(w.admin), &epochsv1.GetPlanRequest{StudentId: w.student})
	if err != nil || got.CanAct || !got.OnBehalf || len(got.Plan.Enrolments) == 0 {
		t.Fatalf("the plan of a student who left is read: %v %v", got, err)
	}
	if _, err := w.behalf(w.admin, free, "", false); code(err) != codes.PermissionDenied {
		t.Fatalf("enrolling a student who left: %v", err)
	}
}

func TestSubmitOnBehalf_auditedAndTold(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	secretary := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	if _, err := w.behalf(secretary, w.offering, "", false); err != nil {
		t.Fatal(err)
	}
	told := func(user string) int {
		return w.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.staff_enrolment' AND user_id = $1::uuid AND position('behalf_submitted'::bytea in payload) > 0`, user)
	}
	// The secretary submits: one audit row; the student and the coach are told who did it, the coach not with
	// the notice of the student's own submission.
	if _, err := w.svc.SubmitPlan(w.as(secretary), &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: w.student}); err != nil {
		t.Fatalf("submit on behalf: %v", err)
	}
	if w.auditRows("SUBMITTED_ON_BEHALF") != 1 {
		t.Fatal("the audit row of the submission")
	}
	if told(w.studentUser) != 1 || told(w.coach) != 1 || told(secretary) != 0 || w.notices(w.coach, plans.KindPlanSubmitted) != 0 {
		t.Fatal("the student and the coach are told, the actor is not, and it is not the student's own submission")
	}
	// The coach submits for another draft: she is the actor and is not told.
	w.exec(`UPDATE epoch_plans SET state = 'DRAFT'`)
	if _, err := w.svc.SubmitPlan(w.as(w.coach), &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: w.student}); err != nil {
		t.Fatal(err)
	}
	if w.auditRows("SUBMITTED_ON_BEHALF") != 2 || told(w.coach) != 1 || told(w.studentUser) != 2 {
		t.Fatal("the coach is the actor: audited, the student told, herself not")
	}
}

func TestStaffWhoIsAlsoAGuardianKeepsStaffRights(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	w.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, '2026-01-01', '2026-01-01')`, w.coach)
	w.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, false, false, false, false, daterange('2000-01-01', NULL) FROM guardians WHERE user_id = $2::uuid`, w.student, w.coach)
	// The student has a login, so a guardian may not act; the coach acts as staff all the same.
	if _, err := w.behalf(w.coach, w.offering, "", false); err != nil {
		t.Fatalf("the coach who is also a guardian: %v", err)
	}
	if p, err := w.svc.GetPlan(w.as(w.coach), &epochsv1.GetPlanRequest{StudentId: w.student}); err != nil || !p.OnBehalf || !p.CanAct {
		t.Fatalf("the plan: %v %v", p, err)
	}
}

// Removing an accepted enrolment on a student's behalf and restoring it keeps the earlier decision, whoever
// restores it; the restore itself is still marked, audited and told.
func TestEnrolOnBehalf_restoreKeepsTheDecision(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 1)
	secretary := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	w.exec(`INSERT INTO module_rules (module_id, kind) SELECT module_id, 'AGREEMENT' FROM modules WHERE title = 'Töpfern'`)
	got, err := w.enrol(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	id := got.Enrolment.Id
	if _, err := w.decide(w.teacher, id, true, "Gerne"); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{secretary, w.coach} {
		if _, err := w.svc.Withdraw(w.as(who), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: w.student, EnrolmentId: id}); err != nil {
			t.Fatal(err)
		}
		again, err := w.behalf(who, w.offering, "", false)
		if err != nil || again.Enrolment.Id != id {
			t.Fatalf("restore: %v %v", again, err)
		}
		if n := w.count(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'REQUESTED' AND decided_by = $2::uuid
			AND decision_comment = 'Gerne' AND entered_by = $3::uuid`, id, w.teacher, who); n != 1 {
			t.Fatalf("the decision is kept and the restore is marked (restored by %s)", who)
		}
	}
	if w.auditRows("ENROLLED_ON_BEHALF") != 2 {
		t.Fatal("each restore is audited")
	}
}
