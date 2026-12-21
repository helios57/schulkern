package plans_test

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func (s *site) schoolAdmin() context.Context {
	return s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
}

// linkSeries links the offerings as the school admin.
func (s *site) linkSeries(anchor string, others ...string) {
	s.t.Helper()
	if _, err := s.off.SaveOfferingSeries(s.schoolAdmin(), &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: anchor, LinkedOfferingIds: others}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) enrolSeries(ctx context.Context, offering string, from int32, student string) (*epochsv1.EnrolSeriesResponse, error) {
	return s.svc.EnrolSeries(ctx, &epochsv1.EnrolSeriesRequest{IdempotencyKey: key(), OfferingId: offering, FromEpochNumber: from, StudentId: student})
}

func enrolled(t *testing.T, s *site, student string, offerings ...string) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM enrolments e JOIN epoch_plans p ON p.plan_id = e.plan_id
		WHERE p.student_id = $1::uuid AND e.offering_id = ANY($2::uuid[]) AND e.status <> 'CANCELLED'`, student, offerings).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// UJ-15.S41 (Go side): EnrolSeries enrols the student from an epoch on, each epoch under its own rules, all or nothing, and a
// confirmed plan of one of the epochs refuses the whole action for the student and her guardians.
func TestEnrolSeries(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	noraID := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	jonasID := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id OFFSET 1 LIMIT 1`)
	// Zeichnen in every epoch, Epoch 3 limited to one place; the window of Epoch 1 has closed.
	one, two, three, four, five := s.offerInEpoch(1, "Zeichnen", 2, 3, 3, 0), s.offerInEpoch(2, "Zeichnen", 2, 3, 3, 0),
		s.offerInEpoch(3, "Zeichnen", 2, 3, 3, 1), s.offerInEpoch(4, "Zeichnen", 2, 3, 3, 0), s.offerInEpoch(5, "Zeichnen", 2, 3, 3, 0)
	alone := s.offerInEpoch(3, "Mathematik: Prozentrechnen", 1, 4, 4, 0)
	s.linkSeries(two, one, three, four, five)
	all := []string{one, two, three, four, five}

	// Before the year planning Epoch 3 takes nothing: the whole action is refused, nothing is enrolled.
	if _, err := s.enrolSeries(nora, two, 3, ""); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "window_not_open" {
		t.Fatalf("before the date: %v", err)
	}
	if enrolled(t, s, noraID, all...) != 0 {
		t.Fatal("a refused action enrolled")
	}

	s.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 10, Day: 6})
	// The arguments.
	for name, req := range map[string]*epochsv1.EnrolSeriesRequest{
		"offering_id":       {IdempotencyKey: key(), OfferingId: "x", FromEpochNumber: 3},
		"from_epoch_number": {IdempotencyKey: key(), OfferingId: two, FromEpochNumber: 0},
		"idempotency_key":   {IdempotencyKey: "x", OfferingId: two, FromEpochNumber: 3},
		"series":            {IdempotencyKey: key(), OfferingId: alone, FromEpochNumber: 3},
	} {
		if _, err := s.svc.EnrolSeries(nora, req); code(err) != codes.InvalidArgument || status.Convert(err).Message() != name {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.enrolSeries(nora, two, 6, ""); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "from_epoch_number" {
		t.Errorf("after the last epoch: %v", err)
	}
	if _, err := s.enrolSeries(nora, key(), 3, ""); code(err) != codes.NotFound {
		t.Errorf("an offering that does not exist: %v", err)
	}
	// The student must be one the caller may change.
	if _, err := s.enrolSeries(nora, two, 3, jonasID); code(err) != codes.PermissionDenied {
		t.Errorf("another student: %v", err)
	}

	// UJ-15.S41: from Epoch 3, Epoch 3 limited (REQUESTED), 4 and 5 confirmed, nothing in Epoch 2 or 1.
	req := &epochsv1.EnrolSeriesRequest{IdempotencyKey: key(), OfferingId: two, FromEpochNumber: 3}
	got, err := s.svc.EnrolSeries(nora, req)
	if err != nil || !slices.Equal(got.EpochNumbers, []int32{3, 4, 5}) || len(got.Enrolments) != 3 {
		t.Fatalf("from Epoch 3: %v %v", got, err)
	}
	for i, want := range []epochsv1.EnrolmentStatus{epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED, epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED} {
		if got.Enrolments[i].Status != want || len(got.Enrolments[i].Warnings) != 0 {
			t.Errorf("epoch %d: %v", got.EpochNumbers[i], got.Enrolments[i])
		}
	}
	if enrolled(t, s, noraID, three, four, five) != 3 || enrolled(t, s, noraID, one, two) != 0 {
		t.Fatal("the enrolments are not the ones from Epoch 3")
	}
	// A retry with the key and the same action with a new key answer the same and enrol nothing twice.
	if again, err := s.svc.EnrolSeries(nora, req); err != nil || !slices.Equal(again.EpochNumbers, got.EpochNumbers) || again.Enrolments[1].Id != got.Enrolments[1].Id {
		t.Errorf("a retry: %v %v", again, err)
	}
	if again, err := s.enrolSeries(nora, five, 3, ""); err != nil || again.Enrolments[0].Id != got.Enrolments[0].Id {
		t.Errorf("the same action again: %v %v", again, err)
	}

	// One epoch is removed like any enrolment (UJ-15.S41); the others stay.
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: got.Enrolments[1].Id}); err != nil || enrolled(t, s, noraID, three, five) != 2 || enrolled(t, s, noraID, four) != 0 {
		t.Errorf("removing Epoch 4: %v", err)
	}

	// From Epoch 1 the closed window keeps its warning, as for a single enrolment.
	all1, err := s.enrolSeries(s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id OFFSET 1 LIMIT 1`)), two, 1, "")
	if err != nil || !slices.Equal(all1.EpochNumbers, []int32{1, 2, 3, 4, 5}) ||
		all1.Enrolments[0].Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || !slices.Contains(all1.Enrolments[0].Warnings, plans.WarnWindowClosed) {
		t.Fatalf("from Epoch 1: %v %v", all1, err)
	}

	// A plan the coach confirmed refuses the whole action of the student, whichever epoch it is, before any other answer; staff on her
	// behalf are not refused and the plan stays confirmed.
	s.enrol(nora, s.offerInEpoch(5, "Theater", 3, 1, 1, 0), "")
	s.confirmEpochPlan(nora, noraID, 5)
	if _, err := s.enrolSeries(nora, three, 2, ""); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != plans.ReasonPlanConfirmed {
		t.Fatalf("a confirmed plan: %v", err)
	}
	if enrolled(t, s, noraID, two) != 0 {
		t.Fatal("a refused action enrolled in Epoch 2")
	}
	coach := s.as(s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, noraID))
	if done, err := s.enrolSeries(coach, three, 2, noraID); err != nil || !slices.Equal(done.EpochNumbers, []int32{2, 3, 4, 5}) || enrolled(t, s, noraID, two) != 1 {
		t.Fatalf("her coach: %v %v", done, err)
	}
	if st := s.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = (SELECT epoch_id FROM epochs WHERE number = 5)`, noraID); st != "CONFIRMED" {
		t.Errorf("the plan of Epoch 5 is %s", st)
	}
}
