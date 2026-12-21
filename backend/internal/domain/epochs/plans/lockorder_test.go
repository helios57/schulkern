package plans_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A student's Withdraw that promotes a waitlisted student out of her alternative locks that alternative last
// (it is the one offering a promotion locks late), while the cancel of the alternative holds it and rewrites
// the enrolments. The two cross, PostgreSQL aborts the one that asked last, and that one runs again (the
// retry of catalog.Retried): both commands end with the data they would have left one after the other.
// UJ-17.S40, UJ-17.E43
func TestConcurrent_withdrawPromotesWhileTheAlternativeIsCancelled(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(3)
	z := s.offer("Töpfern", 2, 4, 4, 1, true)
	y := s.offer("Zeichnen", 2, 4, 4, 0, true)
	admin := s.staff(authz.RoleSchoolAdmin)
	// One student holds Y on her own, two ask for the only place of Z with Y as the alternative.
	if _, err := s.enrol(s.as(people[2]), y, ""); err != nil {
		t.Fatal(err)
	}
	for _, u := range people[:2] {
		if _, err := s.svc.Enrol(s.as(u), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: z, AlternativeOfferingId: y}); err != nil {
			t.Fatal(err)
		}
	}
	_, closes := s.closes()
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	// The window is open for the removal again (as in the swap above).
	s.clock.Set(closes.Add(-time.Minute))
	winner, loser := people[0], people[1]
	if st, _ := s.status(winner, z); st != "CONFIRMED" {
		winner, loser = loser, winner
	}
	if st, _ := s.status(winner, z); st != "CONFIRMED" {
		t.Fatalf("no winner: %s", st)
	}
	if st, _ := s.status(loser, z); st != "WAITLISTED" {
		t.Fatalf("the loser is %s", st)
	}
	if st, _ := s.status(loser, y); st != "CONFIRMED" {
		t.Fatalf("the draw did not move the loser into the alternative: %s", st)
	}
	held := s.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		WHERE st.user_id = $1::uuid AND en.offering_id = $2::uuid`, winner, z)

	// The cancel takes the offering and then waits for the enrolment of the student who holds Y on her own (a
	// held lock; hers is the first row it rewrites). The withdrawal takes the loser's enrolment in Y and then
	// asks for the offering, which the cancel holds. When the held lock goes, the cancel asks for the loser's
	// enrolment: a cycle, and PostgreSQL aborts the one that asked last, the cancel.
	hold, err := s.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(context.Background())
	if _, err := hold.Exec(context.Background(), `
		SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		WHERE st.user_id = $1::uuid AND en.offering_id = $2::uuid FOR UPDATE OF en`, people[2], y); err != nil {
		t.Fatal(err)
	}
	// waiting tells when n backends wait for a lock and have done so for longer than twice the deadlock timeout:
	// PostgreSQL has looked for a cycle on behalf of each of them by then and found none, so it is the one
	// who asks for a lock last, after the release below, that finds the cycle and is aborted (n 0: any age).
	waiting := func(n int, settled bool) func() bool {
		return func() bool {
			age := "TRUE"
			if settled {
				age = "clock_timestamp() - query_start > 2 * current_setting('deadlock_timeout')::interval"
			}
			return s.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND `+age) >= n
		}
	}
	cancelled := make(chan error, 1)
	var cancelOut *epochsv1.CancelOfferingResponse
	go func() {
		var err error
		cancelOut, err = s.off.CancelOffering(admin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: y, Message: "Nicht durchführbar"})
		cancelled <- err
	}()
	testfx.Eventually(t, "the cancel waits for the enrolment", waiting(1, false))
	withdrawn := make(chan error, 1)
	go func() {
		_, err := s.svc.Withdraw(s.as(winner), &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: held})
		withdrawn <- err
	}()
	testfx.Eventually(t, "the withdrawal waits for the offering, the cancel for the enrolment", func() bool {
		select {
		case err := <-withdrawn:
			t.Fatalf("the withdrawal ended early: %v", err)
		default:
		}
		return waiting(2, true)()
	})
	if err := hold.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-cancelled; err != nil {
		t.Fatalf("the cancel: %v", err)
	}
	if err := <-withdrawn; err != nil {
		t.Fatalf("the withdrawal: %v", err)
	}

	// The end state is that of the two commands one after the other, whichever came first.
	if cancelOut.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED || cancelOut.Enrolments == 0 {
		t.Fatalf("the cancel's answer: %v", cancelOut)
	}
	if st, _ := s.status(winner, z); st != "CANCELLED" {
		t.Fatalf("the withdrawn enrolment is %s", st)
	}
	if st, _ := s.status(loser, z); st != "CONFIRMED" {
		t.Fatalf("the waitlisted student was not promoted: %s", st)
	}
	if st, _ := s.status(loser, y); st != "CANCELLED" {
		t.Fatalf("her place in the alternative is %s", st)
	}
	if st, _ := s.status(people[2], y); st != "CANCELLED" {
		t.Fatalf("the student of the cancelled offering is %s", st)
	}
	if s.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid AND status = $2`, y, offerings.Cancelled) != 1 {
		t.Fatal("the alternative is not cancelled")
	}
	// A run that was aborted wrote nothing: the family of the student of Y has exactly one notice of the cancel.
	if n := s.count(`SELECT count(*) FROM notifications WHERE related_id = $1::uuid AND kind = $2 AND user_id = $3::uuid`, y, offerings.KindOfferingCancelledPlan, people[2]); n != 1 {
		t.Fatalf("%d notices of the cancel for the student", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE related_id = $1::uuid AND action = 'OFFERING_CANCELLED'`, y); n != 1 {
		t.Fatalf("%d audit rows of the cancel", n)
	}
}
