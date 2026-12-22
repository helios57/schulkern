package people_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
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
	// His own coachees, as every feature that lists them reads them: ten, and Mia is none of them.
	rel, err := people.Relations(context.Background(), s.pool, time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC), lukas)
	if err != nil {
		t.Fatal(err)
	}
	if !rel.GuardianOf(made.GetId()) || rel.CoachOf(made.GetId()) || len(rel.Coachees) != 10 {
		t.Errorf("he is a guardian of %v and coaches %d, Mia among them: %v", rel.Guardian, len(rel.Coachees), rel.CoachOf(made.GetId()))
	}
	page, err := s.svc.GetPerson(office, &corev1.GetPersonRequest{Id: lukas})
	if err != nil || page.GetPerson().GetKind() != corev1.PersonKind_PERSON_KIND_STAFF || page.GetPerson().GetCoachees() != 10 {
		t.Fatalf("his staff page: %v, %v", page, err)
	}
	if _, err := s.svc.Family().ListMyChildren(context.Background(), &corev1.ListMyChildrenRequest{}); err == nil {
		t.Error("children without a session")
	}
}

// UJ-11.S5 (Go): the view as a guardian ends with the last child of somebody who has another role; an account of a guardian alone keeps
// its role, and a link to another child keeps the view.
func TestUnlinkGuardian_endsTheEmptyView(t *testing.T) {
	s := newSite(t)
	office := s.as("UP-09")
	unlink := func(n int, student, guardian string) {
		t.Helper()
		if _, err := s.svc.UnlinkGuardian(office, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(n), StudentId: student, GuardianId: guardian}); err != nil {
			t.Fatal(err)
		}
	}
	link := func(n int, student string) {
		t.Helper()
		if _, err := s.svc.LinkGuardian(office, &corev1.LinkGuardianRequest{IdempotencyKey: key(n), StudentId: student, FirstName: "Lukas", LastName: "Meier",
			Email: "lukas.meier@example.ch", Flags: &corev1.GuardianFlags{Custody: true}}); err != nil {
			t.Fatal(err)
		}
	}
	lara, elin := s.student("Lara", "Wenger"), s.student("Elin", "Bucher")
	link(1, lara)
	link(2, elin)
	guardian, lukas := s.guardian("lukas.meier@example.ch")
	roles := func(id string) int { return s.count(`SELECT roles FROM users WHERE user_id = $1::uuid`, id) }
	unlink(3, lara, guardian)
	if got := roles(lukas); got != int(authz.RoleTeacher|authz.RoleGuardian) {
		t.Fatalf("with a child left: %d", got)
	}
	unlink(4, elin, guardian)
	if got := roles(lukas); got != int(authz.RoleTeacher) {
		t.Fatalf("without a child: %d", got)
	}
	link(5, elin)
	if got := roles(lukas); got != int(authz.RoleTeacher|authz.RoleGuardian) {
		t.Fatalf("linked again: %d", got)
	}
	guardian, mirjam := s.guardian("mirjam@example.ch")
	for i, name := range []string{"Nora", "Leo"} {
		unlink(6+i, s.id(`SELECT student_id::text FROM students JOIN student_guardians USING (student_id) WHERE guardian_id = $1::uuid AND external_id = $2`, guardian,
			map[string]string{"Nora": "S-1042", "Leo": s.id(`SELECT external_id FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)}[name]), guardian)
	}
	if got := roles(mirjam); got != int(authz.RoleGuardian) {
		t.Fatalf("a guardian alone: %d", got)
	}
}
