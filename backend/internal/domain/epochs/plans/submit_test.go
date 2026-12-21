package plans_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Submitting a plan and the guardians of slice 2B.7 against a clone of the fixtures: a guardian acts for
// a child without a login (custody or academic view), only reads the plan of a child with a login, an
// information-only guardian and a stranger read or get nothing.

func (s *site) notices(user, kind string) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*)::integer FROM notifications WHERE user_id = $1::uuid AND kind = $2`, user, kind).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func (s *site) user(email string) string {
	s.t.Helper()
	return s.id(`SELECT user_id::text FROM users WHERE email = $1`, email)
}

func TestSubmitPlan(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	mirjam, reto := s.as(s.user("mirjam@example.ch")), s.as(s.user("reto@example.ch"))
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, leo)
	submit := func(ctx context.Context, student string) (*epochsv1.SubmitPlanResponse, error) {
		return s.svc.SubmitPlan(ctx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: student})
	}
	enrol := func(ctx context.Context, student, offering string) error {
		_, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: student, OfferingId: offering})
		return err
	}

	// Mirjam acts for Leo, who has no login: nothing to submit before the first pick.
	if _, err := submit(mirjam, leo); code(err) != codes.FailedPrecondition {
		t.Fatalf("an empty plan: %v", err)
	}
	if got, err := s.svc.GetPlan(mirjam, &epochsv1.GetPlanRequest{StudentId: leo}); err != nil || !got.CanAct || got.CoachName == "" {
		t.Fatalf("Leo's plan: %v %v", got, err)
	}
	if err := enrol(mirjam, leo, math); err != nil {
		t.Fatal(err)
	}
	done, err := submit(mirjam, leo)
	if err != nil || done.Plan.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED || done.Plan.SubmittedOn == nil || done.Plan.SubmittedAt == "" {
		t.Fatalf("submitted: %v %v", done, err)
	}
	if n := s.notices(coach, plans.KindPlanSubmitted); n != 1 {
		t.Fatalf("the coach got %d notices", n)
	}
	if _, err := submit(mirjam, leo); code(err) != codes.FailedPrecondition {
		t.Fatalf("a submitted plan: %v", err)
	}

	// A change returns the submitted plan to a draft and tells the coach.
	if err := enrol(mirjam, leo, history); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.svc.GetPlan(mirjam, &epochsv1.GetPlanRequest{StudentId: leo}); got.Plan.State != epochsv1.PlanState_PLAN_STATE_DRAFT || got.Plan.SubmittedOn != nil {
		t.Fatalf("a draft again: %v", got)
	}
	if n := s.notices(coach, plans.KindPlanReopened); n != 1 {
		t.Fatalf("the coach got %d reopen notices", n)
	}
	// A confirmed plan is binding: the guardian's removal is refused, nothing changes and the coach is not told.
	s.exec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, leo)
	got, _ := s.svc.GetPlan(mirjam, &epochsv1.GetPlanRequest{StudentId: leo})
	if _, err := s.svc.Withdraw(mirjam, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: leo, EnrolmentId: got.Plan.Enrolments[0].Id}); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), plans.ReasonPlanConfirmed) {
		t.Fatalf("a removal from a confirmed plan: %v", err)
	}
	if after, _ := s.svc.GetPlan(mirjam, &epochsv1.GetPlanRequest{StudentId: leo}); after.Plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED || len(after.Plan.Enrolments) != len(got.Plan.Enrolments) || s.notices(coach, plans.KindPlanReopened) != 1 {
		t.Fatalf("a confirmed plan stays as it is: %v", after)
	}

	// The coach sent it back.
	s.exec(`UPDATE epoch_plans SET state = 'DRAFT' WHERE student_id = $1::uuid`, leo)

	// Nora has a login: her mother reads her plan and changes nothing.
	if got, err := s.svc.GetPlan(mirjam, &epochsv1.GetPlanRequest{StudentId: nora}); err != nil || got.CanAct {
		t.Fatalf("Nora's plan for her mother: %v %v", got, err)
	}
	if _, err := s.svc.GetWeekGrid(mirjam, &epochsv1.GetWeekGridRequest{StudentId: nora}); err != nil {
		t.Fatal(err)
	}
	if err := enrol(mirjam, nora, math); code(err) != codes.PermissionDenied {
		t.Fatalf("Enrol for a child with a login: %v", err)
	}
	if _, err := submit(mirjam, nora); code(err) != codes.PermissionDenied {
		t.Fatalf("Submit for a child with a login: %v", err)
	}
	if _, err := s.svc.Withdraw(mirjam, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: nora, EnrolmentId: key()}); code(err) != codes.PermissionDenied {
		t.Fatalf("Withdraw for a child with a login: %v", err)
	}

	// A stranger gets nothing, for the plan, the grid, the search and the offering page.
	for name, err := range map[string]error{
		"plan":     second(s.svc.GetPlan(reto, &epochsv1.GetPlanRequest{StudentId: leo})),
		"grid":     second(s.svc.GetWeekGrid(reto, &epochsv1.GetWeekGridRequest{StudentId: leo})),
		"search":   second(s.svc.SearchOfferings(reto, &epochsv1.SearchOfferingsRequest{StudentId: leo})),
		"info":     second(s.svc.GetOfferingInfo(reto, &epochsv1.GetOfferingInfoRequest{StudentId: leo, OfferingId: math})),
		"enrol":    enrol(reto, leo, math),
		"submit":   second(submit(reto, leo)),
		"nobody":   second(s.svc.GetPlan(reto, &epochsv1.GetPlanRequest{})),
		"a person": second(s.svc.GetPlan(s.as(s.user("nora.keller@example.ch")), &epochsv1.GetPlanRequest{StudentId: leo})),
	} {
		if code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.GetPlan(mirjam, &epochsv1.GetPlanRequest{StudentId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad student ID: %v", err)
	}

	// An information-only link reads and does not act; with academic view alone she acts.
	s.exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid`, leo)
	if got, err := s.svc.GetPlan(mirjam, &epochsv1.GetPlanRequest{StudentId: leo}); err != nil || got.CanAct {
		t.Fatalf("info-only reads: %v %v", got, err)
	}
	if err := enrol(mirjam, leo, history); code(err) != codes.PermissionDenied {
		t.Fatalf("info-only enrols: %v", err)
	}
	s.exec(`UPDATE student_guardians SET academic_view = true, info_only = false WHERE student_id = $1::uuid`, leo)
	if err := enrol(mirjam, leo, history); err != nil {
		t.Fatalf("academic view enrols: %v", err)
	}

	// A student submits her own plan; the plan of another epoch day does not matter.
	student := s.as(s.user("nora.keller@example.ch"))
	if err := enrol(student, "", math); err != nil {
		t.Fatal(err)
	}
	if done, err := submit(student, ""); err != nil || done.Plan.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED {
		t.Fatalf("own plan: %v %v", done, err)
	}
	if _, err := s.svc.SubmitPlan(student, &epochsv1.SubmitPlanRequest{IdempotencyKey: "x"}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad key")
	}
	if _, err := s.svc.SubmitPlan(context.Background(), &epochsv1.SubmitPlanRequest{}); code(err) != codes.Unauthenticated {
		t.Fatal("no session")
	}
}

