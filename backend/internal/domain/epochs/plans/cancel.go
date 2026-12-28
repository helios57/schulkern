package plans

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// cancelEnrolment ends one enrolment by a command of the plan; cause is its cancel_reason.
func cancelEnrolment(ctx context.Context, tx pgx.Tx, now time.Time, enrolment, cause string) error {
	_, err := tx.Exec(ctx, `
		UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = $3, updated_at = $2, row_version = row_version + 1
		WHERE enrolment_id = $1::uuid`, enrolment, now, cause)
	return err
}

// CancelEnrolments ends the enrolments of a cancelled offering (offerings.Places, slice 2D.3; UJ-17.S40; DATA-MODEL
// §4, "Cancelling an offering"): every pending, requested, confirmed or waitlisted one becomes CANCELLED with
// cancel_reason OFFERING_CANCELLED, so its window is free in the plan again; the plans keep their state. The live
// event of each plan reaches the office, the student's circle and the offering's teachers. It returns the students.
// The caller holds the offering's lock and tells the people.
func (s *Service) CancelEnrolments(ctx context.Context, tx pgx.Tx, now time.Time, offeringID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		UPDATE enrolments en SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = 'OFFERING_CANCELLED', updated_at = $2,
		       draw_position = NULL, alternative_offering_id = NULL, row_version = en.row_version + 1
		FROM epoch_plans pl
		WHERE pl.plan_id = en.plan_id AND en.offering_id = $1::uuid AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')
		RETURNING pl.student_id::text`, offeringID, now)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	var students []string
	for _, id := range ids {
		if !contains(students, id) {
			students = append(students, id)
		}
	}
	trows, err := tx.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid ORDER BY user_id`, offeringID)
	if err != nil {
		return nil, err
	}
	teachers, err := pgx.CollectRows(trows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, st := range students {
		circle, err := catalog.EnrolledCircle(ctx, tx, catalog.Day(now), st, offeringID)
		if err != nil {
			return nil, err
		}
		scopes := []string{events.ScopeOffice}
		for _, u := range append(circle, teachers...) {
			if sc := events.UserScope(u); !contains(scopes, sc) {
				scopes = append(scopes, sc)
			}
		}
		if err := planChanged(ctx, tx, now, scopes, st); err != nil {
			return nil, err
		}
	}
	return students, nil
}
