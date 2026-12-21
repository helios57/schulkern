package plans_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-15.S10, UJ-02.S16: a draw that fails in the middle (the run row, its audit row, the enrolments, the moves to the
// alternative, the notices, the live events) returns the error to the job runner and leaves nothing drawn, so the job's retry
// draws once and the same way; the offering that fits everyone is confirmed in the same transaction.
func TestDraw_failedDrawLeavesNothingAndRetries(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(4)
	limited := s.offer("Töpfern", 2, 4, 4, 1, true)
	alt := s.offer("Zeichnen", 2, 4, 4, 0, true)
	fits := s.offer("Theater", 3, 2, 2, 5, true)
	for _, p := range people[:3] {
		if _, err := s.svc.Enrol(s.as(p), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: limited, AlternativeOfferingId: alt}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.svc.Enrol(s.as(people[3]), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: fits}); err != nil {
		t.Fatal(err)
	}
	epoch, closes := s.closes()
	if err := catalog.ScheduleDraw(context.Background(), s.pool, s.clock.Now(), epoch, mustDates(t, s, epoch)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ table, op string }{
		{"draw_runs", "INSERT"}, {"admin_audit_log", "INSERT"}, {"enrolments", "UPDATE"}, {"enrolments", "INSERT"},
		{"draw_runs", "UPDATE"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		err := s.draw(closes)
		undo()
		if err == nil {
			t.Errorf("a draw with %s %s failing succeeded", c.table, c.op)
		}
		if s.count(`SELECT count(*) FROM draw_runs`) != 0 || s.count(`SELECT count(*) FROM enrolments WHERE status IN ('CONFIRMED', 'WAITLISTED')`) != 0 {
			t.Fatalf("a failed draw (%s %s) left a trace", c.table, c.op)
		}
	}
	if err := s.draw(closes); err != nil {
		t.Fatalf("the draw once the database works: %v", err)
	}
	if s.count(`SELECT count(*) FROM draw_runs`) != 1 || s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, limited) != 1 {
		t.Fatal("the retry draws once")
	}
	// The two who lost the place in Töpfern land in the alternative they named, once.
	if n := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, alt); n != 2 {
		t.Errorf("%d students in the alternative, want the two losers", n)
	}
	if st, _ := s.status(people[3], fits); st != "CONFIRMED" {
		t.Errorf("the offering that fits everyone: %q", st)
	}
}
