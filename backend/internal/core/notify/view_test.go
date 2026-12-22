package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// UJ-11.E50: the view of an entry's link. It counts only for a reader with several roles.
func TestViewOf(t *testing.T) {
	own := &Student{Sight: authz.StudentSight{Guardian: true}}
	other := &Student{}
	both := authz.RoleTeacher | authz.RoleGuardian
	for name, c := range map[string]struct {
		r       Renderer
		student *Student
		roles   authz.Role
		want    authz.Role
	}{
		"her own child":                    {Renderer{AboutStudent: true}, own, both, authz.RoleGuardian},
		"her own child, she is its coach":  {Renderer{AboutStudent: true, View: authz.RoleTeacher}, own, both, authz.RoleTeacher},
		"the office's task, her own child": {Renderer{AboutStudent: true, View: authz.Office}, own, authz.RoleSecretary | authz.RoleGuardian, authz.RoleSecretary},
		"a coachee":                        {Renderer{AboutStudent: true}, other, both, authz.RoleTeacher},
		"a student, read in the office":    {Renderer{AboutStudent: true}, other, authz.RoleSecretary | authz.RoleGuardian, authz.RoleSecretary},
		"a student, two roles as staff":    {Renderer{AboutStudent: true}, other, authz.RoleTeacher | authz.RoleSchoolAdmin, 0},
		"her account":                      {Renderer{}, nil, both, 0},
		"a notice for a role she has not":  {Renderer{View: authz.RoleTeacher}, nil, authz.RoleSecretary | authz.RoleGuardian, 0},
		"a guardian alone":                 {Renderer{AboutStudent: true}, own, authz.RoleGuardian, 0},
		"a teacher alone":                  {Renderer{View: authz.RoleTeacher}, nil, authz.RoleTeacher, 0},
	} {
		if got := viewOf(c.r, View{Student: c.student, Reader: authz.Subject{UserID: "a", Roles: c.roles}}); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
