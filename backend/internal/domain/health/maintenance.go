package health

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// RetentionYears is how long the health data stays after a student left (category HEALTH, DATA-MODEL §5).
const RetentionYears = 1

// Retention deletes the health data of the students whose last enrolment ended more than a year ago: the sealed fields, the allergies, the safety
// flags, the important information and the consents. An enrolment without an end counts as going on. It is the feature's maintenance hook and runs every night, whether the feature is on or off. One student is one transaction, so
// a run that is interrupted goes on the next night.
func Retention(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	rows, err := pool.Query(ctx, `
		SELECT s.student_id::text FROM students s
		WHERE (SELECT max(coalesce(upper(e.active_period), 'infinity')) FROM student_enrollments e WHERE e.student_id = s.student_id) <= $1::date
		  AND (EXISTS (SELECT 1 FROM student_health_profiles h WHERE h.student_id = s.student_id) OR EXISTS (SELECT 1 FROM student_diet_tags d WHERE d.student_id = s.student_id)
		       OR EXISTS (SELECT 1 FROM vital_interest_flags f WHERE f.student_id = s.student_id) OR EXISTS (SELECT 1 FROM consents k WHERE k.student_id = s.student_id AND k.purpose IN ('HEALTH', 'EMERGENCY_LIST'))
		       OR EXISTS (SELECT 1 FROM student_important_infos i WHERE i.student_id = s.student_id) OR EXISTS (SELECT 1 FROM student_important_info_reports r WHERE r.student_id = s.student_id))
		ORDER BY s.student_id`, duty.DayOf(now).AddDate(-RetentionYears, 0, 0).Format(time.DateOnly))
	if err != nil {
		return fmt.Errorf("health: retention: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("health: retention: %w", err)
	}
	for _, id := range ids {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
				return err
			}
			if err := erase(ctx, tx, id); err != nil {
				return err
			}
			for _, sql := range []string{`DELETE FROM vital_interest_flags WHERE student_id = $1::uuid`, `DELETE FROM student_important_infos WHERE student_id = $1::uuid`,
				`DELETE FROM student_important_info_reports WHERE student_id = $1::uuid`,
				`DELETE FROM consents WHERE student_id = $1::uuid AND purpose IN ('HEALTH', 'EMERGENCY_LIST')`} {
				if _, err := tx.Exec(ctx, sql, id); err != nil {
					return err
				}
			}
			_, err := accesslog.Append(ctx, tx, accesslog.Entry{At: now, Role: "SYSTEM", Action: accesslog.Delete, Student: id, Fields: []string{fieldProfile}, Purpose: purposeRetention})
			return err
		}); err != nil {
			return fmt.Errorf("health: retention: %w", err)
		}
	}
	return nil
}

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
