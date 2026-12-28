package plans_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Trial participation of slice 2B.8 (UJ-15.S29; REQ-CUST-ACAD-021) against a clone of the fixtures.

func (s *site) trial(ctx context.Context, offering, note string) (*epochsv1.EnrolResponse, error) {
	return s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: offering, StudentNote: note, Trial: true})
}

func (s *site) convert(ctx context.Context, enrolment, alternative string) (*epochsv1.ConvertTrialResponse, error) {
	return s.svc.ConvertTrial(ctx, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), EnrolmentId: enrolment, AlternativeOfferingId: alternative})
}

func (s *site) places(offering string) (enrolled, requested int32) {
	s.t.Helper()
	nora := s.as(s.students(1)[0])
	epoch, _ := s.closes()
	grid, err := s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{EpochId: epoch})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, o := range grid.Offerings {
		if o.Id == offering {
			return o.Enrolled, o.Requested
		}
	}
	s.t.Fatalf("offering %s is not in the grid", offering)
	return 0, 0
}

// UJ-15.S29
func TestTrial_holdsNothingAndConvertsToARequest(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(3)
	nora := s.as(people[0])
	handarbeit := s.offer("Töpfern", 2, 3, 3, 2, true)

	// A trial takes effect at once: CONFIRMED with the flag, no warning, nobody decides it; it counts no WS (shown as trial_tenths)
	// and holds no place.
	got, err := s.trial(nora, handarbeit, "")
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || !got.Enrolment.Trial ||
		len(got.Enrolment.Warnings) != 0 || got.Plan.TotalTenths != 0 || got.Plan.TrialTenths == 0 {
		t.Fatalf("the trial: %v %v", got, err)
	}
	if e, r := s.places(handarbeit); e != 0 || r != 0 {
		t.Fatalf("a trial holds no place: %d confirmed, %d requested", e, r)
	}
	// The same pick again is the same answer.
	if again, err := s.trial(nora, handarbeit, ""); err != nil || again.Enrolment.Id != got.Enrolment.Id {
		t.Fatalf("again: %v %v", again, err)
	}

	// Still no place, no WS, no draw.
	for _, p := range people[1:] {
		if _, err := s.enrol(s.as(p), handarbeit, ""); err != nil {
			t.Fatal(err)
		}
	}
	_, closes := s.closes()
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.places(handarbeit); e != 2 {
		t.Fatalf("two real places taken by the others: %d", e)
	}
	epoch, _ := s.closes()
	plan, _ := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{EpochId: epoch})
	if plan.Plan.TotalTenths != 0 || !plan.Plan.Enrolments[0].Trial || plan.Plan.Enrolments[0].Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("the accepted trial: %v", plan.Plan)
	}
}

// UJ-15.S29
func TestConvertTrial(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.students(1)[0])
	limited := s.offer("Töpfern", 2, 3, 3, 10, true)
	free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	clashing := s.offer("Zeichnen", 2, 3, 3, 0, true)

	// A regular enrolment is no trial; an unknown or foreign one does not exist.
	regular, err := s.enrol(nora, free, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.convert(nora, regular.Enrolment.Id, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("a regular enrolment: %v", err)
	}
	if _, err := s.convert(nora, key(), ""); code(err) != codes.NotFound {
		t.Fatalf("unknown: %v", err)
	}

	// Inside the window, with a maximum and no warning: REQUESTED, and the WS count from now on.
	trial, err := s.trial(nora, limited, "")
	if err != nil {
		t.Fatal(err)
	}
	before := trial.Plan.TotalTenths
	got, err := s.convert(nora, trial.Enrolment.Id, "")
	if err != nil || got.Enrolment.Trial || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED ||
		len(got.Enrolment.Warnings) != 0 || got.Plan.TotalTenths <= before {
		t.Fatalf("converted: %v %v", got, err)
	}
	if _, r := s.places(limited); r != 1 {
		t.Fatalf("one place asked for: %d", r)
	}
	// Now regular: converting again is refused.
	if _, err := s.convert(nora, trial.Enrolment.Id, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("twice: %v", err)
	}

	// A trial in the window of another choice shows the clash and stays confirmed; converted it keeps the clash and waits for a decision.
	t2, err := s.trial(nora, clashing, "Nur kurz")
	if err != nil || !slices.Contains(t2.Enrolment.Warnings, plans.WarnClash) ||
		t2.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("a trial that clashes: %v %v", t2, err)
	}
	c2, err := s.convert(nora, t2.Enrolment.Id, "")
	if err != nil || c2.Enrolment.Trial || c2.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING ||
		!slices.Equal(c2.Enrolment.Warnings, []string{plans.WarnClash}) {
		t.Fatalf("converted with a clash: %v %v", c2, err)
	}
}

