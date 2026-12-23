package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Local corrections of imported fields (REQ-TECH-SYS-011, ADR-23, ADR-24; DATA-MODEL §1.9; UJ-17.S5,
// S6, E1). The source owns an imported record's fields. The office may still correct one, with a
// reason: the record's column then holds the corrected value and a field_overrides row keeps what
// the source says. A write from the source (WriteFromSource, the roster sync of slice 1A.4) changes
// only that row while the correction stands, so the correction survives every sync; removing the
// correction gives the field the source's value again.

// StudentFields are a student's imported fields the office may correct, in the order of the form.
var StudentFields = []string{"first_name", "last_name", "birth_date", "email"}

// studentColumns maps a field to its column's type in students (the column has the field's name).
var studentColumns = map[string]string{"first_name": "text", "last_name": "text", "birth_date": "date", "email": "citext"}

// MaxReason is the longest reason of a correction.
const MaxReason = 500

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

// Correction is a local correction of an imported field.
type Correction struct {
	Field string
	// Value is the field's value here, SourceValue the source's: text, "" for none, a date as
	// YYYY-MM-DD.
	Value       string
	SourceValue string
	Reason      string
	ByName      string
	At          time.Time
}

// StudentChange is a student's master data after the office's change.
type StudentChange struct {
	FirstName string
	LastName  string
	BirthDate *time.Time // nil for none
	Email     string     // "" for none
	Locale    i18n.Locale
	// Reasons holds the reason for each imported field that differs from the source afterwards.
	Reasons map[string]string
}

// UpdateStudent changes a student's master data and audits every field that changed. On an
// imported record a field that then differs from the source is a local correction and needs a
// reason (ErrInvalid "reason:<field>"); a field set back to the source's value loses its
// correction. It reports whether anything changed.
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
	var imported bool
	err = db.QueryRow(ctx, `
		SELECT first_name, last_name, coalesce(birth_date::text, ''), coalesce(email::text, ''), preferred_locale, external_id IS NOT NULL
		FROM students WHERE student_id = $1::uuid FOR NO KEY UPDATE`, id).Scan(&first, &last, &birth, &email, &locale, &imported)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("people: reading a student: %w", err)
	}
	have["first_name"], have["last_name"], have["birth_date"], have["email"] = first, last, birth, email
	sources, err := overrides(ctx, db, audit.KindStudent, id)
	if err != nil {
		return false, err
	}

	changed := false
	for _, f := range StudentFields {
		cur, next := have[f], want[f]
		if next == cur {
			continue
		}
		entry := audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, SubjectKind: audit.KindStudent, SubjectID: id,
			Field: f, Before: cur, After: next}
		if err := correct(ctx, db, now, &entry, imported, sources, cur, next, c.Reasons[f], "reason:"+f); err != nil {
			return false, err
		}
		if err := setStudentField(ctx, db, id, f, next); err != nil {
			return false, err
		}
		if err := audit.Append(ctx, db, now, entry); err != nil {
			return false, err
		}
		changed = true
	}
	if string(c.Locale) != locale {
		if _, err := db.Exec(ctx, `UPDATE students SET preferred_locale = $2 WHERE student_id = $1::uuid`, id, string(c.Locale)); err != nil {
			return false, fmt.Errorf("people: changing a student: %w", err)
		}
		if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.PersonUpdated,
			SubjectKind: audit.KindStudent, SubjectID: id, Field: "locale", Before: locale, After: string(c.Locale)}); err != nil {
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

// correct stores what a change of a field by hand (entry: the student, the field, the actor) means for its correction, and completes the entry: on a record
// of the school's own nothing, back at the source's value the correction goes, else it is stored with its reason (ErrInvalid wrong without one). have and
// next are the values as the source writes them, sources the corrections she has (overrides).
func correct(ctx context.Context, db TxDB, now time.Time, entry *audit.Entry, imported bool, sources map[string]string, have, next, reason, wrong string) error {
	source, corrected := sources[entry.Field]
	switch {
	case !imported:
		entry.Action = audit.PersonUpdated
	case corrected && next == source:
		// Back to the source's value: the correction is no longer needed.
		if _, err := db.Exec(ctx, `DELETE FROM field_overrides WHERE entity = 'STUDENT' AND entity_id = $1::uuid AND field = $2`, entry.SubjectID, entry.Field); err != nil {
			return fmt.Errorf("people: removing a correction: %w", err)
		}
		entry.Action = audit.CorrectionRemoved
	default:
		reason = strings.TrimSpace(reason)
		if reason == "" || len([]rune(reason)) > MaxReason {
			return invalid(wrong)
		}
		if !corrected {
			source = have
		}
		if _, err := db.Exec(ctx, `
			INSERT INTO field_overrides (entity, entity_id, field, source_value, reason, created_by, created_at)
			VALUES ('STUDENT', $1::uuid, $2, NULLIF($3, ''), $4, NULLIF($5, '')::uuid, $6)
			ON CONFLICT (entity, entity_id, field) DO UPDATE
			SET reason = EXCLUDED.reason, created_by = EXCLUDED.created_by, created_at = EXCLUDED.created_at`,
			entry.SubjectID, entry.Field, source, reason, entry.ActorUserID, now); err != nil {
			return fmt.Errorf("people: storing a correction: %w", err)
		}
		entry.Action, entry.Reason, entry.Override = audit.FieldCorrected, reason, true
	}
	return nil
}

// RemoveCorrection removes the local correction of a student's field: the field takes the
// source's value again. ErrNotFound when the field has no correction.
func RemoveCorrection(ctx context.Context, db TxDB, now time.Time, actor Actor, id, field string) error {
	if _, ok := studentColumns[field]; !ok || !isUUID(id) {
		return ErrNotFound
	}
	// The student first, then her corrections: the order of every change here (UpdateStudent,
	// WriteFromSource), so two of them never wait for each other.
	var local string
	err := db.QueryRow(ctx, `SELECT coalesce(`+field+`::text, '') FROM students WHERE student_id = $1::uuid FOR NO KEY UPDATE`, id).Scan(&local)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("people: reading a student: %w", err)
	}
	var source *string
	err = db.QueryRow(ctx, `
		DELETE FROM field_overrides WHERE entity = 'STUDENT' AND entity_id = $1::uuid AND field = $2
		RETURNING source_value`, id, field).Scan(&source)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("people: removing a correction: %w", err)
	}
	value := ""
	if source != nil {
		value = *source
	}
	if err := setStudentField(ctx, db, id, field, value); err != nil {
		return err
	}
	if err := touchStudent(ctx, db, now, id); err != nil {
		return err
	}
	return audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.CorrectionRemoved,
		SubjectKind: audit.KindStudent, SubjectID: id, Field: field, Before: local, After: value})
}

