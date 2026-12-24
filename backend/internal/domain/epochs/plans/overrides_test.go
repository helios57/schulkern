package plans_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The requests to the owners of soft rules (slice 2D.4; ADR-23, UJ-15.E2, E27, UJ-16.S24, UJ-17.S45, S46, E21) against a
// clone of the fixtures: a removal after the window goes to the coach, a place over the maximum to the offering's teachers.

func (w *decideWorld) requests() *override.Service {
	return override.NewService(w.pool, w.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), w.svc.Overrides(), nil)
}

func (w *decideWorld) decideRequest(who, request string, approve bool, reason string) (*corev1.DecideOverrideRequestResponse, error) {
	return w.requests().DecideOverrideRequest(w.as(who), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: request, Approve: approve, Reason: reason})
}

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

// UJ-15.E2 UJ-17.S45 UJ-17.S46 UJ-17.E21
func TestWithdrawAfterTheWindowIsARequest(t *testing.T) {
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

	// The warning, nothing removed; a long reason is refused.
	got, err := w.withdraw(w.studentUser, enrolment, nil)
	if err != nil || len(got.Warnings) != 1 || got.Warnings[0] != plans.WarnWindowClosed || got.Requested || len(got.Plan.Enrolments) != 1 {
		t.Fatalf("the warning: %v %v", got, err)
	}
	if _, err := w.withdraw(w.studentUser, enrolment, func(r *epochsv1.WithdrawRequest) { r.RequestReason = strings.Repeat("x", 501) }); code(err) != codes.InvalidArgument {
		t.Fatalf("a long reason: %v", err)
	}
	if _, err := w.withdraw(w.studentUser, enrolment, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = strings.Repeat("x", 501) }); code(err) != codes.InvalidArgument {
		t.Fatalf("a long override reason: %v", err)
	}
	// The student cannot override the rule herself.
	if _, err := w.withdraw(w.studentUser, enrolment, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "ich will" }); code(err) != codes.PermissionDenied {
		t.Fatalf("an override by the student: %v", err)
	}
	if w.count(`SELECT count(*) FROM override_requests`) != 0 {
		t.Fatal("a request before anyone asked")
	}

	// The request: stored once for the coach, who is told; the plan shows it.
	asked, err := w.withdraw(w.studentUser, enrolment, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true })
	if err != nil || !asked.Requested || asked.RequestId == "" || !asked.Plan.Enrolments[0].RemovalRequested || len(asked.Plan.Enrolments) != 1 {
		t.Fatalf("the request: %v %v", asked, err)
	}
	if again, err := w.withdraw(w.studentUser, enrolment, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true }); err != nil || again.RequestId != asked.RequestId ||
		w.count(`SELECT count(*) FROM override_requests`) != 1 {
		t.Fatalf("the same request twice: %v %v", again, err)
	}
	if w.noticeCount(plans.KindWithdrawRequestedSelf, w.coach) != 1 || w.noticeCount(plans.KindWithdrawRequestedSelf, w.studentUser) != 0 {
		t.Fatal("the coach is told of the request, the student is not")
	}
	if w.count(`SELECT count(*) FROM override_requests WHERE warnings = '{WINDOW_CLOSED}' AND kind = $1 AND status = 'PENDING' AND target_id = $2::uuid AND student_id = $3::uuid`,
		plans.KindWithdrawRequest, w.offering, w.student) != 1 {
		t.Fatal("the stored request")
	}

	// Who sees and decides it: the coach and the school admin; every other teacher is refused (UJ-17.E21).
	list := func(who string) []*corev1.OverrideRequest {
		t.Helper()
		out, err := w.requests().ListOverrideRequests(w.as(who), &corev1.ListOverrideRequestsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out.Requests
	}
	for _, who := range []string{w.coach, w.admin} {
		l := list(who)
		if len(l) != 1 || l[0].Subject != "Töpfern" || l[0].StudentName == "" || l[0].OwnerRole != corev1.OwnerRole_OWNER_ROLE_COACH || !l[0].Decidable ||
			l[0].CountBefore != 1 || l[0].CountAfter != 0 {
			t.Fatalf("the list of %s: %v", who, l)
		}
	}
	if l := list(w.outsider); len(l) != 0 {
		t.Fatalf("the list of a teacher who owns nothing: %v", l)
	}
	if _, err := w.decideRequest(w.outsider, asked.RequestId, true, "ok"); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher who is not the coach: %v", err)
	}
	if _, err := w.decideRequest(w.coach, asked.RequestId, false, ""); code(err) != codes.InvalidArgument {
		t.Fatalf("a decline without a reason: %v", err)
	}

	// Declined: nothing changes; the student is told, nobody else.
	planEvents := func() int { return w.count(`SELECT count(*) FROM domain_events WHERE type = $1`, plans.PlanEventType) }
	eventsBefore := planEvents()
	if done, err := w.decideRequest(w.admin, asked.RequestId, false, "Werken läuft schon, bitte mit dem Coach besprechen"); err != nil ||
		done.Request.Status != corev1.OverrideStatus_OVERRIDE_STATUS_DECLINED {
		t.Fatalf("declined: %v %v", done, err)
	}
	// The decision tells the open pages of the student's circle that the request is gone (the chip *Anfrage gesendet*).
	if planEvents() <= eventsBefore {
		t.Fatal("a decline sent no plan event")
	}
	if w.noticeCount(plans.KindWithdrawDecided, w.studentUser) != 1 || w.noticeCount(plans.KindWithdrawDecided, w.coach) != 0 || w.noticeCount(plans.KindPlanRemoved, w.studentUser) != 0 ||
		w.count(`SELECT count(*) FROM notifications WHERE kind IN ($1, $2)`, plans.KindWithdrawDecided, plans.KindPlanRemoved) != 1 {
		t.Fatal("only the requester is told of a decline")
	}
	if w.count(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'CONFIRMED'`, enrolment) != 1 {
		t.Fatal("a declined request changed the plan")
	}
	if w.auditRows("OVERRIDE_DECLINED") != 1 {
		t.Fatal("the audit row of the decline")
	}
	if p, _ := w.svc.GetPlan(w.as(w.studentUser), &epochsv1.GetPlanRequest{}); p.Plan.Enrolments[0].RemovalRequested {
		t.Fatal("the request is still shown after it was decided")
	}

	// Asked again and approved by the coach: removed with her reason; the plan keeps its state.
	asked, err = w.withdraw(w.studentUser, enrolment, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true; r.RequestReason = "Passt nicht mehr" })
	if err != nil || !asked.Requested {
		t.Fatalf("asked again: %v %v", asked, err)
	}
	done, err := w.decideRequest(w.coach, asked.RequestId, true, "Im Coaching besprochen")
	if err != nil || done.Request.Status != corev1.OverrideStatus_OVERRIDE_STATUS_APPROVED || done.Request.RequestReason != "Passt nicht mehr" {
		t.Fatalf("approved: %v %v", done, err)
	}
	if w.count(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'CANCELLED' AND cancel_reason = 'REMOVED'`, enrolment) != 1 {
		t.Fatal("the enrolment is not removed")
	}
	if p, _ := w.svc.GetPlan(w.as(w.studentUser), &epochsv1.GetPlanRequest{}); p.Plan.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED || len(p.Plan.Enrolments) != 0 {
		t.Fatalf("the plan after the removal: %v", p.Plan)
	}
	// The requester has the notice of the decision only; her guardians and the offering's teacher the notice of the removal;
	// the decider none.
	if w.noticeCount(plans.KindWithdrawDecided, w.studentUser) != 2 || w.noticeCount(plans.KindPlanRemoved, w.studentUser) != 0 {
		t.Fatal("the requester's notices")
	}
	for _, g := range w.guardians() {
		if w.noticeCount(plans.KindPlanRemoved, g) != 1 {
			t.Fatalf("the guardian %s is not told of the removal", g)
		}
	}
	if w.noticeCount(plans.KindPlanRemoved, w.teacher) != 1 || w.noticeCount(plans.KindPlanRemoved, w.coach) != 0 || w.noticeCount(plans.KindWithdrawDecided, w.admin) != 0 {
		t.Fatal("the teacher is told, the decider is not")
	}
	if w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF' AND override AND reason = 'Im Coaching besprochen'`) != 1 {
		t.Fatal("the audit row of the removal")
	}
	if _, err := w.decideRequest(w.admin, asked.RequestId, true, "noch einmal"); code(err) != codes.FailedPrecondition {
		t.Fatalf("a second decision: %v", err)
	}

	// The situation changed before the decision: the command cannot run, the request stays open (acceptance 10).
	again, err := w.enrol(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	// After the window a new pick is pending and goes at any time; the exception under test is a place she holds.
	w.exec(`UPDATE enrolments SET status = 'CONFIRMED', warnings = '{}' WHERE enrolment_id = $1::uuid`, again.Enrolment.Id)
	ask, err := w.withdraw(w.studentUser, again.Enrolment.Id, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true })
	if err != nil || !ask.Requested {
		t.Fatalf("a request for the new enrolment: %v %v", ask, err)
	}
	// The secretary acts for the student but does not own the rule: a request, never an override.
	if _, err := w.withdraw(secretary, again.Enrolment.Id, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "ich möchte" }); code(err) != codes.PermissionDenied {
		t.Fatalf("an override by the secretary: %v", err)
	}
	w.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'REMOVED', cancelled_at = $2 WHERE enrolment_id = $1::uuid`, again.Enrolment.Id, w.clock.Now())
	if _, err := w.decideRequest(w.coach, ask.RequestId, true, "ok"); code(err) != codes.NotFound {
		t.Fatalf("the enrolment is gone: %v", err)
	}
	if w.count(`SELECT count(*) FROM override_requests WHERE request_id = $1::uuid AND status = 'PENDING'`, ask.RequestId) != 1 {
		t.Fatal("the request closed although its command failed")
	}

	// A coach move takes the open request along (the owner is read when the list is read).
	other := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN ($2::uuid, $3::uuid, $4::uuid) ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), w.coach, w.teacher, w.outsider)
	w.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, w.student, other)
	if l := list(other); len(l) != 1 || l[0].Id != ask.RequestId {
		t.Fatalf("the new coach's list: %v", l)
	}
	if l := list(w.coach); len(l) != 0 {
		t.Fatalf("the old coach's list: %v", l)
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

	// The student and her guardian are sent to the coach, and no request comes of it (UJ-15.E27).
	if _, err := w.withdraw(w.studentUser, enrolment, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true }); code(err) != codes.FailedPrecondition ||
		status.Convert(err).Message() != plans.ReasonPlanConfirmed {
		t.Fatalf("the student on a confirmed plan: %v", err)
	}
	if w.count(`SELECT count(*) FROM override_requests`) != 0 || w.count(`SELECT count(*) FROM notifications WHERE kind LIKE 'epochs.%withdraw%' OR kind = 'epochs.plan_removed'`) != 0 {
		t.Fatal("a refusal left a request or a notice")
	}
	// The school admin sees the warning, and only with a reason is it removed (the coach's removal is at once, below).
	warned, err := w.withdraw(w.admin, enrolment, nil)
	if err != nil || len(warned.Warnings) != 2 || len(warned.Plan.Enrolments) != 1 || warned.Warnings[1] != plans.WarnWorkloadLow || warned.MinTenths == 0 {
		t.Fatalf("the admin's warning: %v %v", warned, err)
	}
	if _, err := w.withdraw(w.outsider, enrolment, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "x" }); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher who is not the coach: %v", err)
	}
	// The owner does not ask herself: send_request gives her the warning, no request.
	if again, err := w.withdraw(w.admin, enrolment, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true }); err != nil || again.Requested || len(again.Warnings) != 2 ||
		w.count(`SELECT count(*) FROM override_requests`) != 0 {
		t.Fatalf("the admin asks herself: %v %v", again, err)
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

// UJ-16.S24 UJ-17.S45 UJ-17.E21
func TestPlaceOverTheMaximumIsARequest(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, people, admin := s.drawn(2, 2)
	student := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, people[2])
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, student)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	outsider := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN ($2::uuid, $3::uuid) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), coach, teacher)
	adminUser := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	requests := override.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), s.svc.Overrides(), nil)
	ask := func(who string, send bool, reason string) (*epochsv1.EnrolOverMaximumResponse, error) {
		return admin.EnrolOverMaximum(s.as(who), &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student, Reason: reason, SendRequest: send})
	}
	notices := func(kind, user string) int {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, user)
	}

	// The coach may not override the rule: refused without send_request; a reason is needed; a free place is no exception.
	if _, err := ask(coach, false, "Yara baut zu Hause schon"); code(err) != codes.PermissionDenied {
		t.Fatalf("the coach without send_request: %v", err)
	}
	if _, err := ask(coach, true, " "); code(err) != codes.InvalidArgument {
		t.Fatalf("the coach without a reason: %v", err)
	}
	if _, err := ask(outsider, true, "Yara baut zu Hause schon"); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher who is not the coach: %v", err)
	}
	asked, err := ask(coach, true, "Yara baut zu Hause schon")
	if err != nil || !asked.Requested || asked.RequestId == "" || asked.Offering != nil {
		t.Fatalf("the request: %v %v", asked, err)
	}
	if again, err := ask(coach, true, "Yara baut zu Hause schon"); err != nil || again.RequestId != asked.RequestId || s.count(`SELECT count(*) FROM override_requests`) != 1 {
		t.Fatalf("the same request twice: %v %v", again, err)
	}
	if notices(plans.KindCapacityRequested, teacher) != 1 || notices(plans.KindCapacityRequested, coach) != 0 {
		t.Fatal("the offering's teacher is told, the coach is not")
	}
	if s.count(`SELECT count(*) FROM enrolments e JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid`, student) != 0 {
		t.Fatal("a request enrolled the student")
	}

	// The teacher of the offering and the school admin see it with its effect; the outsider does not.
	for _, who := range []string{teacher, adminUser} {
		l, err := requests.ListOverrideRequests(s.as(who), &corev1.ListOverrideRequestsRequest{TargetId: offering})
		if err != nil || len(l.Requests) != 1 || l.Requests[0].CountBefore != 2 || l.Requests[0].CountAfter != 3 || l.Requests[0].OwnerRole != corev1.OwnerRole_OWNER_ROLE_TEACHER ||
			l.Requests[0].RequestReason != "Yara baut zu Hause schon" || l.Requests[0].Warnings[0] != plans.WarnCapacity {
			t.Fatalf("the list of %s: %v %v", who, l, err)
		}
	}
	if l, _ := requests.ListOverrideRequests(s.as(outsider), &corev1.ListOverrideRequestsRequest{}); len(l.Requests) != 0 {
		t.Fatalf("the outsider's list: %v", l.Requests)
	}
	decide := func(who string, approve bool, reason string) (*corev1.DecideOverrideRequestResponse, error) {
		return requests.DecideOverrideRequest(s.as(who), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: asked.RequestId, Approve: approve, Reason: reason})
	}
	if _, err := decide(coach, true, "ich selbst"); code(err) != codes.PermissionDenied {
		t.Fatalf("the requester decides her own request: %v", err)
	}
	if _, err := decide(outsider, true, "ok"); code(err) != codes.PermissionDenied {
		t.Fatalf("the outsider: %v", err)
	}
	if _, err := decide(teacher, true, ""); code(err) != codes.InvalidArgument {
		t.Fatalf("without a reason: %v", err)
	}

	// Approved by the offering's teacher: the student is confirmed over the maximum with his reason.
	if _, err := decide(teacher, true, "Eine Hobelbank ist noch frei"); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM enrolments e JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND e.offering_id = $2::uuid AND e.status = 'CONFIRMED'
		AND e.override_reason = 'Eine Hobelbank ist noch frei' AND e.override_by = $3::uuid AND e.entered_by = $3::uuid AND 'CAPACITY' = ANY(e.warnings)`, student, offering, teacher) != 1 {
		t.Fatal("the enrolment over the maximum")
	}
	if notices(plans.KindCapacityDecided, coach) != 1 || notices(plans.KindStaffEnrolment, coach) != 0 {
		t.Fatal("the coach has the notice of the decision and no second one")
	}
	if notices(plans.KindStaffEnrolment, people[2]) != 1 || notices(plans.KindCapacityDecided, teacher) != 0 || notices(plans.KindStaffEnrolment, teacher) != 0 {
		t.Fatal("the student is told of the enrolment, the deciding teacher is not")
	}
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLLED_OVER_MAXIMUM' AND override AND reason = 'Eine Hobelbank ist noch frei'`) != 1 {
		t.Fatal("the audit row")
	}

	// A request for a place that is free by then, or declined, changes nothing.
	other := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, people[3])
	otherCoach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, other)
	made, err := admin.EnrolOverMaximum(s.as(otherCoach), &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: other, Reason: "bitte", SendRequest: true})
	if err != nil || !made.Requested {
		t.Fatalf("a second request: %v %v", made, err)
	}
	declined, err := requests.DecideOverrideRequest(s.as(adminUser), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: made.RequestId, Reason: "Das Angebot ist wirklich voll"})
	if err != nil || declined.Request.Status != corev1.OverrideStatus_OVERRIDE_STATUS_DECLINED {
		t.Fatalf("declined: %v %v", declined, err)
	}
	if s.count(`SELECT count(*) FROM enrolments e JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid`, other) != 0 {
		t.Fatal("a declined request enrolled the student")
	}
	wantTold := 1
	if otherCoach == coach {
		wantTold = 2 // the same coach, who was told of the first decision too
	}
	if notices(plans.KindCapacityDecided, otherCoach) != wantTold || notices(plans.KindStaffEnrolment, people[3]) != 0 {
		t.Fatal("a decline tells the requester and nobody else")
	}
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'REMOVED', cancelled_at = $2 WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND plan_id <> (SELECT plan_id FROM epoch_plans WHERE student_id = $3::uuid)`, offering, s.clock.Now(), student)
	if _, err := admin.EnrolOverMaximum(s.as(otherCoach), &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: other, Reason: "bitte", SendRequest: true}); code(err) != codes.FailedPrecondition {
		t.Fatalf("a place is free: %v", err)
	}
}

// The notices of the requests in the notification list, in the language of the reader.
func TestRequestRenderers(t *testing.T) {
	t.Parallel()
	r := plans.RequestRenderers()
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
		{plans.KindWithdrawRequested, "Nora Keller", student(false, false), "Lukas Meier bittet darum, Nora Keller nach Fensterschluss aus «Chor» abzumelden."},
		{plans.KindCapacityRequested, "Yara Sommer", student(false, false), "Lukas Meier bittet darum, Yara Sommer in «Chor» einzuschreiben, obwohl das Angebot voll ist: «Im Coaching besprochen»"},
		{plans.KindWithdrawDecided, "approved", student(true, false), "Lukas Meier hat deine Anfrage angenommen: Nora Keller ist aus «Chor» abgemeldet. Begründung: «Im Coaching besprochen»"},
		{plans.KindWithdrawDecided, "declined", student(false, true), "hat deine Anfrage zurückgewiesen, Nora Keller aus «Chor» abzumelden"},
		{plans.KindCapacityDecided, "approved", student(false, false), "Nora Keller ist in «Chor» eingeschrieben"},
		{plans.KindCapacityDecided, "declined", student(false, false), "zurückgewiesen, Nora Keller in «Chor» einzuschreiben"},
		{plans.KindPlanRemoved, "", student(true, false), "Lukas Meier hat dich aus «Chor» abgemeldet. Begründung: «Im Coaching besprochen»"},
		{plans.KindPlanRemoved, "", student(false, true), "Lukas Meier hat Nora aus «Chor» abgemeldet."},
		{plans.KindPlanRemoved, "", student(false, false), "Lukas Meier hat Nora Keller aus «Chor» abgemeldet."},
	} {
		got := r[c.kind].Render(i18n.DeCH, view(c.kind, c.before, c.st))
		if !strings.Contains(got.What, c.want) || got.Topic == "" || got.Link == "" {
			t.Errorf("%s %s: %+v", c.kind, c.before, got)
		}
	}
	own := notify.View{Kind: plans.KindWithdrawRequestedSelf, Student: student(false, false), Params: notify.Params{Before: "Nora Keller", After: "Chor", Message: "Nora Keller"}}
	if got := r[plans.KindWithdrawRequestedSelf].Render(i18n.DeCH, own); !strings.Contains(got.What, "Nora Keller bittet darum, nach Fensterschluss aus «Chor» abgemeldet zu werden.") {
		t.Errorf("a student who asks for herself: %+v", got)
	}
	for kind, renderer := range r {
		if got := renderer.Render(i18n.En, view(kind, "approved", nil)); got.What != "" || got.Topic == "" {
			t.Errorf("%s without a student: %+v", kind, got)
		}
	}
	plans.RegisterRequestTopics()
}

// The request of a place over the maximum is replayed only while the situation is the one it was made in.
func TestReplayOfAPlaceOverTheMaximumFails(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, people, admin := s.drawn(2, 2)
	student := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, people[2])
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, student)
	adminUser := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	requests := override.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), s.svc.Overrides(), nil)
	ask := func() string {
		got, err := admin.EnrolOverMaximum(s.as(coach), &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student, Reason: "bitte", SendRequest: true})
		if err != nil || !got.Requested {
			t.Fatalf("the request: %v %v", got, err)
		}
		return got.RequestId
	}
	decide := func(id string) error {
		_, err := requests.DecideOverrideRequest(s.as(adminUser), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: id, Approve: true, Reason: "ok"})
		return err
	}
	// A place was freed: the exception is not needed any more.
	id := ask()
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'REMOVED', cancelled_at = $2 WHERE offering_id = $1::uuid`, offering, s.clock.Now())
	if err := decide(id); code(err) != codes.FailedPrecondition {
		t.Fatalf("a free place: %v", err)
	}
	// The student holds the place already.
	s.exec(`UPDATE enrolments SET status = 'CONFIRMED', cancel_reason = NULL, cancelled_at = NULL WHERE offering_id = $1::uuid`, offering)
	plan := s.id(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
		VALUES ($1::uuid, (SELECT epoch_id FROM module_offerings WHERE offering_id = $2::uuid), 16, 18, $3, $3)
		ON CONFLICT (student_id, epoch_id) DO UPDATE SET updated_at = EXCLUDED.updated_at RETURNING plan_id::text`, student, offering, s.clock.Now())
	s.exec(`INSERT INTO enrolments (plan_id, offering_id, status, warnings, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'CONFIRMED', '{}', $3, $3)`, plan, offering, s.clock.Now())
	if err := decide(id); code(err) != codes.AlreadyExists {
		t.Fatalf("an enrolled student: %v", err)
	}
	// The offering was cancelled: the command cannot find it.
	s.exec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, offering)
	if err := decide(id); code(err) != codes.NotFound {
		t.Fatalf("a cancelled offering: %v", err)
	}
}

// A request the feature cannot make sense of any more (its payload is unreadable, the offering is gone, nobody coaches the
// student) is still listed for the school admin, and deciding it fails without changing anything.
func TestRequestsThatCannotBeRead(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	requests := w.requests()
	admin := w.as(w.admin)
	bad := w.id(`INSERT INTO override_requests (kind, payload, warnings, student_id, target_id, requested_by, requested_at)
		VALUES ($1, '\xff', '{WINDOW_CLOSED}', $2::uuid, $3::uuid, $4::uuid, $5) RETURNING request_id::text`,
		plans.KindWithdrawRequest, w.student, w.offering, w.studentUser, w.clock.Now())
	if _, err := requests.DecideOverrideRequest(admin, &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: bad, Approve: true, Reason: "ok"}); err == nil {
		t.Fatal("an unreadable payload was replayed")
	}
	if w.count(`SELECT count(*) FROM override_requests WHERE request_id = $1::uuid AND status = 'PENDING'`, bad) != 1 {
		t.Fatal("the request closed")
	}

	// Nobody coaches the student: the request has no owner but the school admin.
	w.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, w.student)
	w.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid)`, w.student)
	list, err := requests.ListOverrideRequests(admin, &corev1.ListOverrideRequestsRequest{})
	if err != nil || len(list.Requests) != 1 || len(list.Requests[0].OwnerNames) != 0 {
		t.Fatalf("a request nobody owns: %v %v", list, err)
	}
	if l, _ := requests.ListOverrideRequests(w.as(w.coach), &corev1.ListOverrideRequestsRequest{}); len(l.Requests) != 0 {
		t.Fatalf("the former coach still owns it: %v", l.Requests)
	}

	// The offering is gone: the list cannot describe the request and leaves it out, for everyone else the list stays whole.
	w.exec(`UPDATE override_requests SET target_id = $2::uuid WHERE request_id = $1::uuid`, bad, key())
	if l, err := requests.ListOverrideRequests(admin, &corev1.ListOverrideRequestsRequest{}); err != nil || len(l.Requests) != 0 {
		t.Fatalf("an offering that is gone: %v %v", l, err)
	}
	if n, oldest, err := w.svc.Overrides().Summary(context.Background(), w.pool, w.clock.Now(), ""); err != nil || n != 0 || oldest != nil {
		t.Fatalf("the dashboard line with a request that cannot be read: %v %v", oldest, err)
	}
	// Asking for a request that does not exist: the school admin hears NOT_FOUND, anyone else the same as for a request she does
	// not own, so no ID can be probed.
	absent := key()
	if _, err := requests.DecideOverrideRequest(admin, &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: absent, Approve: true, Reason: "ok"}); code(err) != codes.NotFound {
		t.Fatalf("an absent request, as the school admin: %v", err)
	}
	if _, err := requests.DecideOverrideRequest(w.as(w.coach), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: absent, Approve: true, Reason: "ok"}); code(err) != codes.PermissionDenied {
		t.Fatalf("an absent request, as someone else: %v", err)
	}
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
// reason or with a request (AGENTS.md §5).
func TestAWarningStoresNothingForItsKey(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	first, err := w.enrol(w.as(w.studentUser), w.offering, "")
	if err != nil {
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
	// The student: the warning, then the same key with send_request stores the request.
	k := key()
	if got := call(w.studentUser, first.Enrolment.Id, k, nil); len(got.Warnings) != 1 || got.Requested {
		t.Fatalf("the warning: %v", got)
	}
	if w.count(`SELECT count(*) FROM processed_commands WHERE idempotency_key = $1::uuid`, k) != 0 {
		t.Fatal("a warning was stored for its key")
	}
	if got := call(w.studentUser, first.Enrolment.Id, k, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true }); !got.Requested || w.count(`SELECT count(*) FROM override_requests`) != 1 {
		t.Fatalf("the same key with a request: %v", got)
	}
	// The coach: the warning, then the same key with her reason removes it.
	k = key()
	if got := call(w.coach, second.Enrolment.Id, k, nil); len(got.Warnings) != 1 || len(got.Plan.Enrolments) != 2 {
		t.Fatalf("the coach's warning: %v", got)
	}
	got := call(w.coach, second.Enrolment.Id, k, func(r *epochsv1.WithdrawRequest) { r.OverrideReason = "besprochen" })
	if len(got.Warnings) != 0 || len(got.Plan.Enrolments) != 1 {
		t.Fatalf("the same key with a reason: %v", got)
	}
}

