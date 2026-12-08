// Package authz decides who may do what: role bitmask + relationship facts +
// device scope, deny by default (AUTH-AND-SECURITY §3; the contract is
// PROFILES §3). Every RPC has exactly one rule in rpcRules (rpc.go); an RPC
// without one is refused, and the matrix test fails on it (matrix_test.go).
package authz

import (
	"strconv"
	"strings"
)

// Role is one bit of users.roles. A person may hold several. The bit values are
// stored and never change; a new role takes the next free bit.
type Role int32

// The roles of AUTH-AND-SECURITY §3, in its order.
const (
	RoleGuardian Role = 1 << iota
	RoleStudentOS
	RoleTeacher
	RoleSecretary
	RoleKitchenStaff
	RoleCareStaff
	RoleBusDriver
	RoleFinanceAdmin
	RoleSchoolAdmin
	RoleDPOAuditor

	allRoles = RoleDPOAuditor<<1 - 1
)

// roleNames are the names of the roles as AUTH-AND-SECURITY §3 writes them, in bit order. They
// travel in WebSocket tickets and match the Role enum of schulkern.core.v1 (ROLE_<name>).
var roleNames = [...]string{
	"GUARDIAN", "STUDENT_OS", "TEACHER", "SECRETARY", "KITCHEN_STAFF",
	"CARE_STAFF", "BUS_DRIVER", "FINANCE_ADMIN", "SCHOOL_ADMIN", "DPO_AUDITOR",
}

// staffRoles must use a second factor on personal sessions (AUTH-AND-SECURITY §1).
const staffRoles = RoleTeacher | RoleSecretary | RoleKitchenStaff | RoleCareStaff | RoleBusDriver |
	RoleFinanceAdmin | RoleSchoolAdmin | RoleDPOAuditor

// Valid reports whether r names at least one role and no unknown bit.
func (r Role) Valid() bool { return r > 0 && r&^allRoles == 0 }

// Has reports whether r holds every role of want.
func (r Role) Has(want Role) bool { return want != 0 && r&want == want }

// Staff reports whether r holds a staff role.
func (r Role) Staff() bool { return r&staffRoles != 0 }

// Each returns the single roles r holds, in bit order.
func (r Role) Each() []Role {
	var out []Role
	for bit := RoleGuardian; bit <= RoleDPOAuditor; bit <<= 1 {
		if r&bit != 0 {
			out = append(out, bit)
		}
	}
	return out
}

// Names returns the names of the roles r holds, in bit order.
func (r Role) Names() []string {
	var out []string
	for _, single := range r.Each() {
		out = append(out, single.String())
	}
	return out
}

// String is the name of a single role ("TEACHER"); a mask of several is its names joined by "|".
func (r Role) String() string {
	for i := range roleNames {
		if r == 1<<i {
			return roleNames[i]
		}
	}
	if r.Valid() {
		return strings.Join(r.Names(), "|")
	}
	return "Role(" + strconv.Itoa(int(r)) + ")"
}

// ParseRoles is the inverse of Names. An unknown name or no name at all is no valid mask: it returns 0.
func ParseRoles(names []string) Role {
	var r Role
	for _, name := range names {
		found := false
		for i, known := range roleNames {
			if name == known {
				r |= 1 << i
				found = true
				break
			}
		}
		if !found {
			return 0
		}
	}
	return r
}

// Subject is who asks: a signed-in person. The zero value is nobody.
type Subject struct {
	UserID string
	Roles  Role
}

// Action names what is asked for.
type Action string

// ActionOwnSession is reading and ending one's own session (GET /auth/session, POST /auth/logout,
// POST /auth/ws-ticket, SessionService.WhoAmI): the PROFILES §3 row "Own account and notifications".
const ActionOwnSession Action = "auth.session.own"

// ActionOwnFeedback is sending feedback on a test build and reading one's own items
// (FeedbackService): the PROFILES §3 row "Feedback on the test instance", ◐ own for every role.
// Where feedback is off (production) the service is not registered and answers UNIMPLEMENTED.
const ActionOwnFeedback Action = "feedback.own"

// Allow decides. Everything that no rule below allows is denied: an unknown
// action, nobody, a subject without a valid role.
func Allow(s Subject, action Action) bool {
	if s.UserID == "" || !s.Roles.Valid() {
		return false
	}
	switch action {
	case ActionOwnSession, ActionOwnFeedback:
		return true // every signed-in person, whatever the role; the data is the caller's own
	}
	return false
}
