// Package diet holds the diet and allergen tags of the students (DATA-MODEL §2, *Diet/allergen tags*; slice 3A.4): a core projection for
// kitchen, care and trips, gated by consent. A tag names an allergen group of the Swiss food information ordinance (LIV) and whether a
// reaction is life-threatening, never a diagnosis; it is not health tier. A feature reads only what consent covers.
package diet

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Allergen is one of the 14 groups of the LIV, numbered in the order of the ordinance.
type Allergen int16

// The groups the fixtures use; the app names every group from its dictionaries, by the number.
const (
	Peanuts Allergen = 5
	Milk    Allergen = 7
	// Groups is the number of groups.
	Groups Allergen = 14
)

// Valid reports whether a is one of the 14 groups.
func (a Allergen) Valid() bool { return a >= 1 && a <= Groups }

// Tag is a tag of a student.
type Tag struct {
	Allergen        Allergen
	LifeThreatening bool
}

// DB is what the package writes and reads with.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Reader is a transaction or a pool.
type Reader interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Set stores a tag of a student with the consent of her guardians at now.
func Set(ctx context.Context, db DB, now time.Time, studentID string, t Tag) error {
	if !t.Allergen.Valid() {
		return errors.New("diet: not one of the 14 allergen groups")
	}
	_, err := db.Exec(ctx, `
		INSERT INTO student_diet_tags (student_id, allergen, life_threatening, consented_at, created_at) VALUES ($1::uuid, $2, $3, $4, $4)
		ON CONFLICT (student_id, allergen) DO UPDATE SET life_threatening = EXCLUDED.life_threatening, consented_at = EXCLUDED.consented_at, revoked_at = NULL`,
		studentID, int16(t.Allergen), t.LifeThreatening, now)
	if err != nil {
		return fmt.Errorf("diet: storing a tag: %w", err)
	}
	return nil
}

// Revoke withdraws the consent for a student's tags: from now on no feature reads them.
func Revoke(ctx context.Context, db DB, now time.Time, studentID string) error {
	if _, err := db.Exec(ctx, `UPDATE student_diet_tags SET revoked_at = $2 WHERE student_id = $1::uuid AND revoked_at IS NULL AND consented_at IS NOT NULL`, studentID, now); err != nil {
		return fmt.Errorf("diet: revoking the consent: %w", err)
	}
	return nil
}

// Flagged are the students of whom a life-threatening allergy is known although the consent was withdrawn: whoever supervises them, at a meal for example, sees
// that there is one and asks the parents, never which (the vital interest of REQ-CUST-GOV-004). While `health` is on, a withdrawal deletes the tags and
// opens a safety flag, which a talk with the parents closes; a tag whose consent was withdrawn without that feature counts the same.
func Flagged(ctx context.Context, db Reader, studentIDs []string) (map[string]bool, error) {
	rows, err := db.Query(ctx, `
		SELECT student_id::text FROM vital_interest_flags WHERE closed_at IS NULL AND student_id = ANY($1::uuid[])
		UNION SELECT student_id::text FROM student_diet_tags
		WHERE student_id = ANY($1::uuid[]) AND life_threatening AND consented_at IS NOT NULL AND revoked_at IS NOT NULL`, studentIDs)
	if err != nil {
		return nil, fmt.Errorf("diet: reading the flags: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("diet: reading the flags: %w", err)
	}
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// Consented returns the tags of the students that a consent covers, by student, in the order of the groups.
func Consented(ctx context.Context, db Reader, studentIDs []string) (map[string][]Tag, error) {
	rows, err := db.Query(ctx, `
		SELECT student_id::text, allergen, life_threatening FROM student_diet_tags
		WHERE student_id = ANY($1::uuid[]) AND consented_at IS NOT NULL AND revoked_at IS NULL ORDER BY student_id, allergen`, studentIDs)
	if err != nil {
		return nil, fmt.Errorf("diet: reading the tags: %w", err)
	}
	out := map[string][]Tag{}
	var id string
	var t Tag
	if _, err := pgx.ForEachRow(rows, []any{&id, &t.Allergen, &t.LifeThreatening}, func() error {
		out[id] = append(out[id], t)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("diet: reading the tags: %w", err)
	}
	return out, nil
}
