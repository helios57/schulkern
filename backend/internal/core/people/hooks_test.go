package people_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The hooks of the enabled features (slice 2C.5; ADR-24): the dashboard card, the person page's plan and
// the follow-up of a coach move come from a PlanFacts a feature registers; without one nothing shows.

// call is one follow-up of a coach change.
type call struct{ students, coaches []string }

type facts struct {
	card     *corev1.EnrolmentStanding
	plan     *corev1.PlanStanding
	err      error
	moved    []string
	coach    []string
	called   int
	calls    []call
	actor    string
	levelFor string
	circle   []string
}

func (f *facts) Enrolment(context.Context, people.Querier, time.Time) (*corev1.EnrolmentStanding, error) {
	return f.card, f.err
}

func (f *facts) Plan(context.Context, people.Querier, time.Time, string) (*corev1.PlanStanding, error) {
	return f.plan, f.err
}

func (f *facts) CoachChanged(_ context.Context, _ people.Querier, _ time.Time, actor people.Actor, students, coaches []string) error {
	f.called++
	f.moved, f.coach = students, coaches
	f.actor = actor.UserID
	f.calls = append(f.calls, call{students, coaches})
	return f.err
}

func (f *facts) LevelChanged(_ context.Context, _ people.Querier, _ time.Time, student string, circle []string) error {
	f.levelFor, f.circle = student, circle
	return f.err
}

// OwnGridEnrolments: two enrolments, of which one lies in the grid of the level of her grade only.
func (f *facts) OwnGridEnrolments(ctx context.Context, tx people.Querier, _ time.Time, student string) ([]string, error) {
	var byHand bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_levels WHERE student_id = $1::uuid)`, student).Scan(&byHand); err != nil || byHand {
		return []string{"both"}, err
	}
	return []string{"both", "grade"}, f.err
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

// A move of students with different old coaches tells the features the old coach of each: nobody is taken from a coach another moved
// student had.
func TestHooks_aMoveNamesTheOldCoachOfEach(t *testing.T) {
	s := newSite(t)
	f := &facts{}
	hooks := &people.Hooks{}
	hooks.AddPlans(f)
	s.svc.WithHooks(hooks)
	lara, sofia := s.student("Lara", "Wenger"), s.student("Sofia", "Berisha")
	lukas, simon, petra := s.user("Lukas", "Meier"), s.user("Simon", "Hunziker"), s.user("Petra", "Lang")
	if _, err := s.svc.MoveCoachees(s.as("UP-09"), &corev1.MoveCoacheesRequest{IdempotencyKey: key(62), StudentIds: []string{lara, sofia}, CoachUserId: petra}); err != nil {
		t.Fatal(err)
	}
	if karin, _ := session.PrincipalFrom(s.as("UP-09")); f.actor != karin.UserID {
		t.Errorf("the actor of the move: %q", f.actor)
	}
	want := map[string][]string{lara: {lukas, petra}, sofia: {simon, petra}}
	if len(f.calls) != 2 {
		t.Fatalf("%d calls: %v", len(f.calls), f.calls)
	}
	for _, c := range f.calls {
		if len(c.students) != 1 || !reflect.DeepEqual(c.coaches, want[c.students[0]]) {
			t.Errorf("the call %v", c)
		}
	}
}

// The roster sync compares the coaches before and after its writes: a student with another coach is told to the features once, one
// who keeps hers and a new one are not; without a feature nothing is read. Every failed statement reaches the caller.
func TestHooks_coachesChanged(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	now := s.clock.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	lara, sofia := s.student("Lara", "Wenger"), s.student("Sofia", "Berisha")
	lukas, simon, petra := s.user("Lukas", "Meier"), s.user("Simon", "Hunziker"), s.user("Petra", "Lang")
	before, err := people.CoachesOf(bg, s.pool, today)
	if err != nil || before[lara] != lukas || before[sofia] != simon {
		t.Fatalf("before: Lara %q, Sofia %q, %v", before[lara], before[sofia], err)
	}
	f := &facts{}
	hooks := &people.Hooks{}
	hooks.AddPlans(f)
	if err := hooks.CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err != nil || len(f.calls) != 0 {
		t.Fatalf("nothing changed: %v %v", f.calls, err)
	}
	if _, err := s.pool.Exec(bg, `UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, lara, petra); err != nil {
		t.Fatal(err)
	}
	// Sofia is new since the first read.
	delete(before, sofia)
	if err := (&people.Hooks{}).CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err != nil {
		t.Fatalf("no feature: %v", err)
	}
	if err := hooks.CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err != nil || !reflect.DeepEqual(f.calls, []call{{[]string{lara}, []string{lukas, petra}}}) {
		t.Fatalf("Lara's change: %v %v", f.calls, err)
	}
	// Another class teacher, or none, changes the coach of who has no own one.
	class := s.id(`SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid`, sofia)
	if _, err := s.pool.Exec(bg, `UPDATE student_enrollments SET coach_user_id = CASE WHEN student_id = $1::uuid THEN NULL ELSE $2::uuid END WHERE class_id = $3::uuid`, sofia, petra, class); err != nil {
		t.Fatal(err)
	}
	if before, err = people.CoachesOf(bg, s.pool, today); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(bg, `UPDATE classes SET class_teacher_user_id = NULL WHERE class_id = $1::uuid`, class); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	if err := hooks.CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err != nil || !reflect.DeepEqual(f.calls, []call{{[]string{sofia}, []string{before[sofia]}}}) {
		t.Fatalf("no class teacher: %v %v", f.calls, err)
	}
	f.err = errors.New("boom")
	if err := hooks.CoachesChanged(bg, s.pool, now, today, people.Actor{UserID: petra}, before); err == nil {
		t.Error("a failing feature is swallowed")
	}
	f.err = nil
	everyContactStatementFails(t, "CoachesChanged", s.pool, func(tx *contactFailing) error {
		old, err := people.CoachesOf(bg, tx, today)
		if err != nil {
			return err
		}
		if err := people.LockStudents(bg, tx, []string{lara, sofia}); err != nil {
			return err
		}
		return hooks.CoachesChanged(bg, tx, now, today, people.Actor{UserID: petra}, old)
	})
}