// UJ-15.S29
func TestConvertTrial_alternativeUnlimitedAndWindow(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.students(1)[0])
	limited := s.offer("Töpfern", 2, 4, 4, 5, true)
	alt := s.offer("Zeichnen", 2, 4, 4, 0, true)
	free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)

	// An unlimited offering is CONFIRMED at once and counts its WS.
	tf, _ := s.trial(nora, free, "")
	if got, err := s.convert(nora, tf.Enrolment.Id, ""); err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || got.Plan.TotalTenths == 0 {
		t.Fatalf("unlimited: %v %v", got, err)
	}
	// The alternative of a place asked for is checked; a bad one is INVALID_ARGUMENT, a good one is kept.
	tl, _ := s.trial(nora, limited, "")
	if _, err := s.convert(nora, tl.Enrolment.Id, free); code(err) != codes.InvalidArgument {
		t.Fatalf("a wrong alternative: %v", err)
	}
	if _, err := s.convert(nora, tl.Enrolment.Id, "x"); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad alternative ID: %v", err)
	}
	if got, err := s.convert(nora, tl.Enrolment.Id, alt); err != nil || got.Enrolment.AlternativeOfferingId != alt {
		t.Fatalf("the alternative: %v %v", got, err)
	}

	// After the window and before it opens she converts nothing herself; the trial stays as it is.
	late := s.offer("Theater", 3, 1, 1, 0, true)
	tt, _ := s.trial(nora, late, "")
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Minute))
	if got, err := s.convert(nora, tt.Enrolment.Id, ""); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != plans.ReasonEnrolmentClosed {
		t.Fatalf("after the window: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND trial AND status = 'CONFIRMED'`, tt.Enrolment.Id); n != 1 {
		t.Fatal("the refused conversion changed the trial")
	}
	s.clock.Set(time.Date(2026, 9, 1, 8, 0, 0, 0, closes.Location()))
	to, err := s.svc.ConvertTrial(nora, &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), EnrolmentId: tt.Enrolment.Id})
	if code(err) != codes.FailedPrecondition || to != nil {
		t.Fatalf("before the window: %v", err)
	}
}

