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
// admin UP-09 only: never a teacher, a guardian, a student or the DPO. Everyone has their own, their
// session's and the school's scope.
func TestScopes_officeOnlyForTheOffice(t *testing.T) {
	for _, c := range []struct {
		persona seed.Person
		office  bool
	}{
		{seed.Karin, true}, {seed.Andrea, true},
		{seed.Lukas, false}, {seed.Mirjam, false}, {seed.Nora, false}, {seed.Marc, false},
		{seed.Elena, false}, {seed.Beat, false}, {seed.Claudia, false}, {seed.Thomas, false},
	} {
		p := session.Principal{UserID: "u-" + c.persona.Persona, SessionID: "s-" + c.persona.Persona, Roles: c.persona.Roles}
		got := events.Scopes(p)
		want := []string{events.UserScope(p.UserID), events.SessionScope(p.SessionID), events.ScopeSchool}
		if c.office {
			want = append(want, events.ScopeOffice)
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
}
