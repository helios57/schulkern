package plans_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The removal after the window and the place over the maximum (ADR-23; UJ-15.E2, E27, UJ-16.S24, UJ-17.S45) against a
// clone of the fixtures: who may decide does it with a reason, everybody else is refused and nothing is sent.

func (w *decideWorld) noticeCount(kind, user string) int {
	return w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, user)
}

func (w *decideWorld) guardians() []string {
	w.t.Helper()
	rows, err := w.pool.Query(context.Background(), `
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL AND (sg.custody OR sg.academic_view) AND NOT sg.info_only`, w.student)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, id)
	}
	if len(out) == 0 {
		w.t.Fatal("the student has no guardian with an account")
	}
	return out
}

func (w *decideWorld) withdraw(who, enrolment string, edit func(*epochsv1.WithdrawRequest)) (*epochsv1.WithdrawResponse, error) {
	req := &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: enrolment}
	if who != w.studentUser {
		req.StudentId = w.student
	}
	if edit != nil {
		edit(req)
	}
	return w.svc.Withdraw(w.as(who), req)
}

// UJ-15.E2: after the window the warning, nothing removed and nothing sent; the coach removes with a reason, and everyone concerned is told.
func TestWithdrawAfterTheWindow(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	held, err := w.enrol(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	enrolment := held.Enrolment.Id
	if _, err := w.svc.SubmitPlan(w.as(w.studentUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	w.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))
	secretary := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	reason := func(text string) func(*epochsv1.WithdrawRequest) {
		return func(r *epochsv1.WithdrawRequest) { r.OverrideReason = text }
	}
	told := w.count(`SELECT count(*) FROM notifications`)
	for name, who := range map[string]string{"the student": w.studentUser, "the secretary": secretary, "the coach": w.coach} {
		got, err := w.withdraw(who, enrolment, nil)
		if err != nil || len(got.Warnings) != 1 || got.Warnings[0] != plans.WarnWindowClosed || len(got.Plan.Enrolments) != 1 {
			t.Fatalf("the warning for %s: %v %v", name, got, err)
		}
		if _, err := w.withdraw(who, enrolment, reason(strings.Repeat("x", 501))); code(err) != codes.InvalidArgument {
			t.Fatalf("a long reason of %s: %v", name, err)
		}
		if who == w.coach {
			continue
		}
		if _, err := w.withdraw(who, enrolment, reason("ich will")); code(err) != codes.PermissionDenied {
			t.Fatalf("an override by %s: %v", name, err)
		}
	}
	if w.count(`SELECT count(*) FROM override_requests`) != 0 || w.count(`SELECT count(*) FROM notifications`) != told {
		t.Fatal("a removal that did not happen left a request or a notice")
	}

	if _, err := w.withdraw(w.coach, enrolment, reason("Im Coaching besprochen")); err != nil {
		t.Fatal(err)
	}
	if w.count(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'CANCELLED' AND cancel_reason = 'REMOVED'`, enrolment) != 1 {
		t.Fatal("the enrolment is not removed")
	}
	if p, _ := w.svc.GetPlan(w.as(w.studentUser), &epochsv1.GetPlanRequest{}); p.Plan.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED || len(p.Plan.Enrolments) != 0 {
		t.Fatalf("the plan after the removal: %v", p.Plan)
	}
	for _, who := range append(w.guardians(), w.studentUser, w.teacher) {
		if w.noticeCount(plans.KindPlanRemoved, who) != 1 {
			t.Fatalf("%s is not told of the removal", who)
		}
	}
	if w.noticeCount(plans.KindPlanRemoved, w.coach) != 0 {
		t.Fatal("the coach is told what she did")
	}
	if w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF' AND override AND reason = 'Im Coaching besprochen'`) != 1 {
		t.Fatal("the audit row of the removal")
	}
}

// A removal by the owner of the rule after the window, from a plan the coach confirmed: the plan stays confirmed
// (ADR-27; UJ-15.E2, E27).
func TestWithdrawOnBehalfAfterTheWindow(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	held, err := w.enrol(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	enrolment := held.Enrolment.Id
	if _, err := w.svc.SubmitPlan(w.as(w.studentUser), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	if _, err := plans.NewCoachService(w.svc).ConfirmPlan(w.as(w.coach), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: w.student, OverrideReason: "besprochen"}); err != nil {
		t.Fatal(err)
	}
	w.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))

	// The student and her guardian are sent to the coach, and nobody is told (UJ-15.E27).
	if _, err := w.withdraw(w.studentUser, enrolment, nil); code(err) != codes.FailedPrecondition ||
		status.Convert(err).Message() != plans.ReasonPlanConfirmed {
		t.Fatalf("the student on a confirmed plan: %v", err)
	}
	if w.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.plan_removed'`) != 0 {
		t.Fatal("a refusal left a notice")
	}
	// The school admin sees the warning, and only with a reason is it removed (the coach's removal is at once, below).
	warned, err := w.withdraw(w.admin, enrolment, nil)
	if err != nil || len(warned.Warnings) != 2 || len(warned.Plan.Enrolments) != 1 || warned.Warnings[1] != plans.WarnWorkloadLow || warned.MinTenths == 0 {
		t.Fatalf("the admin's warning: %v %v", warned, err)
	}
	if _, err := w.withdraw(w.outsider, enrolment, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "x" }); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher who is not the coach: %v", err)
	}
	removed, err := w.withdraw(w.admin, enrolment, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "Im Gespräch vereinbart" })
	if err != nil || len(removed.Warnings) != 0 || len(removed.Plan.Enrolments) != 0 || removed.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED {
		t.Fatalf("the admin removes it: %v %v", removed, err)
	}
	if w.noticeCount(plans.KindPlanRemoved, w.studentUser) != 1 || w.noticeCount(plans.KindPlanRemoved, w.teacher) != 1 || w.noticeCount(plans.KindPlanRemoved, w.coach) != 1 {
		t.Fatal("who is told of the removal")
	}
	for _, g := range w.guardians() {
		if w.noticeCount(plans.KindPlanRemoved, g) != 1 {
			t.Fatalf("the guardian %s is not told", g)
		}
	}
	if w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF' AND override AND reason = 'Im Gespräch vereinbart' AND after_value LIKE '%WORKLOAD_LOW%'`) != 1 {
		t.Fatal("the audit row")
	}
}

