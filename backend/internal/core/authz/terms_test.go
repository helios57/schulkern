package authz_test

import (
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

func TestRoleTerms_text(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2027, m, d, 0, 0, 0, 0, time.UTC) }
	terms := []authz.RoleTerm{{Role: authz.RoleCareStaff, From: day(2, 1), Until: day(3, 31)}, {Role: authz.RoleTeacher}, {Role: authz.RoleSecretary, Until: day(5, 1)}}
	if got := authz.FormatTerms(terms); got != "TEACHER,SECRETARY@/2027-05-01,CARE_STAFF@2027-02-01/2027-03-31" {
		t.Fatal(got)
	}
	if terms[0].Role != authz.RoleCareStaff {
		t.Error("the caller's list was sorted")
	}
	if authz.TermRoles(terms) != authz.RoleTeacher|authz.RoleSecretary|authz.RoleCareStaff || authz.FormatTerms(authz.Held(authz.TermRoles(terms))) != "TEACHER,SECRETARY,CARE_STAFF" {
		t.Error("the mask of the terms")
	}
	for part, want := range map[string][3]string{"TEACHER": {"TEACHER"}, "CARE_STAFF@2027-02-01/": {"CARE_STAFF", "2027-02-01"}, "CARE_STAFF@/2027-03-31": {"CARE_STAFF", "", "2027-03-31"}} {
		if n, f, u := authz.SplitTerm(part); [3]string{n, f, u} != want {
			t.Errorf("%s: %q %q %q", part, n, f, u)
		}
	}
}
