package contacts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// The roles of the contact persons (REQ-CUST-GOV-051; UJ-17.S124, E124): the school's own list, which the office keeps. A guardian has at most
// one per child (guardian_roles), an emergency contact one of the list or what the family wrote. A role that people have stays.

// The limits of the list.
const (
	MaxRoles    = 30
	MaxRoleName = 40
)

// Role is a role of the list; People is how many have it, a guardian and an emergency contact each once per child.
type Role struct {
	ID, Name string
	People   int
}

// Roles returns the list in the school's order.
func Roles(ctx context.Context, db people.Querier) ([]Role, error) {
	rows, err := db.Query(ctx, `
		SELECT r.role_id::text, r.name, ((SELECT count(*) FROM guardian_roles g WHERE g.role_id = r.role_id)
		                                 + (SELECT count(*) FROM emergency_contacts c WHERE c.role_id = r.role_id))::int
		FROM contact_roles r ORDER BY r.place`)
	if err != nil {
		return nil, fmt.Errorf("contacts: reading the roles: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Role])
	if err != nil {
		return nil, fmt.Errorf("contacts: reading the roles: %w", err)
	}
	return out, nil
}

// RoleInUseError: people have a role that the saved list lacks.
type RoleInUseError struct{ Role }

func (e *RoleInUseError) Error() string { return "contacts: people have the role" }

// SaveRoles replaces the list and returns its changes, one per role, and whether anything changed. The caller holds the row of
// contact_list_settings, so two saves never meet; a role somebody chooses at the same moment is held by a lock (Save, SetGuardianRole).
func SaveRoles(ctx context.Context, tx TxDB, next []Role) ([]settings.Change, error) {
	if len(next) > MaxRoles {
		return nil, InvalidError{"roles"}
	}
	seen := map[string]bool{}
	for i := range next {
		name := strings.Join(strings.Fields(next[i].Name), " ")
		if name == "" || utf8.RuneCountInString(name) > MaxRoleName || strings.ContainsFunc(name, unicode.IsControl) {
			return nil, InvalidError{fmt.Sprintf("name:%d", i+1)}
		}
		if folded := strings.ToLower(name); seen[folded] {
			return nil, InvalidError{fmt.Sprintf("duplicate:%d", i+1)}
		} else {
			seen[folded] = true
		}
		next[i].Name = name
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM contact_roles ORDER BY role_id FOR UPDATE`); err != nil {
		return nil, fmt.Errorf("contacts: locking the roles: %w", err)
	}
	have, err := Roles(ctx, tx)
	if err != nil {
		return nil, err
	}
	var changes []settings.Change
	kept := map[string]bool{}
	for _, r := range next {
		if r.ID == "" {
			continue
		}
		if kept[r.ID] || !slices.ContainsFunc(have, func(h Role) bool { return h.ID == r.ID }) {
			return nil, InvalidError{"roles"}
		}
		kept[r.ID] = true
	}
	for _, h := range have {
		if kept[h.ID] {
			continue
		}
		if h.People > 0 {
			return nil, &RoleInUseError{h}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM contact_roles WHERE role_id = $1::uuid`, h.ID); err != nil {
			return nil, fmt.Errorf("contacts: removing a role: %w", err)
		}
		changes = append(changes, settings.Change{Field: "contact_role", Before: h.Name})
	}
	moved := false
	for i, r := range next {
		if r.ID == "" {
			if _, err := tx.Exec(ctx, `INSERT INTO contact_roles (role_id, name, place) VALUES ($1::uuid, $2, $3)`, uuid.NewV7().String(), r.Name, i+1); err != nil {
				return nil, fmt.Errorf("contacts: adding a role: %w", err)
			}
			changes = append(changes, settings.Change{Field: "contact_role", After: r.Name})
			continue
		}
		at := slices.IndexFunc(have, func(h Role) bool { return h.ID == r.ID })
		if _, err := tx.Exec(ctx, `UPDATE contact_roles SET name = $2, place = $3 WHERE role_id = $1::uuid`, r.ID, r.Name, i+1); err != nil {
			return nil, fmt.Errorf("contacts: changing a role: %w", err)
		}
		if before := have[at].Name; before != r.Name {
			changes = append(changes, settings.Change{Field: "contact_role", Before: before, After: r.Name})
		}
		moved = moved || at != i
	}
	if len(changes) == 0 && moved {
		names := func(list []Role) string {
			var out []string
			for _, r := range list {
				out = append(out, r.Name)
			}
			return strings.Join(out, ", ")
		}
		changes = append(changes, settings.Change{Field: "contact_role_order", Before: names(have), After: names(next)})
	}
	return changes, nil
}

// FindRole returns the ID of the role a source names: by the code of the roster (mother, father, partner), whatever the school calls it, or by
// its name; "" when the list has none.
func FindRole(ctx context.Context, db people.Querier, text string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		SELECT role_id::text FROM contact_roles WHERE import_code = upper(btrim($1)) OR lower(name) = lower(btrim($1))
		ORDER BY import_code = upper(btrim($1)) DESC NULLS LAST LIMIT 1`, text).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("contacts: finding a role: %w", err)
	}
	return id, nil
}

// FillGuardianRole gives the guardian with the address the role a source names when she has none for the child, and reports whether it does; with
// write false it only says so. A guardian the school does not know yet has none.
func FillGuardianRole(ctx context.Context, tx TxDB, studentID, email, roleID string, write bool) (bool, error) {
	if roleID == "" {
		return false, nil
	}
	var guardianID string
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT g.guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2::citext), '')
		WHERE NOT EXISTS (SELECT 1 FROM guardian_roles gr JOIN guardians g USING (guardian_id) JOIN users u USING (user_id) WHERE gr.student_id = $1::uuid AND u.email = $2::citext)`,
		studentID, email).Scan(&guardianID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("contacts: reading a guardian's role: %w", err)
	}
	if !write {
		return true, nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO guardian_roles (student_id, guardian_id, role_id) VALUES ($1::uuid, $2::uuid, $3::uuid)`, studentID, guardianID, roleID); err != nil {
		return false, fmt.Errorf("contacts: writing a guardian's role: %w", err)
	}
	return true, nil
}

// SetGuardianRole says what a guardian is to a child ("" takes it away) and returns the names of the roles before and after; ErrUnknown for a
// guardian who is not linked to the child on the day, InvalidError "role" for a role the list lacks.
func SetGuardianRole(ctx context.Context, tx TxDB, today string, studentID, guardianID, roleID string) (before, after string, err error) {
	var linked bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND valid_period @> $3::date)`,
		studentID, guardianID, today).Scan(&linked); err != nil {
		return "", "", fmt.Errorf("contacts: reading a guardian: %w", err)
	}
	if !linked {
		return "", "", ErrUnknown
	}
	if roleID != "" {
		if err := tx.QueryRow(ctx, `SELECT name FROM contact_roles WHERE role_id = $1::uuid FOR SHARE`, roleID).Scan(&after); errors.Is(err, pgx.ErrNoRows) {
			return "", "", InvalidError{"role"}
		} else if err != nil {
			return "", "", fmt.Errorf("contacts: reading a role: %w", err)
		}
	}
	err = tx.QueryRow(ctx, `
		SELECT r.name FROM guardian_roles g JOIN contact_roles r USING (role_id) WHERE g.student_id = $1::uuid AND g.guardian_id = $2::uuid FOR UPDATE OF g`,
		studentID, guardianID).Scan(&before)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", "", fmt.Errorf("contacts: reading a guardian's role: %w", err)
	}
	if roleID == "" {
		_, err = tx.Exec(ctx, `DELETE FROM guardian_roles WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, studentID, guardianID)
	} else {
		_, err = tx.Exec(ctx, `
			INSERT INTO guardian_roles (student_id, guardian_id, role_id) VALUES ($1::uuid, $2::uuid, $3::uuid)
			ON CONFLICT (student_id, guardian_id) DO UPDATE SET role_id = EXCLUDED.role_id`, studentID, guardianID, roleID)
	}
	if err != nil {
		return "", "", fmt.Errorf("contacts: writing a guardian's role: %w", err)
	}
	return before, after, nil
}
