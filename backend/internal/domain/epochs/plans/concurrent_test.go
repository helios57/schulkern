package plans_test

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The lock order and the deadlock retry of lock.go against a clone of the fixtures: commands on the same
// plan and on the same offerings at once never end in INTERNAL.

// A rejection stands: a pick that names it as the enrolment it replaces is refused and leaves it alone.
func TestEnrol_replacingARejectionIsRefused(t *testing.T) {
	w := decideSite(t, 0)
	id := w.pending(w.studentUser)
	if _, err := w.decide(w.teacher, id, false, "Nein"); err != nil {
		t.Fatal(err)
	}
	me := w.as(w.studentUser)
	other := w.offer("Töpfern", 2, 4, 4, 0, true)
	if _, err := w.enrol(me, other, id); code(err) != codes.FailedPrecondition {
		t.Fatalf("replacing a rejected enrolment: %v", err)
	}
	if n := w.count(`SELECT count(*)::integer FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'REJECTED'`, id); n != 1 {
		t.Fatal("the rejection was erased")
	}
	if _, err := w.enrol(me, w.offering, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("enrolling again: %v", err)
	}
}

// both runs two calls at the same instant and returns their errors.
func both(a, b func() error) (error, error) {
	start := make(chan struct{})
	ea, eb := make(chan error, 1), make(chan error, 1)
	go func() { <-start; ea <- a() }()
	go func() { <-start; eb <- b() }()
	close(start)
	return <-ea, <-eb
}

// The coach accepts a pending enrolment while the student picks another offering: both succeed.
func TestConcurrent_decideAndEnrolOnOnePlan(t *testing.T) {
	w := decideSite(t, 0)
	id := w.pending(w.studentUser)
	other := w.offer("Töpfern", 2, 4, 4, 0, true)
	var picked *epochsv1.EnrolResponse
	errDecide, errEnrol := both(
		func() error { _, err := w.decide(w.teacher, id, true, ""); return err },
		func() (err error) { picked, err = w.enrol(w.as(w.studentUser), other, ""); return err })
	if errDecide != nil || errEnrol != nil {
		t.Fatalf("decide: %v, enrol: %v", errDecide, errEnrol)
	}
	if st, _ := w.status(w.studentUser, w.offering); st != "CONFIRMED" {
		t.Fatalf("the accepted enrolment is %s", st)
	}
	if picked.Enrolment.GetStatus() != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("the new pick is %v", picked.Enrolment.GetStatus())
	}
}

// Two students swap their places between the same two full offerings in opposite directions at once:
// both succeed, and each ends with the other's place.
func TestConcurrent_swapBetweenTwoFullOfferings(t *testing.T) {
	s := newSite(t)
	a := s.offer("Töpfern", 2, 4, 4, 1, true)
	b := s.offer("Töpfern", 2, 4, 4, 1, true)
	people := s.students(2)
	first, err := s.enrol(s.as(people[0]), a, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.enrol(s.as(people[1]), b, "")
	if err != nil {
		t.Fatal(err)
	}
	_, closes := s.closes()
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	// The window is open again for the swap (a reopened window or a draw run early).
	s.clock.Set(closes.Add(-time.Minute))
	for i, p := range people {
		held := []string{a, b}[i]
		if st, _ := s.status(p, held); st != "CONFIRMED" {
			t.Fatalf("student %d holds %s before the swap", i, st)
		}
	}
	errA, errB := both(
		func() error { _, err := s.enrol(s.as(people[0]), b, first.Enrolment.Id); return err },
		func() error { _, err := s.enrol(s.as(people[1]), a, second.Enrolment.Id); return err })
	if errA != nil || errB != nil {
		t.Fatalf("swap: %v, %v", errA, errB)
	}
	if st, _ := s.status(people[0], b); st != "CONFIRMED" {
		t.Fatalf("the first student's new place is %s", st)
	}
	if st, _ := s.status(people[1], a); st != "CONFIRMED" {
		t.Fatalf("the second student's new place is %s", st)
	}
	for _, o := range []string{a, b} {
		if n := s.count(`SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, o); n != 1 {
			t.Fatalf("%d confirmed in one offering", n)
		}
	}
}