// UJ-16.S24: only the school admin and the offering's teachers enrol over the maximum; the coach of the student is refused, and nobody is told.
func TestEnrolOverTheMaximum_onlyWhoOwnsIt(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, people, admin := s.drawn(2, 2)
	student := s.studentOf(people[2])
	coach := s.coachOf(student)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	enrol := func(who, reason string) error {
		_, err := admin.EnrolOverMaximum(s.as(who), &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student, Reason: reason})
		return err
	}
	told := s.count(`SELECT count(*) FROM notifications`)
	if err := enrol(coach, "Yara baut zu Hause schon"); code(err) != codes.PermissionDenied || status.Convert(err).Message() != "override" {
		t.Fatalf("the coach: %v", err)
	}
	if s.count(`SELECT count(*) FROM override_requests`) != 0 || s.count(`SELECT count(*) FROM notifications`) != told {
		t.Fatal("a refusal left a request or a notice")
	}
	if err := enrol(teacher, "Eine Hobelbank ist noch frei"); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM enrolments e JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND e.offering_id = $2::uuid AND e.status = 'CONFIRMED'
		AND e.override_reason = 'Eine Hobelbank ist noch frei' AND e.override_by = $3::uuid AND e.entered_by = $3::uuid AND 'CAPACITY' = ANY(e.warnings)`, student, offering, teacher) != 1 {
		t.Fatal("the enrolment over the maximum")
	}
	if s.notices(coach, plans.KindStaffEnrolment) != 1 || s.notices(people[2], plans.KindStaffEnrolment) != 1 || s.notices(teacher, plans.KindStaffEnrolment) != 0 {
		t.Fatal("the student and her coach are told, the teacher is not")
	}
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLLED_OVER_MAXIMUM' AND override AND reason = 'Eine Hobelbank ist noch frei'`) != 1 {
		t.Fatal("the audit row")
	}
}