func second[T any](_ T, err error) error { return err }

// UJ-17.S32: the tiles of the overview count the confirmed and the submitted plans and list the students
// without an active enrolment with class and coach.
func TestOverviewTiles(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	limited := s.offer("Töpfern", 2, 4, 4, 1, true)
	admin := plans.NewAdminService(s.svc)
	office := s.staff(authz.RoleSchoolAdmin)
	before, err := admin.GetEnrolmentOverview(office, &epochsv1.GetEnrolmentOverviewRequest{})
	if err != nil || before.PlansConfirmed != 0 || before.PlansSubmitted != 0 || len(before.WithoutPlan) != int(before.StudentCount) || before.Overbooked != 0 {
		t.Fatalf("nothing planned: %v %v", before, err)
	}
	if w := before.WithoutPlan[0]; w.Name == "" || w.ClassName == "" || w.CoachName == "" {
		t.Fatalf("a student without a plan: %v", w)
	}
	people := s.students(3)
	for i, p := range people {
		ctx := s.as(p)
		if _, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: math}); err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			if _, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: limited}); err != nil {
				t.Fatal(err)
			}
		}
		if i < 2 {
			if _, err := s.svc.SubmitPlan(ctx, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.exec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE plan_id = (SELECT plan_id FROM epoch_plans WHERE state = 'SUBMITTED' ORDER BY plan_id LIMIT 1)`)
	after, err := admin.GetEnrolmentOverview(office, &epochsv1.GetEnrolmentOverviewRequest{})
	if err != nil || after.PlansConfirmed != 1 || after.PlansSubmitted != 1 || len(after.WithoutPlan) != int(after.StudentCount)-3 || after.Overbooked != 1 {
		t.Fatalf("after: %v %v", after, err)
	}
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

// The texts of the two notices to the coach, and the plan of a student without a coach.
func TestPlanRenderers(t *testing.T) {
	t.Parallel()
	r := plans.PlanRenderers()
	for kind, want := range map[string]string{plans.KindPlanSubmitted: "hat den Plan für Epoche 2 eingereicht", plans.KindPlanReopened: "ist wieder ein Entwurf"} {
		v := notify.View{Kind: kind, Params: notify.Params{Before: "2"}, Student: &notify.Student{FirstName: "Nora", LastName: "Keller"}}
		if got := r[kind].Render(i18n.DeCH, v); !strings.Contains(got.What, "Nora Keller") || !strings.Contains(got.What, want) || got.Topic != "Epochenplan" {
			t.Errorf("%s: %+v", kind, got)
		}
		if got := r[kind].Render(i18n.DeCH, notify.View{Kind: kind}); got.What != "" {
			t.Errorf("%s without a student: %+v", kind, got)
		}
	}
}

func TestSubmitPlan_edges(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	student := s.as(s.user("nora.keller@example.ch"))
	if _, err := s.svc.SubmitPlan(student, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), EpochId: key()}); code(err) != codes.NotFound {
		t.Fatalf("an unknown epoch: %v", err)
	}
	if _, err := s.enrol(student, math, ""); err != nil {
		t.Fatal(err)
	}
	// Every enrolment removed: the plan row stays, and there is nothing to submit; no coach, no notice.
	s.exec(`UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $1, cancel_reason = 'REMOVED'`, s.clock.Now())
	if _, err := s.svc.SubmitPlan(student, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); code(err) != codes.FailedPrecondition {
		t.Fatalf("a plan without an enrolment: %v", err)
	}
	if _, err := s.enrol(student, math, ""); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE student_enrollments SET coach_user_id = NULL`)
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL`)
	got, err := s.svc.GetPlan(student, &epochsv1.GetPlanRequest{})
	if err != nil || got.CoachName != "" {
		t.Fatalf("no coach: %v %v", got, err)
	}
	if done, err := s.svc.SubmitPlan(student, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil || done.Plan.State != epochsv1.PlanState_PLAN_STATE_SUBMITTED {
		t.Fatalf("without a coach: %v %v", done, err)
	}
}
