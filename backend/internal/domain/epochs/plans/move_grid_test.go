package plans_test

import (
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// toSpielhausen moves the class of a student to a second site with a grid of its own (the student's grid changes).
func (s *site) toSpielhausen(user string) {
	s.t.Helper()
	s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	site := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	s.id(`INSERT INTO time_grids (name, site_id) VALUES ('Spielhausen', $1::uuid) RETURNING time_grid_id::text`, site)
	s.mustExec(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, s.studentOf(user), site)
}

// UJ-17.S37, UJ-15.S38, REQ-CUST-ACAD-042: a target of another grid is not offered and a move to it is refused;
// an alternative of another grid is refused; a cancelled or rejected enrolment does not keep an offering visible.
func TestGrids_moveAndAlternativeStayOnTheStudentsGrid(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	admin := plans.NewAdminService(s.svc)
	adminCtx := s.staff(authz.RoleSchoolAdmin)
	user := s.students(1)[0]
	g1 := s.offer("Geografie: Alpen", 2, 2, 2, 0, true)
	g2 := s.offer("Geografie: Alpen", 2, 3, 3, 0, true)
	limited := s.offer("Töpfern", 1, 4, 4, 1, true)
	a1 := s.offer("Theater", 1, 4, 4, 0, true)
	a2 := s.offer("Theater", 1, 4, 4, 0, true)
	if _, err := s.enrol(s.as(user), g1, ""); err != nil {
		t.Fatal(err)
	}
	asked, err := s.enrol(s.as(user), limited, "")
	if err != nil {
		t.Fatal(err)
	}
	targets := func() int {
		page, err := admin.GetOfferingEnrolments(adminCtx, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: g1})
		if err != nil {
			t.Fatal(err)
		}
		return len(page.MoveTargets)
	}
	if targets() == 0 {
		t.Fatal("before the move to another site the other group is a target")
	}
	if _, err := s.svc.SetAlternative(s.as(user), &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: asked.Enrolment.Id, AlternativeOfferingId: a2}); err != nil {
		t.Fatalf("an alternative on her grid: %v", err)
	}

	s.toSpielhausen(user)
	if n := targets(); n != 0 {
		t.Errorf("targets of another grid: %d", n)
	}
	_, err = admin.MoveEnrolment(adminCtx, &epochsv1.MoveEnrolmentRequest{IdempotencyKey: key(), OfferingId: g1, StudentId: s.studentOf(user), TargetOfferingId: g2, Reason: "Wunsch"})
	if code(err) != codes.NotFound {
		t.Errorf("a move to another grid: %v", err)
	}
	_, err = s.svc.SetAlternative(s.as(user), &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: asked.Enrolment.Id, AlternativeOfferingId: a1})
	if code(err) != codes.InvalidArgument {
		t.Errorf("an alternative of another grid: %v", err)
	}

	// Her own enrolment keeps an offering of the former grid visible; once cancelled or rejected it does not.
	sees := func() bool {
		return s.id(`SELECT student_sees_offering($1::uuid, $2::uuid, '2027-01-11')::text`, s.studentOf(user), g1) == "true"
	}
	if !sees() {
		t.Fatal("an enrolment keeps the offering visible")
	}
	for _, st := range []string{"CANCELLED", "REJECTED"} {
		s.mustExec(`UPDATE enrolments SET status = $2, cancel_reason = CASE WHEN $2 = 'CANCELLED' THEN 'REMOVED' END,
			cancelled_at = CASE WHEN $2 = 'CANCELLED' THEN created_at END, decision_comment = CASE WHEN $2 = 'REJECTED' THEN 'nein' END WHERE offering_id = $1::uuid`, g1, st)
		if sees() {
			t.Errorf("a %s enrolment keeps the offering visible", st)
		}
	}
}
