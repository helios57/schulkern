package health

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// RetentionYears is how long the health data stays after a student left (category HEALTH, DATA-MODEL §5).
const RetentionYears = 1

// Set writes a consent of a guardian and the two sealed fields of a student, for the fixtures (internal/seed). It is no access through the app and
// writes no entry.
func Set(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, now time.Time, studentID, userID, hint, note string) error {
	if err := consent.Give(ctx, tx, now, studentID, consent.Health, userID); err != nil {
		return err
	}
	s := &Service{keys: keys}
	sealedHint, err := s.seal(studentID, FieldHint, hint)
	if err != nil {
		return err
	}
	sealedNote, err := s.seal(studentID, FieldNote, note)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO student_health_profiles (student_id, emergency_hint_sealed, parents_note_sealed, updated_by, updated_at) VALUES ($1::uuid, $2, $3, $4::uuid, $5)`,
		studentID, sealedHint, sealedNote, userID, now)
	return err
}
