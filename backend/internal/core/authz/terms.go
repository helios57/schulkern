package authz

import (
	"slices"
	"strings"
	"time"
)

// AdminOnlyRoles are the roles that only a school admin gives, takes or dates (REQ-CUST-GOV-066).
const AdminOnlyRoles = RoleSchoolAdmin | RoleFinanceAdmin | RoleDPOAuditor

// RoleTerm is a role of a person with its days (REQ-CUST-GOV-066): From is the first day of one that begins later, Until the last day of one that
// ends, both UTC midnight; zero for none.
type RoleTerm struct {
	Role        Role
	From, Until time.Time
}

// Held are the roles of a mask without days.
func Held(roles Role) []RoleTerm {
	out := make([]RoleTerm, 0, 4)
	for _, r := range roles.Each() {
		out = append(out, RoleTerm{Role: r})
	}
	return out
}

// TermRoles is the mask of the roles named, whenever they hold.
func TermRoles(terms []RoleTerm) Role {
	var r Role
	for _, t := range terms {
		r |= t.Role
	}
	return r
}

// FormatTerms is the text of roles with their days, in bit order: "TEACHER,CARE_STAFF@2027-02-01/2027-03-31", with nothing for a day that is not
// set. The audit trail, the notices and the state a form was opened with hold it.
func FormatTerms(terms []RoleTerm) string {
	terms = slices.Clone(terms)
	slices.SortFunc(terms, func(a, b RoleTerm) int { return int(a.Role) - int(b.Role) })
	day := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format(time.DateOnly)
	}
	parts := make([]string, len(terms))
	for i, t := range terms {
		if parts[i] = t.Role.String(); !t.From.IsZero() || !t.Until.IsZero() {
			parts[i] += "@" + day(t.From) + "/" + day(t.Until)
		}
	}
	return strings.Join(parts, ",")
}

// SplitTerm is one part of FormatTerms: the name of the role and its days as text, "" for none.
func SplitTerm(part string) (name, from, until string) {
	name, days, _ := strings.Cut(part, "@")
	from, until, _ = strings.Cut(days, "/")
	return name, from, until
}
