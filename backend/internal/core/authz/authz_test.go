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

// The relationship facts (slice 1A.1): a guardian acts for a child with custody or academic view,
// an info-only guardian only reads; coach and class teacher are facts of their own.
func TestRelations(t *testing.T) {
	r := Relations{
		Guardian: map[string]GuardianRights{
			"leo":  {Custody: true, AcademicView: true},
			"elin": {InfoOnly: true},
			"mia":  {AcademicView: true, InfoOnly: true},
		},
		Coachees:     map[string]bool{"nora": true},
		ClassMembers: map[string]bool{"anna": true},
	}
	for student, want := range map[string][2]bool{"leo": {true, true}, "elin": {true, false}, "mia": {true, false}, "nora": {false, false}} {
		if r.GuardianOf(student) != want[0] || r.ActsFor(student) != want[1] {
			t.Errorf("%s: guardian %t, acts %t, want %v", student, r.GuardianOf(student), r.ActsFor(student), want)
		}
	}
	// The family calendar: a guardian with custody or the academic view, also an info-only one (viewing is not acting), and nobody else.
	r.Guardian["pia"] = GuardianRights{Custody: true, InfoOnly: true}
	r.Guardian["tom"] = GuardianRights{Custody: true}
	r.Guardian["ida"] = GuardianRights{} // for bills or pickups alone
	for student, want := range map[string]bool{"leo": true, "elin": true, "mia": true, "pia": true, "tom": true, "ida": false, "nora": false} {
		if r.SeesCalendarOf(student) != want {
			t.Errorf("%s: sees calendar %t, want %t", student, r.SeesCalendarOf(student), want)
		}
	}
	if !r.CoachOf("nora") || r.CoachOf("anna") || !r.ClassTeacherOf("anna") || r.ClassTeacherOf("nora") {
		t.Fatal("coach and class teacher are separate facts")
	}
	var none Relations
	if none.GuardianOf("leo") || none.ActsFor("leo") || none.CoachOf("leo") || none.ClassTeacherOf("leo") {
		t.Fatal("no facts allow nothing")
	}
}

// The audit trail is read by the school admin and the DPO only (PROFILES §3); the dashboard asks.
func TestAllow_auditRead(t *testing.T) {
	for roles, want := range map[Role]bool{
		RoleSchoolAdmin: true, RoleDPOAuditor: true, RoleSecretary: false, RoleTeacher: false,
		RoleGuardian: false, RoleTeacher | RoleSchoolAdmin: true,
	} {
		if got := Allow(Subject{UserID: "u", Roles: roles}, ActionAuditRead); got != want {
			t.Errorf("%s: %t, want %t", roles, got, want)
		}
	}
}

// A notice about a student is listed only while the reader may still see her (UJ-11.E14).
func TestSeesStudent(t *testing.T) {
	guardian := Subject{UserID: "g", Roles: RoleGuardian}
	teacher := Subject{UserID: "t", Roles: RoleTeacher}
	office := Subject{UserID: "o", Roles: RoleSecretary}
	kitchen := Subject{UserID: "k", Roles: RoleKitchenStaff}
	student := Subject{UserID: "s", Roles: RoleStudentOS}
	for _, c := range []struct {
		name string
		s    Subject
		f    StudentSight
		want bool
	}{
		{"nobody", Subject{}, StudentSight{Own: true, Guardian: true, Enrolled: true}, false},
		{"no valid role", Subject{UserID: "x"}, StudentSight{Guardian: true}, false},
		{"linked guardian", guardian, StudentSight{Guardian: true}, true},
		{"unlinked guardian of an enrolled child", guardian, StudentSight{Enrolled: true}, false},
		{"the student herself", student, StudentSight{Own: true}, true},
		{"another student", student, StudentSight{Enrolled: true}, false},
		{"teacher, enrolled", teacher, StudentSight{Enrolled: true}, true},
		{"teacher, left the school", teacher, StudentSight{}, false},
		{"office, enrolled", office, StudentSight{Enrolled: true}, true},
		{"kitchen", kitchen, StudentSight{Enrolled: true}, false},
	} {
		if got := SeesStudent(c.s, c.f); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// REQ-CUST-ACAD-035, UJ-17.E32: the office marks any student *nicht da*, a teacher only a student she teaches or coaches or one of her own site and level; students,
// guardians and the other roles never. Every teacher and the office read the day sheet; the family and the rest do not.
func TestMarksNotThere(t *testing.T) {
	none, teaches, coaches, place := NotThereFacts{}, NotThereFacts{Teaches: true}, NotThereFacts{Coaches: true}, NotThereFacts{OwnPlace: true}
	for name, tc := range map[string]struct {
		roles Role
		facts NotThereFacts
		want  bool
	}{
		"secretary":                     {RoleSecretary, none, true},
		"school admin":                  {RoleSchoolAdmin, none, true},
		"teacher of the student":        {RoleTeacher, teaches, true},
		"coach of the student":          {RoleTeacher, coaches, true},
		"teacher of her site and level": {RoleTeacher, place, true},
		"student of the site":           {RoleStudentOS, place, false},
		"guardian of the site":          {RoleGuardian, place, false},
		"care staff of the site":        {RoleCareStaff, place, false},
		"another teacher":               {RoleTeacher, none, false},
		"teacher who is also a parent":  {RoleTeacher | RoleGuardian, teaches, true},
		"student":                       {RoleStudentOS, teaches, false},
		"guardian":                      {RoleGuardian, coaches, false},
		"care staff":                    {RoleCareStaff, teaches, false},
		"DPO":                           {RoleDPOAuditor, coaches, false},
	} {
		if got := MarksNotThere(Subject{UserID: "0198", Roles: tc.roles}, tc.facts); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	if MarksNotThere(Subject{Roles: RoleSecretary}, none) {
		t.Error("nobody marks")
	}
	for roles, want := range map[Role]bool{RoleTeacher: true, RoleSecretary: true, RoleSchoolAdmin: true, RoleStudentOS: false, RoleGuardian: false, RoleKitchenStaff: false} {
		if got := Allow(Subject{UserID: "0198", Roles: roles}, ActionDaySheet); got != want {
			t.Errorf("%v reads the day sheet: %v, want %v", roles, got, want)
		}
	}
}

// REQ-CUST-ACAD-049, UJ-16.E35: every teacher and the school admin save a catalog scope; the secretary (no filter), students,
// guardians, the DPO and the rest never.
func TestCatalogScope(t *testing.T) {
	for roles, want := range map[Role]bool{
		RoleTeacher: true, RoleSchoolAdmin: true, RoleTeacher | RoleGuardian: true,
		RoleSecretary: false, RoleStudentOS: false, RoleGuardian: false, RoleDPOAuditor: false, RoleKitchenStaff: false, RoleCareStaff: false,
	} {
		if got := Allow(Subject{UserID: "0198", Roles: roles}, ActionCatalogScope); got != want {
			t.Errorf("%v saves a catalog scope: %v, want %v", roles, got, want)
		}
	}
	if Allow(Subject{Roles: RoleTeacher}, ActionCatalogScope) {
		t.Error("nobody saves a catalog scope")
	}
}
