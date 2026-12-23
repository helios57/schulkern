package settings

// The school's own names of the roles of the staff (slice 9B.9; REQ-CUST-GOV-066; UJ-11.S60): plain text, the same in every language. A name changes
// no right.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

const maxRoleName = 40

// RoleName is the school's own name of a role ("CARE_STAFF").
type RoleName struct{ Role, Name string }

// CleanRoleNames checks the whole list; an empty name is the built-in one. INVALID_ARGUMENT role_name:<ROLE> for a role that is not of the staff, named
// twice or with a control character, role_name_long:<ROLE> over 40 characters, role_name_taken:<ROLE>:<OTHER> for the name of another role, its own or a
// built-in one in any language.
func CleanRoleNames(names []RoleName) ([]RoleName, error) {
	own := map[string]string{}
	for _, n := range names {
		if r := authz.ParseRoles([]string{n.Role}); r == 0 || !r.Staff() || hasControl(n.Name) {
			return nil, invalid("role_name:" + n.Role)
		}
		if _, twice := own[n.Role]; twice {
			return nil, invalid("role_name:" + n.Role)
		}
		name := strings.Join(strings.Fields(n.Name), " ")
		if utf8.RuneCountInString(name) > maxRoleName {
			return nil, invalid("role_name_long:" + n.Role)
		}
		own[n.Role] = name
	}
	out := []RoleName{}
	every := (authz.StaffRoles | authz.RoleGuardian | authz.RoleStudentOS).Names()
	for _, role := range every {
		name := own[role]
		if name == "" {
			continue
		}
		for _, other := range every {
			if other != role && (fold(own[other]) == fold(name) || builtin(other, name)) {
				return nil, invalid(fmt.Sprintf("role_name_taken:%s:%s", role, other))
			}
		}
		out = append(out, RoleName{role, name})
	}
	return out, nil
}

// builtin reports whether name is a built-in name of the role in one of the languages.
func builtin(role, name string) bool {
	for _, l := range i18n.Locales {
		if fold(i18n.T(l, i18n.RoleKey(role), nil)) == fold(name) {
			return true
		}
	}
	return false
}

// ReadRoleNames returns the own names.
func ReadRoleNames(ctx context.Context, db Reader) (i18n.RoleNames, error) {
	rows, err := collect[RoleName](ctx, db, "role names", `SELECT role, name FROM role_names`)
	if err != nil {
		return nil, err
	}
	out := i18n.RoleNames{}
	for _, r := range rows {
		out[r.Role] = r.Name
	}
	return out, nil
}

// SaveRoleNames replaces all own names with the cleaned list and returns the audit change.
func SaveRoleNames(ctx context.Context, tx pgx.Tx, names []RoleName) ([]Change, error) {
	before, err := ReadRoleNames(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM role_names`); err != nil {
		return nil, fmt.Errorf("settings: removing role names: %w", err)
	}
	after := i18n.RoleNames{}
	for _, n := range names {
		if _, err := tx.Exec(ctx, `INSERT INTO role_names (role, name) VALUES ($1, $2)`, n.Role, n.Name); err != nil {
			return nil, fmt.Errorf("settings: writing a role name: %w", err)
		}
		after[n.Role] = n.Name
	}
	was, _ := json.Marshal(before) // maps of text always marshal, their keys in order
	is, _ := json.Marshal(after)
	if string(was) == string(is) {
		return nil, nil
	}
	return []Change{{Field: "role_names", Before: string(was), After: string(is)}}, nil
}
