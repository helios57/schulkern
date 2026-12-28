package daysheet

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/duty"
)

// Teaching tells core whom a teacher teaches (duty.Teaching, slice 6A.1; REQ-CUST-GOV-004): the students confirmed in one of her offerings of the
// epoch that holds the day, a trial included, in one of her offerings of a special day in it, and those of an offering she holds for somebody on the day. With it every teacher of a student sees the student's allergies.
type Teaching struct{}

// taughtSQL is whom each teacher teaches in the epoch that holds the day $1, who entered the child, and since when.
const taughtSQL = `
	SELECT pl.student_id, t.user_id, en.entered_by, greatest(lower(ep.active_period), ((CASE WHEN en.entered_by IS NULL THEN coalesce(en.decided_at, en.created_at) ELSE en.updated_at END)
	       AT TIME ZONE 'Europe/Zurich')::date) AS since
	FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN epochs ep ON ep.epoch_id = pl.epoch_id
	JOIN module_offering_teachers t ON t.offering_id = en.offering_id
	WHERE ep.active_period @> $1::date AND en.status = 'CONFIRMED'
	UNION ALL
	SELECT en.student_id, t.user_id, en.entered_by, greatest(lower(ep.active_period), (en.entered_at AT TIME ZONE 'Europe/Zurich')::date)
	FROM special_enrolments en JOIN special_offerings o ON o.offering_id = en.offering_id AND o.released
	JOIN special_days d ON d.special_day_id = o.special_day_id AND d.released_at IS NOT NULL JOIN epochs ep ON ep.epoch_id = d.epoch_id
	JOIN special_offering_teachers t ON t.offering_id = o.offering_id
	WHERE ep.active_period @> $1::date AND en.status = 'CONFIRMED'
	UNION ALL
	SELECT pl.student_id, c.substitute_id, NULL, c.day
	FROM offering_covers c JOIN enrolments en ON en.offering_id = c.offering_id AND en.status = 'CONFIRMED' JOIN epoch_plans pl ON pl.plan_id = en.plan_id
	WHERE c.day = $1::date AND c.substitute_id IS NOT NULL`

// Teaches implements duty.Teaching.
func (Teaching) Teaches(ctx context.Context, db duty.Querier, day time.Time, userID, studentID string) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM (`+taughtSQL+`) x WHERE x.user_id = $2::uuid AND x.student_id = $3::uuid)`,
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
		SELECT DISTINCT ON (x.student_id) x.student_id::text, coalesce(x.entered_by::text, ''), x.since FROM (`+taughtSQL+`) x WHERE x.user_id = $2::uuid
		ORDER BY x.student_id, coalesce(x.entered_by = x.user_id, false), x.since`, day.Format(time.DateOnly), userID)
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
