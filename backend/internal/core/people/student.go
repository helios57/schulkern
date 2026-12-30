package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// studentFields are the fields of a student the office and the import change, in the order of the form.
var studentFields = []string{"first_name", "last_name", "birth_date", "email"}

// studentColumns maps a field to its column's type in students (the column has the field's name).
var studentColumns = map[string]string{"first_name": "text", "last_name": "text", "birth_date": "date", "email": "citext"}

// Actor is who makes a change: the account and the roles of the session.
type Actor struct {
	UserID string
	Roles  authz.Role
}

// TxDB is what the changes need: the transaction of the change, with reads.
type TxDB interface {
	DB
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// StudentChange is a student's master data after the office's change.
type StudentChange struct {
	FirstName string
	LastName  string
	BirthDate *time.Time // nil for none
	Email     string     // "" for none
	Locale    i18n.Locale
}

// UpdateStudent changes a student's master data and audits every field that changed. It reports
// whether anything changed.
func UpdateStudent(ctx context.Context, db TxDB, now time.Time, actor Actor, id string, c StudentChange) (bool, error) {
	if !isUUID(id) {
		return false, ErrNotFound
	}
	want := map[string]string{"first_name": strings.TrimSpace(c.FirstName), "last_name": strings.TrimSpace(c.LastName)}
	switch {
	case want["first_name"] == "":
		return false, invalid("first_name")
	case want["last_name"] == "":
		return false, invalid("last_name")
	case i18n.Parse(string(c.Locale)) != c.Locale:
		return false, invalid("locale")
	}
	if c.BirthDate != nil {
		want["birth_date"] = c.BirthDate.Format(time.DateOnly)
	}
	if strings.TrimSpace(c.Email) != "" {
		email, err := auth.NormalizeEmail(c.Email)
		if err != nil {
			return false, invalid("email")
		}
		want["email"] = email
	}

	languages, err := settings.ReadLanguages(ctx, db)
	if err != nil {
		return false, err
	}
	if !languages.Offers(c.Locale) {
		return false, invalid("locale")
	}

	have := map[string]string{}
	var first, last, birth, email, locale string
	err = db.QueryRow(ctx, `
		SELECT first_name, last_name, coalesce(birth_date::text, ''), coalesce(email::text, ''), preferred_locale
		FROM students WHERE student_id = $1::uuid FOR NO KEY UPDATE`, id).Scan(&first, &last, &birth, &email, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("people: reading a student: %w", err)
	}
	have["first_name"], have["last_name"], have["birth_date"], have["email"] = first, last, birth, email

	changed := false
	for _, f := range studentFields {
		cur, next := have[f], want[f]
		if next == cur {
			continue
		}
		if err := SetStudentField(ctx, db, id, f, next); err != nil {
			return false, err
		}
		if err := auditStudent(ctx, db, now, actor, id, f, cur, next); err != nil {
			return false, err
		}
		changed = true
	}
	if string(c.Locale) != locale {
		if _, err := db.Exec(ctx, `UPDATE students SET preferred_locale = $2 WHERE student_id = $1::uuid`, id, string(c.Locale)); err != nil {
			return false, fmt.Errorf("people: changing a student: %w", err)
		}
		if err := auditStudent(ctx, db, now, actor, id, "locale", locale, string(c.Locale)); err != nil {
			return false, err
		}
		changed = true
	}
	if changed {
		if err := touchStudent(ctx, db, now, id); err != nil {
			return false, err
		}
	}
	return changed, nil
}

// auditStudent writes the change of one field of a student into the trail.
func auditStudent(ctx context.Context, db DB, now time.Time, actor Actor, id, field, before, after string) error {
	return audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.PersonUpdated,
		SubjectKind: audit.KindStudent, SubjectID: id, Field: field, Before: before, After: after})
}

// SetStudentField writes one field ("" is NULL; first and last name are never empty here).
func SetStudentField(ctx context.Context, db DB, id, field, value string) error {
	cast, ok := studentColumns[field]
	if !ok {
		return invalid("field")
	}
	if _, err := db.Exec(ctx, `UPDATE students SET `+field+` = NULLIF($2, '')::`+cast+` WHERE student_id = $1::uuid`, id, value); err != nil {
		return fmt.Errorf("people: changing a student: %w", err)
	}
	return nil
}

func touchStudent(ctx context.Context, db DB, now time.Time, id string) error {
	if _, err := db.Exec(ctx, `UPDATE students SET updated_at = $2, row_version = row_version + 1 WHERE student_id = $1::uuid`, id, now); err != nil {
		return fmt.Errorf("people: changing a student: %w", err)
	}
	return nil
}
