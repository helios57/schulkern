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
