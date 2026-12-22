package contacts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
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

// Role is a role of the list; People is how many have it, a guardian and an emergency contact each once per child. A guardian whose link to the
// child has ended does not count.
type Role struct {
	ID, Name string
	People   int
}

// linked is the link of a guardian_roles row (g) that has not ended on the day $1.
const linked = `EXISTS (SELECT 1 FROM student_guardians sg WHERE sg.student_id = g.student_id AND sg.guardian_id = g.guardian_id
	AND coalesce(upper(sg.valid_period) > $1::date, true))`

// Roles returns the list in the school's order, with who has each role on the day.
func Roles(ctx context.Context, db people.Querier, day time.Time) ([]Role, error) {
	rows, err := db.Query(ctx, `
		SELECT r.role_id::text, r.name, ((SELECT count(*) FROM guardian_roles g WHERE g.role_id = r.role_id AND `+linked+`)
		                                 + (SELECT count(*) FROM emergency_contacts c WHERE c.role_id = r.role_id))::int
		FROM contact_roles r ORDER BY r.place`, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("contacts: reading the roles: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Role])
	if err != nil {
		return nil, fmt.Errorf("contacts: reading the roles: %w", err)
	}
	return out, nil
}

// Holder is somebody who has a role: a guardian or an emergency contact (ContactID) of a child.
type Holder struct {
	StudentID, Student, ContactID, Name string
	Guardian                            bool
}

// MaxHolders is how many are named; the number of the role says how many there are.
const MaxHolders = 50

// Holders returns who has the role on the day, by the name of the child, without the children in except.
func Holders(ctx context.Context, db people.Querier, day time.Time, roleID string, except []string) ([]Holder, error) {
	rows, err := db.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, h.contact_id, h.name, h.guardian
		FROM (SELECT g.student_id, g.guardian_id::text AS contact_id, u.first_name || ' ' || u.last_name AS name, true AS guardian
		      FROM guardian_roles g JOIN guardians x USING (guardian_id) JOIN users u ON u.user_id = x.user_id WHERE g.role_id = $2::uuid AND `+linked+`
		      UNION ALL SELECT c.student_id, c.contact_id::text, c.name, false FROM emergency_contacts c WHERE c.role_id = $2::uuid) h
		JOIN students s USING (student_id) WHERE s.student_id <> ALL ($4::uuid[])
		ORDER BY s.last_name, s.first_name, s.student_id, h.name LIMIT $3`, day.Format(time.DateOnly), roleID, MaxHolders, append([]string{}, except...))
	if err != nil {
		return nil, fmt.Errorf("contacts: reading who has a role: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Holder])
	if err != nil {
		return nil, fmt.Errorf("contacts: reading who has a role: %w", err)
	}
	return out, nil
}

// RoleInUseError: people have a role that the saved list lacks.
type RoleInUseError struct{ Role }

func (e *RoleInUseError) Error() string { return "contacts: people have the role" }

// SaveRoles replaces the list and returns its changes, one per role, and whether anything changed. The caller holds the row of
// contact_list_settings, so two saves never meet; a role somebody chooses at the same moment is held by a lock (Save, SetGuardianRole).
func SaveRoles(ctx context.Context, tx TxDB, day time.Time, next []Role) ([]settings.Change, error) {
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
	have, err := Roles(ctx, tx, day)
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
		// Only guardians whose link has ended can still have it; they do not keep it.
		if _, err := tx.Exec(ctx, `DELETE FROM guardian_roles WHERE role_id = $1::uuid`, h.ID); err != nil {
			return nil, fmt.Errorf("contacts: removing a role: %w", err)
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

// ClearRole takes the role away from an emergency contact and returns its name and the new version of the list, "" when the contact has none;
// ErrUnknown for a contact the child does not have. The words of the family stay.
func ClearRole(ctx context.Context, tx TxDB, studentID, contactID string) (role string, version int64, err error) {
	if err := people.LockStudents(ctx, tx, []string{studentID}); err != nil {
		return "", 0, err
	}
	err = tx.QueryRow(ctx, `
		SELECT coalesce(r.name, '') FROM emergency_contacts c LEFT JOIN contact_roles r USING (role_id)
		WHERE c.student_id = $1::uuid AND c.contact_id = $2::uuid AND c.guardian_id IS NULL`, studentID, contactID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, ErrUnknown
	}
	if err != nil {
		return "", 0, fmt.Errorf("contacts: reading a contact: %w", err)
	}
	if role == "" {
		return "", 0, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE emergency_contacts SET role_id = NULL WHERE student_id = $1::uuid AND contact_id = $2::uuid`, studentID, contactID); err != nil {
		return "", 0, fmt.Errorf("contacts: taking a role away: %w", err)
	}
	// A parent who has the list open saves on the old state no more.
	if err := tx.QueryRow(ctx, newVersion, studentID).Scan(&version); err != nil {
		return "", 0, fmt.Errorf("contacts: taking a role away: %w", err)
	}
	return role, version, nil
}
