package events_test

import (
	"slices"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The office scope (the people of the school, slice 1A.1) reaches the secretary UP-12 and the school
// admin UP-09 only: never a teacher, a guardian, a student or the DPO. The teachers scope (every plan,
// slice 2D.9) reaches the teacher UP-04 and the school admin UP-09 (who reads every plan, `epochs.plans.read`) and nobody without one of these roles. Everyone has their own, their
// session's and the school's scope.
func TestScopes_officeOnlyForTheOffice(t *testing.T) {
	for _, c := range []struct {
		persona  seed.Person
		office   bool
		teachers bool
	}{
		{seed.Karin, true, true}, {seed.Andrea, true, false},
		{seed.Lukas, false, true}, {seed.Mirjam, false, false}, {seed.Nora, false, false}, {seed.Marc, false, false},
		{seed.Elena, false, false}, {seed.Beat, false, false}, {seed.Claudia, false, false}, {seed.Thomas, false, false},
	} {
		p := session.Principal{UserID: "u-" + c.persona.Persona, SessionID: "s-" + c.persona.Persona, Roles: c.persona.Roles}
		got := events.Scopes(p)
		want := []string{events.UserScope(p.UserID), events.SessionScope(p.SessionID), events.ScopeSchool}
		if c.office {
			want = append(want, events.ScopeOffice)
		}
		if c.teachers {
			want = append(want, events.ScopeTeachers)
		}
		// The kitchen count reaches the kitchen and the school admin, what finance keeps the finance role (slice 3A.1).
		if c.persona.Persona == seed.Elena.Persona || c.persona.Persona == seed.Karin.Persona {
			want = append(want, events.ScopeKitchen)
		}
		// That a list of the children changed reaches the care staff too (slice 9B.7).
		if c.persona.Persona == seed.Claudia.Persona {
			want = append(want, events.ScopeCare)
		}
		if c.persona.Persona == seed.Thomas.Persona {
			want = append(want, events.ScopeFinance)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", c.persona.Persona, got, want)
		}
	}
	// A teacher who is also the secretary is in the office; a guardian who teaches is not.
	if !slices.Contains(events.Scopes(session.Principal{Roles: authz.RoleTeacher | authz.RoleSecretary}), events.ScopeOffice) ||
		slices.Contains(events.Scopes(session.Principal{Roles: authz.RoleTeacher | authz.RoleGuardian}), events.ScopeOffice) {
		t.Error("the office scope does not follow the roles")
	}
	// Kitchen, care, bus and finance staff and the secretary are no teachers.
	for _, r := range []authz.Role{authz.RoleKitchenStaff, authz.RoleCareStaff, authz.RoleBusDriver, authz.RoleFinanceAdmin, authz.RoleSecretary, authz.RoleGuardian, authz.RoleStudentOS} {
		if slices.Contains(events.Scopes(session.Principal{Roles: r}), events.ScopeTeachers) {
			t.Errorf("%s reaches the teachers scope", r)
		}
	}
}
