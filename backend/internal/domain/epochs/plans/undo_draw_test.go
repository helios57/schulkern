package plans_test

import (
	"slices"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// undoAfterDraw is a full offering after its draw, with its window open again, and the people of its waitlist in their order.
type undoAfterDraw struct {
	*site
	limited, other string
	winner         string
	waiting        []string
}

func newUndoAfterDraw(t *testing.T) *undoAfterDraw {
	t.Helper()
	s := newSite(t)
	w := &undoAfterDraw{site: s, limited: s.offer("Töpfern", 2, 4, 4, 1, true), other: s.offer("Theater", 2, 4, 4, 0, true)}
	people := s.students(4)
	for _, p := range people {
		if _, err := s.svc.Enrol(s.as(p), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: w.limited, AlternativeOfferingId: w.other}); err != nil {
			t.Fatal(err)
		}
	}
	epoch, closes := s.closes()
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	s.mustExec(`UPDATE epochs SET enrolment_window = tstzrange(lower(enrolment_window), upper(enrolment_window) + interval '3 days') WHERE epoch_id = $1::uuid`, epoch)
	s.clock.Set(closes.Add(time.Minute))
	for _, p := range people {
		if st, _ := s.status(p, w.limited); st == "CONFIRMED" {
			w.winner = p
		} else {
			w.waiting = append(w.waiting, p)
		}
	}
	slices.SortFunc(w.waiting, func(a, b string) int {
		_, x := s.status(a, w.limited)
		_, y := s.status(b, w.limited)
		return x - y
	})
	if w.winner == "" || len(w.waiting) != 3 {
		t.Fatalf("the draw: %s, %v", w.winner, w.waiting)
	}
	return w
}

func (w *undoAfterDraw) remove(who string) string {
	w.t.Helper()
	got, err := w.removeSet(w.as(who), "", w.enrolmentsOf(w.studentOf(who), w.limited)...)
	if err != nil || got.RemovalId == "" {
		w.t.Fatalf("%v %v", got, err)
	}
	return got.RemovalId
}

func (w *undoAfterDraw) back(who, removal string) *epochsv1.RestoredModule {
	w.t.Helper()
	got, err := w.undo(w.as(who), "", removal)
	if err != nil || len(got.Modules) != 1 {
		w.t.Fatalf("%v %v", got, err)
	}
	// The answer says the place that every other screen shows: the one of the plan.
	for _, en := range got.Plan.GetEnrolments() {
		if en.OfferingId == w.limited && en.WaitlistPosition != got.Modules[0].Position {
			w.t.Errorf("the answer says %d, the plan %d", got.Modules[0].Position, en.WaitlistPosition)
		}
	}
	return got.Modules[0]
}

// UJ-15.S25 (Go side; REQ-CUST-ACAD-008): the place on the waitlist that an undo names is the one the plan shows, and a change of it is said, also
// when nobody took her number: somebody in front of her came back or left.
func TestUndo_placeOnTheWaitlist(t *testing.T) {
	t.Parallel()
	w := newUndoAfterDraw(t)
	first, second, third := w.waiting[0], w.waiting[1], w.waiting[2]
	is := func(name string, m *epochsv1.RestoredModule, old, now int32) {
		t.Helper()
		if m.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED || m.OldPosition != old || m.Position != now {
			t.Errorf("%s: %v, want %d and %d", name, m, old, now)
		}
	}
	is("nothing happened", w.back(third, w.remove(third)), 3, 3)
	hers := w.remove(third)
	in := w.remove(first)
	is("one in front left", w.back(third, hers), 3, 2)
	hers = w.remove(third)
	is("the first is back", w.back(first, in), 1, 1)
	is("one in front came back", w.back(third, hers), 2, 3)
	hers = w.remove(second)
	is("in the middle", w.back(second, hers), 2, 2)
}

// UJ-15.S25 (Go side; REQ-CUST-ACAD-008): the draw left her on the waitlist and gave her the alternative. Undoing the removal of the place on the waitlist keeps
// the link, so a promotion takes the alternative back: she never has both places. An alternative she picked herself is left out and named.
func TestUndo_alternativeOfTheDraw(t *testing.T) {
	t.Parallel()
	w := newUndoAfterDraw(t)
	who := w.waiting[0]
	student := w.studentOf(who)
	holds := func(offering string) string {
		return w.id(`SELECT coalesce((SELECT en.status FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid AND en.status <> 'CANCELLED'), 'none')`, student, offering)
	}
	if holds(w.other) != "CONFIRMED" {
		t.Fatalf("the draw gave her %s", holds(w.other))
	}
	if m := w.back(who, w.remove(who)); m.AlternativeGone || m.Status != m.OldStatus || len(m.NewWarnings) != 0 {
		t.Errorf("the alternative she has through this enrolment: %v", m)
	}
	// The place becomes free while hers is removed: the undo moves the waitlist up as a promotion does.
	hers := w.remove(who)
	w.remove(w.waiting[1])
	w.remove(w.waiting[2])
	w.remove(w.winner)
	if m := w.back(who, hers); m.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || holds(w.limited) != "CONFIRMED" || holds(w.other) != "none" {
		t.Errorf("promoted: %v, %s and %s", m, holds(w.limited), holds(w.other))
	}

	// And with the promotion after the undo.
	w = newUndoAfterDraw(t)
	who = w.waiting[0]
	student = w.studentOf(who)
	w.back(who, w.remove(who))
	w.remove(w.winner)
	if holds(w.limited) != "CONFIRMED" || holds(w.other) != "none" {
		t.Errorf("promoted after the undo: %s and %s", holds(w.limited), holds(w.other))
	}
}

// UJ-15.S25 (Go side; REQ-CUST-ACAD-008): whoever makes a removed enrolment active again, its old removal is over: a later undo of it changes nothing.
func TestUndo_overOnceActiveAgain(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	user := s.students(1)[0]
	student := s.studentOf(user)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	if _, err := s.enrol(s.as(user), math, ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.removeSet(s.as(user), "", s.enrolmentsOf(student, math)...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plans.NewAdminService(s.svc).EnrolStudents(s.schoolAdmin(), &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: math, StudentIds: []string{student}}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*)::integer FROM enrolments WHERE status = 'CONFIRMED' AND coalesce(undo_id::text, undo_by::text, undo_status, undo_slot) IS NULL AND undo_causes IS NULL AND undo_version IS NULL`); n != 1 {
		t.Error("the old removal is still remembered")
	}
	if _, err := s.undo(s.as(user), "", got.RemovalId); msg(err) != "removal" {
		t.Errorf("the undo of the old removal: %v", err)
	}
}
