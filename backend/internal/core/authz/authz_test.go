package authz

import "testing"

func TestRoles_bitsAreStable(t *testing.T) {
	// users.roles stores these numbers.
	want := map[Role]int32{
		RoleGuardian: 1, RoleStudentOS: 2, RoleTeacher: 4, RoleSecretary: 8, RoleKitchenStaff: 16,
		RoleCareStaff: 32, RoleBusDriver: 64, RoleFinanceAdmin: 128, RoleSchoolAdmin: 256, RoleDPOAuditor: 512,
	}
	for role, bit := range want {
		if int32(role) != bit {
			t.Errorf("role bit %d is now %d", bit, role)
		}
	}
}

func TestRole(t *testing.T) {
	both := RoleTeacher | RoleGuardian
	if !both.Valid() || !both.Has(RoleTeacher) || !both.Has(both) || both.Has(RoleSchoolAdmin) || both.Has(0) {
		t.Fatal("Has or Valid is wrong for TEACHER | GUARDIAN")
	}
	if Role(0).Valid() || Role(1024).Valid() || Role(-1).Valid() {
		t.Fatal("no role, an unknown bit and a negative mask must be invalid")
	}
	if RoleGuardian.Staff() || RoleStudentOS.Staff() || !both.Staff() || !RoleSchoolAdmin.Staff() {
		t.Fatal("Staff is wrong")
	}
}

func TestAllow_deniesByDefault(t *testing.T) {
	nora := Subject{UserID: "0198", Roles: RoleStudentOS}
	if !Allow(nora, ActionOwnSession) {
		t.Fatal("a signed-in person may read the own session")
	}
	for name, tc := range map[string]struct {
		subject Subject
		action  Action
	}{
		"nobody":            {Subject{}, ActionOwnSession},
		"no role":           {Subject{UserID: "0198"}, ActionOwnSession},
		"an unknown role":   {Subject{UserID: "0198", Roles: 4096}, ActionOwnSession},
		"an unknown action": {nora, "people.list"},
		"no action":         {Subject{UserID: "0198", Roles: RoleSchoolAdmin}, ""},
	} {
		if Allow(tc.subject, tc.action) {
			t.Errorf("%s must be denied", name)
		}
	}
}

func TestRole_namesRoundTrip(t *testing.T) {
	both := RoleTeacher | RoleGuardian
	if got := both.Names(); len(got) != 2 || got[0] != "GUARDIAN" || got[1] != "TEACHER" {
		t.Fatalf("Names = %v", got)
	}
	if ParseRoles(both.Names()) != both || ParseRoles(Role(allRoles).Names()) != allRoles {
		t.Fatal("ParseRoles does not invert Names")
	}
	for _, bad := range [][]string{nil, {}, {"KING"}, {"GUARDIAN", "guardian"}} {
		if ParseRoles(bad) != 0 {
			t.Errorf("ParseRoles(%v) must be 0", bad)
		}
	}
	if RoleSchoolAdmin.String() != "SCHOOL_ADMIN" || both.String() != "GUARDIAN|TEACHER" || Role(0).String() != "Role(0)" {
		t.Fatalf("String: %s, %s, %s", RoleSchoolAdmin, both, Role(0))
	}
	if Role(0).Each() != nil || len(Role(allRoles).Each()) != len(roleNames) {
		t.Fatal("Each")
	}
}

func TestAllowRPC_deniesAnRPCWithoutARule(t *testing.T) {
	karin := Subject{UserID: "0199", Roles: RoleSchoolAdmin}
	if !AllowRPC(karin, "/schulkern.core.v1.SessionService/WhoAmI") {
		t.Fatal("WhoAmI is for every signed-in person")
	}
	for _, method := range []string{"", "/schulkern.core.v1.SessionService/Unknown", "/schulkern.core.v1.PeopleService/List"} {
		if AllowRPC(karin, method) {
			t.Errorf("%q has no rule and must be denied, also to the school admin", method)
		}
		if _, ok := RPCAction(method); ok {
			t.Errorf("RPCAction(%q) found a rule", method)
		}
	}
	if AllowRPC(Subject{}, "/schulkern.core.v1.SessionService/WhoAmI") {
		t.Fatal("nobody gets WhoAmI")
	}
}
