// Package authz decides who may do what: role bitmask + relationship facts +
// device scope, deny by default (AUTH-AND-SECURITY §3; the contract is
// PROFILES §3). Slice K2 holds the roles and the one decision the login chain
// needs; the rules per RPC and the matrix test arrive with the first RPC (K3).
package authz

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

// staffRoles must use a second factor on personal sessions (AUTH-AND-SECURITY §1).
const staffRoles = RoleTeacher | RoleSecretary | RoleKitchenStaff | RoleCareStaff | RoleBusDriver |
	RoleFinanceAdmin | RoleSchoolAdmin | RoleDPOAuditor

// Valid reports whether r names at least one role and no unknown bit.
func (r Role) Valid() bool { return r > 0 && r&^allRoles == 0 }

// Has reports whether r holds every role of want.
func (r Role) Has(want Role) bool { return want != 0 && r&want == want }

// Staff reports whether r holds a staff role.
func (r Role) Staff() bool { return r&staffRoles != 0 }

// Subject is who asks: a signed-in person. The zero value is nobody.
type Subject struct {
	UserID string
	Roles  Role
}

// Action names what is asked for.
type Action string

// ActionOwnSession is reading and ending one's own session (GET /auth/session, POST /auth/logout).
const ActionOwnSession Action = "auth.session.own"

// Allow decides. Everything that no rule below allows is denied: an unknown
// action, nobody, a subject without a valid role.
func Allow(s Subject, action Action) bool {
	if s.UserID == "" || !s.Roles.Valid() {
		return false
	}
	switch action {
	case ActionOwnSession:
		return true // every signed-in person, whatever the role
	}
	return false
}