// UJ-15.S29
func TestConvertTrial_denied(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(2)
	nora, mira := s.as(people[0]), s.as(people[1])
	free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	tf, _ := s.trial(nora, free, "")

	if _, err := s.svc.ConvertTrial(context.Background(), &epochsv1.ConvertTrialRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	// A teacher who neither teaches the offering nor coaches her.
	teacher := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN (
		SELECT owner_user_id FROM modules WHERE title = 'Geschichte: Entdeckungen'
		UNION SELECT coalesce(se.coach_user_id, c.class_teacher_user_id) FROM student_enrollments se JOIN classes c USING (class_id)
		JOIN students st ON st.student_id = se.student_id WHERE st.user_id = $2::uuid) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), s.students(1)[0]))
	if _, err := s.convert(teacher, tf.Enrolment.Id, ""); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher: %v", err)
	}
	// Another student's trial does not exist for her.
	if _, err := s.convert(mira, tf.Enrolment.Id, ""); code(err) != codes.NotFound {
		t.Fatalf("another student: %v", err)
	}
	for _, bad := range []*epochsv1.ConvertTrialRequest{
		{IdempotencyKey: "x", EnrolmentId: tf.Enrolment.Id},
		{IdempotencyKey: key(), EnrolmentId: "x"},
		{IdempotencyKey: key(), EnrolmentId: tf.Enrolment.Id, AlternativeOfferingId: "x"},
	} {
		if _, err := s.svc.ConvertTrial(nora, bad); code(err) != codes.InvalidArgument {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	// A rejected trial is no trial to convert.
	if _, err := s.pool.Exec(context.Background(), `UPDATE enrolments SET status = 'REJECTED', decision_comment = 'nein' WHERE enrolment_id = $1::uuid`, tf.Enrolment.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.convert(nora, tf.Enrolment.Id, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("rejected: %v", err)
	}
}

// A trial pick of a two-window offering does not clear the choice that stood alone in its second window.
func TestTrial_doesNotClearAChoice(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.students(1)[0])
	second := s.offer("Mathematik: Prozentrechnen", 1, 5, 5, 0, true)
	long := s.offer("Theater", 1, 4, 5, 0, true)
	if _, err := s.enrol(nora, second, ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.trial(nora, long, "")
	if err != nil || len(got.Plan.Enrolments) != 2 || !slices.Contains(got.Enrolment.Warnings, plans.WarnClash) {
		t.Fatalf("the choice stays and the trial warns: %v %v", got, err)
	}
}

// A write that fails in the middle of a conversion is INTERNAL and leaves the trial as it was.
func TestConvertTrial_failure(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.students(1)[0])
	free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	tf, _ := s.trial(nora, free, "")
	undo := s.plant("enrolments", "UPDATE")
	if _, err := s.convert(nora, tf.Enrolment.Id, ""); code(err) != codes.Internal {
		t.Fatalf("a failing write: %v", err)
	}
	undo()
	if got, err := s.convert(nora, tf.Enrolment.Id, ""); err != nil || got.Enrolment.Trial {
		t.Fatalf("converted after the failure: %v %v", got, err)
	}
}

// UJ-15.S28: a trial in an offering without a fixed time counts neither a module nor a WS (REQ-CUST-ACAD-021).
func TestTrial_withoutFixedTimeCountsNothing(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.students(1)[0])
	free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	got, err := s.trial(nora, free, "")
	if err != nil || !got.Enrolment.Trial || got.Plan.TotalTenths != 0 || got.Plan.TrialTenths == 0 {
		t.Fatalf("the trial: %v %v", got, err)
	}
	epoch, _ := s.closes()
	plan, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{EpochId: epoch})
	// The trial is the plan's only enrolment and carries the flag the planner leaves out of the module count.
	if err != nil || plan.Plan.TotalTenths != 0 || plan.Plan.TrialTenths == 0 || len(plan.Plan.Enrolments) != 1 || !plan.Plan.Enrolments[0].Trial {
		t.Fatalf("the plan: %v %v", plan, err)
	}
}

// UJ-15.S28: the module count of the plan leaves out a trial and Lernzeit and counts the other enrolments, so the
// planner and the search list read the same number (REQ-CUST-ACAD-021).
func TestPlan_moduleCountLeavesOutTrialAndStudyTime(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.students(1)[0])
	s.mustExec(`UPDATE modules SET kind = 'STUDY_TIME', workload_ws = NULL WHERE title = 'Theater'`)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	lern := s.offer("Theater", 2, 2, 2, 0, true)
	free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	for _, id := range []string{math, lern} {
		if _, err := s.enrol(nora, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.trial(nora, free, ""); err != nil {
		t.Fatal(err)
	}
	epoch, _ := s.closes()
	got, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{EpochId: epoch})
	if err != nil || len(got.Plan.Enrolments) != 3 || got.Plan.ModuleCount != 1 {
		t.Fatalf("module count: %v %v", got, err)
	}
}
