package daysheet

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/duty"
)

// Teaching tells core whom a teacher teaches (duty.Teaching, slice 6A.1; REQ-CUST-GOV-004): the students confirmed in one of her offerings of the
// epoch that holds the day, a trial included. With it every teacher of a student sees the student's allergies.
type Teaching struct{}

// Teaches implements duty.Teaching.
func (Teaching) Teaches(ctx context.Context, db duty.Querier, day time.Time, userID, studentID string) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN epochs ep ON ep.epoch_id = pl.epoch_id
			JOIN module_offering_teachers t ON t.offering_id = en.offering_id
			WHERE ep.active_period @> $1::date AND en.status = 'CONFIRMED' AND t.user_id = $2::uuid AND pl.student_id = $3::uuid)`,
		day.Format(time.DateOnly), userID, studentID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("daysheet: reading whom a teacher teaches: %w", err)
	}
	return ok, nil
}

// Taught implements duty.Teaching: the students of Teaches. An enrolment that a member of the staff entered counts from the day it was entered last, so one
// that was cancelled and entered again does not look old.
func (Teaching) Taught(ctx context.Context, db duty.Querier, day time.Time, userID string) (map[string]duty.Taught, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT ON (pl.student_id) pl.student_id::text, coalesce(en.entered_by::text, ''),
		       greatest(lower(ep.active_period), ((CASE WHEN en.entered_by IS NULL THEN coalesce(en.decided_at, en.created_at) ELSE en.updated_at END)
		                AT TIME ZONE 'Europe/Zurich')::date) AS since
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN epochs ep ON ep.epoch_id = pl.epoch_id
		JOIN module_offering_teachers t ON t.offering_id = en.offering_id
		WHERE ep.active_period @> $1::date AND en.status = 'CONFIRMED' AND t.user_id = $2::uuid
		ORDER BY pl.student_id, coalesce(en.entered_by = t.user_id, false), since`, day.Format(time.DateOnly), userID)
	if err != nil {
		return nil, fmt.Errorf("daysheet: reading whom a teacher teaches: %w", err)
	}
	out := map[string]duty.Taught{}
	var student string
	var x duty.Taught
	if _, err := pgx.ForEachRow(rows, []any{&student, &x.EnteredBy, &x.Since}, func() error { out[student] = x; return nil }); err != nil {
		return nil, fmt.Errorf("daysheet: reading whom a teacher teaches: %w", err)
	}
	return out, nil
}