// A second person who asked for the same removal has the notice of the decision and not the notice of the removal as well
// (slice 2D.27; UJ-15.E2); a decision on a request the stored command cannot run says why.
// UJ-15.E2
func TestWithdrawRequestAskedByTwo(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	held, err := w.enrol(w.as(w.studentUser), w.offering, "")
	if err != nil {
		t.Fatal(err)
	}
	enrolment := held.Enrolment.Id
	w.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))
	// A child without a login: her guardian and the secretary ask for the removal, one after the other.
	guardian := w.guardians()[0]
	w.exec(`UPDATE students SET user_id = NULL WHERE student_id = $1::uuid`, w.student)
	secretary := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	asked, err := w.withdraw(secretary, enrolment, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true })
	if err != nil || !asked.Requested {
		t.Fatalf("the secretary asks: %v %v", asked, err)
	}
	again, err := w.withdraw(guardian, enrolment, func(r *epochsv1.WithdrawRequest) { r.SendRequest = true })
	if err != nil || again.RequestId != asked.RequestId {
		t.Fatalf("the guardian asks for the same: %v %v", again, err)
	}
	if w.count(`SELECT cardinality(also_requested_by) FROM override_requests WHERE request_id = $1::uuid`, asked.RequestId) != 1 {
		t.Fatal("the guardian is not recorded as a second requester")
	}
	if _, err := w.decideRequest(w.coach, asked.RequestId, true, "Im Coaching besprochen"); err != nil {
		t.Fatal(err)
	}
	if w.noticeCount(plans.KindWithdrawDecided, guardian) != 1 || w.noticeCount(plans.KindPlanRemoved, guardian) != 0 {
		t.Fatalf("the second requester has %d decisions and %d removal notices, want 1 and 0",
			w.noticeCount(plans.KindWithdrawDecided, guardian), w.noticeCount(plans.KindPlanRemoved, guardian))
	}
}
