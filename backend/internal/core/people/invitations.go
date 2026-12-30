package people

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Who has no account yet and the addresses the mail server refused (UJ-17.S14, S15, S16; REQ-CUST-GOV-009, REQ-CUST-COMM-010). When an invitation
// left is the row of its link (invitations): it is replaced when it is sent again and gone once it is accepted.

// Group is a group of people the office invites together.
type Group string

// The groups of the invitations page. A teacher belongs to TEACHERS even when she holds an office role too.
const (
	GroupStudents  Group = "STUDENTS"
	GroupGuardians Group = "GUARDIANS"
	GroupTeachers  Group = "TEACHERS"
	GroupStaff     Group = "STAFF" // the other staff (secretary, kitchen, care, finance, …)
)

// WithoutAccount is a person who will get a login and has not signed in yet.
type WithoutAccount struct {
	ID        string
	Group     Group
	FirstName string
	LastName  string
	Email     string
	// NoOwnAddress: a student whose address another account uses (families share addresses, owner
	// 2026-12-08) or who has none. She gets no invitation (UJ-17.S14).
	NoOwnAddress bool
	// Invited: her invitation is open; InvitedAt is when its link left, nil while it is on its way or after it was refused.
	Invited   bool
	InvitedAt *time.Time
	// Undeliverable: the mail server refused the address.
	Undeliverable bool
}

// withoutAccountSQL is who has no account to sign in with on the day $1 (REQ-CUST-GOV-001), each once: staff and guardians whose account is not
// active, and students from the login grade on ($2); $3 the role of teachers, $4 those of staff. A guardian is there from the day her link to a
// child holds, so the mother of a child who enters next year is not there before the release (REQ-CUST-GOV-062). The list and the number on
// the overview are this one answer.
const withoutAccountSQL = `
		SELECT s.student_id::text AS id, u.user_id AS account, 'STUDENTS' AS grp, s.first_name, s.last_name, coalesce(u.email, s.email, '')::text AS email,
		       u.user_id IS NULL AND (s.email IS NULL OR EXISTS (SELECT 1 FROM users o WHERE o.email = s.email)) AS no_own,
		       coalesce(u.status = 'INVITED', false) AS invited, 0 AS ord
		FROM students s JOIN student_enrollments e ON ` + enrolledToday + ` LEFT JOIN users u ON u.user_id = s.user_id
		WHERE (u.user_id IS NULL OR u.status IN ('NOT_INVITED', 'INVITED')) AND e.grade >= ` + loginGrade + `
		UNION ALL
		SELECT g.guardian_id::text, u.user_id, 'GUARDIANS', u.first_name, u.last_name, u.email::text, false, u.status = 'INVITED', 1
		FROM guardians g JOIN users u USING (user_id)
		WHERE u.status IN ('NOT_INVITED', 'INVITED') AND u.roles & $4 = 0
		  AND EXISTS (SELECT 1 FROM student_guardians sg WHERE sg.guardian_id = g.guardian_id AND sg.valid_period @> $1::date)
		UNION ALL
		SELECT u.user_id::text, u.user_id, CASE WHEN u.roles & $3 <> 0 THEN 'TEACHERS' ELSE 'STAFF' END, u.first_name, u.last_name,
		       u.email::text, false, u.status = 'INVITED', CASE WHEN u.roles & $3 <> 0 THEN 2 ELSE 3 END
		FROM users u
		WHERE u.status IN ('NOT_INVITED', 'INVITED') AND u.roles & $4 <> 0`

