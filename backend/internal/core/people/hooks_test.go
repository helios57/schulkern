package people_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The hooks of the enabled features (slice 2C.5; ADR-24): the dashboard card, the person page's plan and
// the follow-up of a coach move come from a PlanFacts a feature registers; without one nothing shows.

type facts struct {
	card     *corev1.EnrolmentStanding
	plan     *corev1.PlanStanding
	err      error
	moved    []string
	coach    []string
	called   int
	levelFor string
	circle   []string
}

func (f *facts) Enrolment(context.Context, people.Querier, time.Time) (*corev1.EnrolmentStanding, error) {
	return f.card, f.err
}

func (f *facts) Plan(context.Context, people.Querier, time.Time, string) (*corev1.PlanStanding, error) {
	return f.plan, f.err
}

func (f *facts) CoachChanged(_ context.Context, _ people.Querier, _ time.Time, students, coaches []string) error {
	f.called++
	f.moved, f.coach = students, coaches
	return f.err
}

func (f *facts) LevelChanged(_ context.Context, _ people.Querier, _ time.Time, student string, circle []string) error {
	f.levelFor, f.circle = student, circle
	return f.err
}

// UJ-17.S26 UJ-17.S52 UJ-17.S53
func TestHooks(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	lara := s.student("Lara", "Wenger")
	petra := s.user("Petra", "Lang")

	// Without a feature the dashboard and the person page show nothing of it.
	if d, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{}); err != nil || d.Enrolment != nil {
		t.Fatalf("no feature: %v %v", d, err)
	}
	if got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: lara}); err != nil || got.Plan != nil {
		t.Fatalf("no feature: %v %v", got, err)
	}

	f := &facts{card: &corev1.EnrolmentStanding{EpochNumber: 2, Students: 55}, plan: &corev1.PlanStanding{EpochNumber: 2, TargetMinTenths: 220, TargetMaxTenths: 240}}
	hooks := &people.Hooks{}
	hooks.AddPlans(&facts{})
	hooks.AddPlans(f)
	s.svc.WithHooks(hooks)
	if d, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{}); err != nil || d.Enrolment.GetEpochNumber() != 2 || d.Enrolment.GetStudents() != 55 {
		t.Fatalf("the card: %v %v", d, err)
	}
	if got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: lara}); err != nil || got.Plan.GetTargetMaxTenths() != 240 {
		t.Fatalf("the plan: %v %v", got, err)
	}
	// A guardian's or staff person page has no plan.
	if got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: s.user("Lukas", "Meier")}); err != nil || got.Plan != nil {
		t.Fatalf("a teacher: %v %v", got, err)
	}

	// A coach move tells the features inside its transaction; a feature's error rolls it back.
	if _, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(60), StudentIds: []string{lara}, CoachUserId: petra}); err != nil {
		t.Fatal(err)
	}
	if f.called != 1 || len(f.moved) != 1 || f.moved[0] != lara || len(f.coach) != 2 {
		t.Fatalf("the follow-up: %+v", f)
	}
	f.err = errors.New("boom")
	if _, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{}); code(err) != 13 {
		t.Fatalf("a failing feature: %v", err)
	}
	if _, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: lara}); code(err) != 13 {
		t.Fatalf("a failing feature: %v", err)
	}
	lukas := s.user("Lukas", "Meier")
	if _, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(61), StudentIds: []string{lara}, CoachUserId: lukas}); err == nil {
		t.Fatal("a failing feature rolls the move back")
	}
	if got := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, lara); got != petra {
		t.Fatalf("the coach is unchanged: %v", got)
	}
}
