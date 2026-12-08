// Package audit is the administrative audit trail (REQ-CUST-GOV-015, REQ-TECH-DB-010): every change
// the office makes to people, rights, settings and the year appends one row to admin_audit_log in
// the change's own transaction (who in which role, when, what, before and after, the reason). Rows
// are only ever inserted; a trigger refuses every change but the retention purge of the values. The trail stores IDs, field names and values; the names it shows are read when it is
// listed. The dashboard lists the newest rows (UJ-17.S1); the full trail with filters and the CSV
// export is slice 1B.3.
package audit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Kind is what kind of record an entry is about.
type Kind string

// The kinds of subjects.
const (
	KindStudent  Kind = "STUDENT"
	KindGuardian Kind = "GUARDIAN"
	KindStaff    Kind = "STAFF"
	// KindSchool is the school's settings (slice 1B.1); its subject is SchoolID.
	KindSchool Kind = "SCHOOL"
)

// SchoolID is the subject of an entry about the school's settings: there is one school.
const SchoolID = "00000000-0000-0000-0000-000000000000"

// Action names what was done. The UI renders it in the reader's language.
type Action string

// The actions of slice 1A.1.
const (
	// PersonCreated: a person added by hand (after_value: the staff roles, for staff).
	PersonCreated Action = "PERSON_CREATED"
	// GuardianLinked: a guardian linked to a student (related_id), with the granted flags as after_value.
	GuardianLinked Action = "GUARDIAN_LINKED"

	// The actions of slice 1A.2.

	// PersonUpdated: a field of a record without a source changed (field, before, after).
	PersonUpdated Action = "PERSON_UPDATED"
	// FieldCorrected: an imported field corrected locally (field, before, after, reason; override).
	FieldCorrected Action = "FIELD_CORRECTED"
	// CorrectionRemoved: a local correction removed, the field has the source value again (before:
	// the local value, after: the source value).
	CorrectionRemoved Action = "CORRECTION_REMOVED"
	// GuardianFlagsChanged: a guardian's rights for a student (related_id), before and after as the
	// names of the granted flags.
	GuardianFlagsChanged Action = "GUARDIAN_FLAGS_CHANGED"
	// GuardianUnlinked: a guardian's link to a student (related_id) ended (before: the flags).
	GuardianUnlinked Action = "GUARDIAN_UNLINKED"
	// AccountLocked and AccountUnlocked: a person's account (before and after: the status).
	AccountLocked   Action = "ACCOUNT_LOCKED"
	AccountUnlocked Action = "ACCOUNT_UNLOCKED"

	// SettingsChanged: a section of the school settings saved (slice 1B.1); field is the section
	// (school, calendar, sign_in), before and after its values as JSON.
	SettingsChanged Action = "SETTINGS_CHANGED"

	// The actions of slice 1A.3.

	// RolesChanged: a staff member's roles (field "roles", before and after as the role names joined
	// by ",").
	RolesChanged Action = "ROLES_CHANGED"

	// The actions of slice 1A.6.

	// InvitationSent: a person's invitation sent (field "status", before NOT_INVITED or INVITED, after
	// INVITED; before is empty for a student whose account the invitation created).
	InvitationSent Action = "INVITATION_SENT"
)

// Entry is one row to append.
type Entry struct {
	ActorUserID string
	// ActorRoles are the roles of the actor's session (0 for the operator's CLI and an import).
	ActorRoles  authz.Role
	Action      Action
	SubjectKind Kind
	SubjectID   string
	RelatedID   string // "" without one
	Field       string
	Before      string
	After       string
	Reason      string
	Override    bool
}

// DB is what Append needs: the transaction of the change.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Append writes an entry in the caller's transaction. now is the instant of the injected clock.
func Append(ctx context.Context, db DB, now time.Time, e Entry) error {
	if e.Action == "" || e.SubjectKind == "" || e.SubjectID == "" {
		return errors.New("audit: an entry needs an action and a subject")
	}
	_, err := db.Exec(ctx, `
		INSERT INTO admin_audit_log (at, actor_user_id, actor_roles, action, subject_kind, subject_id, related_id, field,
		                             before_value, after_value, reason, override)
		VALUES ($1, NULLIF($2, '')::uuid, $12, $3, $4, $5::uuid, NULLIF($6, '')::uuid, NULLIF($7, ''),
		        NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''), $11)`,
		now, e.ActorUserID, string(e.Action), string(e.SubjectKind), e.SubjectID, e.RelatedID, e.Field,
		e.Before, e.After, e.Reason, e.Override, int32(e.ActorRoles))
	if err != nil {
		return fmt.Errorf("audit: appending %s: %w", e.Action, err)
	}
	return nil
}

// Row is an entry as the dashboard shows it, with the names read now. A name is "" when its record
// no longer exists.
type Row struct {
	ID          string
	At          time.Time
	ActorName   string
	ActorRoles  authz.Role
	Action      Action
	SubjectKind Kind
	SubjectName string
	RelatedName string
	Field       string
	Before      string
	After       string
	Reason      string
	Override    bool
}

// Querier is what Recent needs: a pool or a transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Recent returns the newest limit entries, newest first.
func Recent(ctx context.Context, db Querier, limit int) ([]Row, error) {
	rows, err := db.Query(ctx, `
		SELECT a.entry_id::text, a.at, coalesce(actor.first_name || ' ' || actor.last_name, ''), a.actor_roles, a.action, a.subject_kind,
		       coalesce(CASE a.subject_kind
		           WHEN 'STUDENT' THEN st.first_name || ' ' || st.last_name
		           WHEN 'GUARDIAN' THEN gu.first_name || ' ' || gu.last_name
		           ELSE su.first_name || ' ' || su.last_name END, ''),
		       coalesce(rel.first_name || ' ' || rel.last_name, ''),
		       coalesce(a.field, ''), coalesce(a.before_value, ''), coalesce(a.after_value, ''), coalesce(a.reason, ''), a.override
		FROM admin_audit_log a
		LEFT JOIN users actor ON actor.user_id = a.actor_user_id
		LEFT JOIN students st ON a.subject_kind = 'STUDENT' AND st.student_id = a.subject_id
		LEFT JOIN guardians g ON a.subject_kind = 'GUARDIAN' AND g.guardian_id = a.subject_id
		LEFT JOIN users gu ON gu.user_id = g.user_id
		LEFT JOIN users su ON a.subject_kind = 'STAFF' AND su.user_id = a.subject_id
		LEFT JOIN students rel ON rel.student_id = a.related_id
		ORDER BY a.at DESC, a.entry_id DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("audit: listing: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Row, error) {
		var r Row
		var action, kind string
		var roles int32
		err := row.Scan(&r.ID, &r.At, &r.ActorName, &roles, &action, &kind, &r.SubjectName, &r.RelatedName,
			&r.Field, &r.Before, &r.After, &r.Reason, &r.Override)
		r.Action, r.SubjectKind, r.ActorRoles = Action(action), Kind(kind), authz.Role(roles)
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("audit: listing: %w", err)
	}
	return out, nil
}
