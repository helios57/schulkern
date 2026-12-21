package plans_test

import (
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-17.S37: a move that fails in the middle (the old place, the new place, the audit row, the notices, the live events)
// answers INTERNAL and leaves the student where she was; once the database works the same move goes through.
func TestMoveEnrolment_writesThatFail(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	admin := plans.NewAdminService(s.svc)
	adminCtx := s.staff(authz.RoleSchoolAdmin)
	user := s.students(1)[0]
	from := s.offer("Geografie: Alpen", 2, 2, 2, 0, true)
	to := s.offer("Geografie: Alpen", 2, 3, 3, 0, true)
	if _, err := s.enrol(s.as(user), from, ""); err != nil {
		t.Fatal(err)
	}
	move := func() error {
		_, err := admin.MoveEnrolment(adminCtx, &epochsv1.MoveEnrolmentRequest{IdempotencyKey: key(), OfferingId: from,
			StudentId: s.studentOf(user), TargetOfferingId: to, Reason: "Gruppe passt besser"})
		return err
	}
	for _, c := range []struct{ table, op string }{
		{"enrolments", "UPDATE"}, {"enrolments", "INSERT"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if err := move(); code(err) != codes.Internal {
			t.Errorf("move with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if st, _ := s.status(user, from); st != "CONFIRMED" {
		t.Fatalf("a failed move left her in state %q", st)
	}
	if err := move(); err != nil {
		t.Fatalf("the move once the database works: %v", err)
	}
	if st, _ := s.status(user, to); st != "CONFIRMED" {
		t.Errorf("after the move: %q", st)
	}
}