// WriteFromSource writes a value the source (the roster) holds for a student's imported field.
// While the office's correction of the field stands, only the source's value of the correction
// changes and the field keeps the corrected value (kept is true then).
func WriteFromSource(ctx context.Context, db DB, id, field, value string) (kept bool, err error) {
	if _, ok := studentColumns[field]; !ok {
		return false, invalid("field")
	}
	if kept, err = KeepSource(ctx, db, id, field, value); kept || err != nil {
		return kept, err
	}
	return false, setStudentField(ctx, db, id, field, value)
}

// KeepSource notes what the source holds for a field with a correction; kept is false without one.
func KeepSource(ctx context.Context, db DB, id, field, value string) (kept bool, err error) {
	// The student first, then her corrections (the order of UpdateStudent and RemoveCorrection).
	if _, err := db.Exec(ctx, `SELECT 1 FROM students WHERE student_id = $1::uuid FOR NO KEY UPDATE`, id); err != nil {
		return false, fmt.Errorf("people: writing a source value: %w", err)
	}
	tag, err := db.Exec(ctx, `
		UPDATE field_overrides SET source_value = NULLIF($3, '')
		WHERE entity = 'STUDENT' AND entity_id = $1::uuid AND field = $2`, id, field, value)
	if err != nil {
		return false, fmt.Errorf("people: writing a source value: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// setStudentField writes one field ("" is NULL; first and last name are never empty here).
func setStudentField(ctx context.Context, db DB, id, field, value string) error {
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

// overrides returns the source's values of a record's corrected fields, by field.
func overrides(ctx context.Context, db Querier, entity audit.Kind, id string) (map[string]string, error) {
	rows, err := db.Query(ctx, `
		SELECT field, coalesce(source_value, '') FROM field_overrides WHERE entity = $1 AND entity_id = $2::uuid FOR UPDATE`,
		string(entity), id)
	if err != nil {
		return nil, fmt.Errorf("people: reading corrections: %w", err)
	}
	out := map[string]string{}
	var field, source string
	if _, err := pgx.ForEachRow(rows, []any{&field, &source}, func() error {
		out[field] = source
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading corrections: %w", err)
	}
	return out, nil
}

// corrections returns a student's corrections in the order of the form, with the values here.
func corrections(ctx context.Context, db Querier, today time.Time, p Person) ([]Correction, error) {
	rows, err := db.Query(ctx, `
		SELECT o.field, coalesce(o.source_value, ''), o.reason, coalesce(u.first_name || ' ' || u.last_name, ''), o.created_at
		FROM field_overrides o LEFT JOIN users u ON u.user_id = o.created_by
		WHERE o.entity = 'STUDENT' AND o.entity_id = $1::uuid AND `+ClassCorrectionHolds("$2"), p.ID, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading corrections: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Correction, error) {
		var c Correction
		err := row.Scan(&c.Field, &c.SourceValue, &c.Reason, &c.ByName, &c.At)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("people: reading corrections: %w", err)
	}
	birth := ""
	if p.BirthDate != nil {
		birth = p.BirthDate.Format(time.DateOnly)
	}
	values := map[string]string{"first_name": p.FirstName, "last_name": p.LastName, "birth_date": birth, "email": p.Email, FieldGrade: strconv.Itoa(p.Grade), FieldClass: p.ClassName}
	var out []Correction
	for _, f := range append(slices.Clone(StudentFields), FieldGrade, FieldClass) {
		for _, c := range found {
			if c.Field == f {
				c.Value = values[f]
				out = append(out, c)
			}
		}
	}
	return out, nil
}
