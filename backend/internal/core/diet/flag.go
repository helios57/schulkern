package diet

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// The safety flag (REQ-CUST-GOV-004, slice 6A.1): when the parents revoke the health consent of a child with a life-threatening allergy, the
// tags are deleted, and only that there is such an allergy stays for the staff who supervise her (kitchen, teachers, care), until a school
// admin has talked to the parents or they consent anew. It never says which allergy.

// TxDB is the transaction of a change.
type TxDB interface {
	DB
	Reader
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Replace writes the tags of a student with the consent of her family: those before are gone.
func Replace(ctx context.Context, tx TxDB, now time.Time, studentID string, tags []Tag) error {
	if err := Clear(ctx, tx, studentID); err != nil {
		return err
	}
	for _, t := range tags {
		if err := Set(ctx, tx, now, studentID, t); err != nil {
			return err
		}
	}
	return nil
}

// Clear deletes the tags of a student.
func Clear(ctx context.Context, tx DB, studentID string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM student_diet_tags WHERE student_id = $1::uuid`, studentID); err != nil {
		return fmt.Errorf("diet: deleting the tags: %w", err)
	}
	return nil
}

// OpenFlag opens the safety flag of a student for the person who revoked the consent ("" for the operator); one that is open stays.
func OpenFlag(ctx context.Context, tx DB, now time.Time, studentID, userID string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO vital_interest_flags (student_id, opened_at, opened_by) VALUES ($1::uuid, $2, NULLIF($3, '')::uuid)
		ON CONFLICT (student_id) WHERE closed_at IS NULL DO NOTHING`, studentID, now, userID); err != nil {
		return fmt.Errorf("diet: opening the safety flag: %w", err)
	}
	return nil
}

// ErrNoFlag means that the student has no open safety flag.
var ErrNoFlag = errors.New("diet: no open safety flag")

// CloseFlag closes the open safety flag of a student: after the talk (byConsent false) or because the family consented anew. ErrNoFlag when
// there is none.
func CloseFlag(ctx context.Context, tx DB, now time.Time, studentID, userID string, byConsent bool) error {
	tag, err := tx.Exec(ctx, `
		UPDATE vital_interest_flags SET closed_at = $2, closed_by = $3::uuid, closed_by_consent = $4 WHERE student_id = $1::uuid AND closed_at IS NULL`,
		studentID, now, userID, byConsent)
	if err != nil {
		return fmt.Errorf("diet: closing the safety flag: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNoFlag
	}
	return nil
}
