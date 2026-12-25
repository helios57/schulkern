// Package consent holds the consents of the families (DATA-MODEL §4, REQ-CUST-GOV-004; slice 6A.1): a fact per purpose with the person and
// the instant it was given and revoked. Each purpose stands alone: a consent to the health data says nothing about photos, excursions or
// Microsoft 365. The feature that needs a purpose decides who may give and revoke it.
package consent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Purpose is what a consent covers.
type Purpose string

const (
	// Health covers allergies, the emergency hint and the parents' note.
	Health Purpose = "HEALTH"
	// EmergencyList covers that the important information (package importantinfo) stands on the emergency list the school hangs up.
	EmergencyList Purpose = "EMERGENCY_LIST"
	// DiagnosisTeam covers that the teachers and the care staff of the level read the text about the diagnoses.
	DiagnosisTeam Purpose = "DIAGNOSIS_TEAM"
)

// DB is a transaction or a pool.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// State is the latest consent of a student for a purpose; the zero value says that there never was one.
type State struct {
	GivenAt, RevokedAt time.Time // RevokedAt is zero while it stands
	GivenBy, RevokedBy string    // the names, "" for an account that is gone
	RevokedByID        string    // the account of RevokedBy
}

// Stands reports whether the consent holds.
func (s State) Stands() bool { return !s.GivenAt.IsZero() && s.RevokedAt.IsZero() }

// Errors of Give and Revoke.
var (
	ErrGiven    = errors.New("consent: it stands already")
	ErrNotGiven = errors.New("consent: there is none that stands")
)

// Read returns the latest consent.
func Read(ctx context.Context, db DB, studentID string, p Purpose) (State, error) {
	var s State
	var revoked *time.Time
	err := db.QueryRow(ctx, `
		SELECT c.given_at, c.revoked_at, coalesce(g.first_name || ' ' || g.last_name, ''), coalesce(r.first_name || ' ' || r.last_name, ''), coalesce(c.revoked_by::text, '')
		FROM consents c LEFT JOIN users g ON g.user_id = c.given_by LEFT JOIN users r ON r.user_id = c.revoked_by
		WHERE c.student_id = $1::uuid AND c.purpose = $2 ORDER BY c.revoked_at IS NULL DESC, c.given_at DESC, c.consent_id DESC LIMIT 1`, studentID, string(p)).
		Scan(&s.GivenAt, &revoked, &s.GivenBy, &s.RevokedBy, &s.RevokedByID)
	if errors.Is(err, pgx.ErrNoRows) {
		return State{}, nil
	}
	if err != nil {
		return State{}, fmt.Errorf("consent: reading: %w", err)
	}
	if revoked != nil {
		s.RevokedAt = *revoked
	}
	return s, nil
}

// Give records a consent; ErrGiven when one stands.
func Give(ctx context.Context, tx DB, now time.Time, studentID string, p Purpose, userID string) error {
	tag, err := tx.Exec(ctx, `
		INSERT INTO consents (student_id, purpose, given_by, given_at) VALUES ($1::uuid, $2, $3::uuid, $4)
		ON CONFLICT (student_id, purpose) WHERE revoked_at IS NULL DO NOTHING`, studentID, string(p), userID, now)
	if err != nil {
		return fmt.Errorf("consent: giving: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrGiven
	}
	return nil
}

// Revoke ends the consent that stands, by the person of userID ("" for the operator); ErrNotGiven for none. What it covered is the caller's to delete in the same transaction.
func Revoke(ctx context.Context, tx DB, now time.Time, studentID string, p Purpose, userID string) error {
	tag, err := tx.Exec(ctx, `
		UPDATE consents SET revoked_at = greatest($4, given_at), revoked_by = NULLIF($3, '')::uuid WHERE student_id = $1::uuid AND purpose = $2 AND revoked_at IS NULL`,
		studentID, string(p), userID, now)
	if err != nil {
		return fmt.Errorf("consent: revoking: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotGiven
	}
	return nil
}
