package settings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// DefaultCoDecideGrade is the HarmoS grade from which a student co-decides about consents unless the school chooses another: OS 7, the default of
// school_settings.co_decide_grade.
const DefaultCoDecideGrade = 9

// CoDecideGrade returns the grade from which a student capable of judgement decides about her health data herself and co-decides about Microsoft 365
// (REQ-CUST-GOV-004, REQ-CUST-GOV-024).
func CoDecideGrade(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) (int, error) {
	grade := DefaultCoDecideGrade
	err := db.QueryRow(ctx, `SELECT co_decide_grade FROM school_settings`).Scan(&grade)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("settings: reading the co-deciding grade: %w", err)
	}
	return grade, nil
}

// SaveCoDecideGrade writes that grade.
func SaveCoDecideGrade(ctx context.Context, tx DB, now time.Time, grade int) error {
	if grade < 1 || grade > 12 {
		return invalid("co_decide_grade")
	}
	if _, err := tx.Exec(ctx, `UPDATE school_settings SET co_decide_grade = $1, updated_at = $2`, grade, now); err != nil {
		return fmt.Errorf("settings: writing the co-deciding grade: %w", err)
	}
	return nil
}

// CoDecideGradeChanged is the fact that the school changed that grade: a feature with data the students decide about tells the families it concerns.
type CoDecideGradeChanged struct {
	Actor         string // the account of the school admin
	At, Today     time.Time
	Before, After int
}

// FactName implements feature.Fact.
func (CoDecideGradeChanged) FactName() string { return "CoDecideGradeChanged" }
