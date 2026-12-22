package people_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// UJ-11.S5 (Go): Lukas Meier teaches and has a daughter at the school. As a guardian he sees Mia and none of his coachees,
// among his coachees Mia is not, and the office finds one account with both roles under each of its two pages.
func TestTwoRoles_neitherListHoldsTheOther(t *testing.T) {
	s := newSite(t)
	office := s.as("UP-09")
	made, err := s.svc.CreateStudent(office, &corev1.CreateStudentRequest{IdempotencyKey: key(1), FirstName: "Mia", LastName: "Meier", Locale: "de-CH", Grade: 1,
		ClassId:   s.id(`SELECT class_id::text FROM classes WHERE name = 'Basisstufe'`),
		Guardians: []*corev1.NewGuardian{{FirstName: "Lukas", LastName: "Meier", Email: "lukas.meier@example.ch"}}})
	if err != nil {
		t.Fatal(err)
	}
	lukas := s.user("Lukas", "Meier")
	if n := s.count(`SELECT count(*) FROM users WHERE user_id = $1::uuid AND roles = $2`, lukas, int32(authz.RoleTeacher|authz.RoleGuardian)); n != 1 {
		t.Fatal("not one account with both roles")
	}
	ctx := s.as("UP-04")
	kids, err := s.svc.Family().ListMyChildren(ctx, &corev1.ListMyChildrenRequest{})
	if err != nil || len(kids.GetChildren()) != 1 || kids.GetChildren()[0].GetFirstName() != "Mia" || kids.GetChildren()[0].GetCoachName() != "Miriam Hofer" {
		t.Fatalf("his children: %v, %v", kids, err)
	}
	coaching, err := s.svc.GetCoaching(office, &corev1.GetCoachingRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range coaching.GetCoachees() {
		if c.GetStudentId() == made.GetId() && c.GetCoachUserId() == lukas {
			t.Error("Mia is one of his coachees")
		}
	}
	page, err := s.svc.GetPerson(office, &corev1.GetPersonRequest{Id: lukas})
	if err != nil || page.GetPerson().GetKind() != corev1.PersonKind_PERSON_KIND_STAFF || page.GetPerson().GetCoachees() != 10 {
		t.Fatalf("his staff page: %v, %v", page, err)
	}
	if _, err := s.svc.Family().ListMyChildren(context.Background(), &corev1.ListMyChildrenRequest{}); err == nil {
		t.Error("children without a session")
	}
}