// ListWithoutAccount returns who has no account today, by group and name (withoutAccountSQL).
func ListWithoutAccount(ctx context.Context, db Querier, today time.Time) ([]WithoutAccount, error) {
	rows, err := db.Query(ctx, `
		SELECT w.id, w.grp, w.first_name, w.last_name, w.email, w.no_own, w.invited, i.created_at, d.user_id IS NOT NULL
		FROM (`+withoutAccountSQL+`) w LEFT JOIN invitations i ON i.user_id = w.account
		LEFT JOIN email_delivery_status d ON d.user_id = w.account AND d.status = 'REJECTED'
		ORDER BY w.ord, w.last_name COLLATE "und-x-icu", w.first_name COLLATE "und-x-icu", w.id`,
		today.Format(time.DateOnly), LoginGrade, int32(authz.RoleTeacher), int32(staffMask))
	if err != nil {
		return nil, fmt.Errorf("people: listing who has no account: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[WithoutAccount])
	if err != nil {
		return nil, fmt.Errorf("people: listing who has no account: %w", err)
	}
	return out, nil
}

// invitedAt is when the open invitation of an account left; nil without one.
func invitedAt(ctx context.Context, db Querier, userID string) (*time.Time, error) {
	var at *time.Time
	if err := db.QueryRow(ctx, `SELECT (SELECT created_at FROM invitations WHERE user_id = $1::uuid)`, userID).Scan(&at); err != nil {
		return nil, fmt.Errorf("people: reading an invitation: %w", err)
	}
	return at, nil
}

// ErrDeliverable means the address of the person was not refused by the mail server, or her account
// is active or locked: only the refused address of an invitation is corrected here (UJ-17.S16); a
// student's address is corrected with her master data.
var ErrDeliverable = errors.New("people: the address was not refused")

// CorrectEmail corrects the address the mail server refused (UJ-17.S16): the account takes the new
// address, its delivery status goes, and it is NOT_INVITED again, so the next invitation reaches it. One audit row (before, after). ErrEmailTaken when another account has the address.
func CorrectEmail(ctx context.Context, db TxDB, now time.Time, actor Actor, id, email string) (string, error) {
	email, err := auth.NormalizeEmail(email)
	if err != nil {
		return "", invalid("email")
	}
	userID, kind, err := accountOf(ctx, db, id)
	if err != nil {
		return "", err
	}
	if kind == audit.KindStudent {
		// The student's row before her account's (the lock order): her contact address follows below.
		if _, err := db.Exec(ctx, `SELECT 1 FROM students WHERE user_id = $1::uuid FOR NO KEY UPDATE`, userID); err != nil {
			return "", fmt.Errorf("people: locking a student: %w", err)
		}
	}
	var before string
	err = db.QueryRow(ctx, `
		SELECT u.email::text
		FROM users u JOIN email_delivery_status d ON d.user_id = u.user_id AND d.status = 'REJECTED'
		WHERE u.user_id = $1::uuid AND u.status IN ('INVITED', 'NOT_INVITED')
		FOR UPDATE OF u`, userID).Scan(&before)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrDeliverable
	}
	if err != nil {
		return "", fmt.Errorf("people: reading a refused address: %w", err)
	}
	_, err = db.Exec(ctx, `
		UPDATE users SET email = $2, status = CASE WHEN status = 'INVITED' THEN 'NOT_INVITED' ELSE status END, updated_at = $3
		WHERE user_id = $1::uuid`, userID, email, now)
	if isUnique(err) {
		return "", ErrEmailTaken
	}
	if err != nil {
		return "", fmt.Errorf("people: correcting an address: %w", err)
	}
	if kind == audit.KindStudent {
		// A student's sign-in address is her contact address too, as when her account was made.
		if _, err := db.Exec(ctx, `UPDATE students SET email = $2, updated_at = $3 WHERE user_id = $1::uuid`, userID, email, now); err != nil {
			return "", fmt.Errorf("people: correcting an address: %w", err)
		}
	}
	// Without a link and without the refusal: the next invitation reaches the new address.
	if _, err := db.Exec(ctx, `
		WITH refusal AS (DELETE FROM email_delivery_status WHERE user_id = $1::uuid)
		DELETE FROM invitations WHERE user_id = $1::uuid`, userID); err != nil {
		return "", fmt.Errorf("people: correcting an address: %w", err)
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.EmailCorrected,
		SubjectKind: kind, SubjectID: id, Field: "email", Before: before, After: email}); err != nil {
		return "", err
	}
	return userID, accountChanged(ctx, db, now, userID)
}

// SeedInvitations writes the links of open invitations that left at sentAt (internal/seed): one for every invited account whose address was not
// refused. Nobody knows their secrets.
func SeedInvitations(ctx context.Context, db DB, sentAt time.Time, sentBy string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO invitations (user_id, token_hash, invited_by, created_at, expires_at)
		SELECT u.user_id, sha256((gen_random_uuid()::text || gen_random_uuid()::text)::bytea), NULLIF($1, '')::uuid, $2, $3
		FROM users u WHERE u.status = 'INVITED'
		  AND NOT EXISTS (SELECT 1 FROM email_delivery_status d WHERE d.user_id = u.user_id AND d.status = 'REJECTED')
		ON CONFLICT (user_id) DO NOTHING`, sentBy, sentAt, sentAt.Add(auth.InvitationTTL))
	if err != nil {
		return fmt.Errorf("people: seeding the invitations: %w", err)
	}
	return nil
}

// MarkUndeliverable records that the mail server refused the account's address (the seed's hard
// bounces).
func MarkUndeliverable(ctx context.Context, db DB, now time.Time, userID string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO email_delivery_status (user_id, status, updated_at) VALUES ($1::uuid, 'REJECTED', $2)
		ON CONFLICT (user_id) DO UPDATE SET status = 'REJECTED', updated_at = EXCLUDED.updated_at`, userID, now)
	if err != nil {
		return fmt.Errorf("people: marking an address refused: %w", err)
	}
	return nil
}