// The notice of a removal after the window in the notification list, in the language of the reader.
func TestRemovalRenderers(t *testing.T) {
	t.Parallel()
	r := plans.RemovalRenderers()
	student := func(own, guardian bool) *notify.Student {
		return &notify.Student{FirstName: "Nora", LastName: "Keller", Sight: authz.StudentSight{Own: own, Guardian: guardian}}
	}
	view := func(kind string, before string, st *notify.Student) notify.View {
		return notify.View{Kind: kind, Student: st, Params: notify.Params{Before: before, After: "Chor", Message: "Lukas Meier", Subject: "Im Coaching besprochen"}}
	}
	for _, c := range []struct {
		kind, before string
		st           *notify.Student
		want         string
	}{
		{plans.KindPlanRemoved, "", student(true, false), "Lukas Meier hat dich aus «Chor» abgemeldet. Begründung: «Im Coaching besprochen»"},
		{plans.KindPlanRemoved, "", student(false, true), "Lukas Meier hat Nora aus «Chor» abgemeldet."},
		{plans.KindPlanRemoved, "", student(false, false), "Lukas Meier hat Nora Keller aus «Chor» abgemeldet."},
	} {
		got := r[c.kind].Render(i18n.DeCH, view(c.kind, c.before, c.st))
		if !strings.Contains(got.What, c.want) || got.Topic == "" || got.Link == "" {
			t.Errorf("%s %s: %+v", c.kind, c.before, got)
		}
	}
	for kind, renderer := range r {
		if got := renderer.Render(i18n.En, view(kind, "approved", nil)); got.What != "" || got.Topic == "" {
			t.Errorf("%s without a student: %+v", kind, got)
		}
	}
	plans.RegisterRemovalTopic()
}

// A database that fails answers INTERNAL without detail (the command's transaction cannot begin).
func TestRequestCommandsOnAFailingDatabase(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	// Without a session nothing is asked of the database at all.
	if _, err := w.svc.Withdraw(context.Background(), &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: key()}); code(err) != codes.Unauthenticated {
		t.Fatalf("withdraw without a session: %v", err)
	}
	if _, err := plans.NewAdminService(w.svc).EnrolOverMaximum(context.Background(), &epochsv1.EnrolOverMaximumRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("enrol over the maximum without a session: %v", err)
	}
	gone, cancel := context.WithCancel(w.as(w.admin))
	cancel()
	if _, err := w.svc.Withdraw(gone, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: key()}); code(err) != codes.Internal {
		t.Fatalf("withdraw: %v", err)
	}
	if _, err := plans.NewAdminService(w.svc).EnrolOverMaximum(gone, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: w.offering, StudentId: w.student, Reason: "x"}); code(err) != codes.Internal {
		t.Fatalf("enrol over the maximum: %v", err)
	}
}

// A warning is an answer, not a change: nothing is stored for its idempotency key, so the same key may come again with a
// reason (AGENTS.md §5).
func TestAWarningStoresNothingForItsKey(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	if _, err := w.enrol(w.as(w.studentUser), w.offering, ""); err != nil {
		t.Fatal(err)
	}
	second, err := w.enrol(w.as(w.studentUser), w.offer("Zeichnen", 3, 1, 1, 0, true), "")
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))
	call := func(who, enrolment, k string, edit func(*epochsv1.WithdrawRequest)) *epochsv1.WithdrawResponse {
		t.Helper()
		req := &epochsv1.WithdrawRequest{IdempotencyKey: k, EnrolmentId: enrolment}
		if who != w.studentUser {
			req.StudentId = w.student
		}
		if edit != nil {
			edit(req)
		}
		got, err := w.svc.Withdraw(w.as(who), req)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// The coach: the warning, then the same key with her reason removes it.
	k := key()
	if got := call(w.coach, second.Enrolment.Id, k, nil); len(got.Warnings) != 1 || len(got.Plan.Enrolments) != 2 {
		t.Fatalf("the coach's warning: %v", got)
	}
	got := call(w.coach, second.Enrolment.Id, k, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "besprochen" })
	if len(got.Warnings) != 0 || len(got.Plan.Enrolments) != 1 {
		t.Fatalf("the same key with a reason: %v", got)
	}
}
