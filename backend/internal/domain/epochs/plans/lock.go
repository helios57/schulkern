package plans

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// Lock order of every command that changes a student's enrolments (DATA-MODEL §4, "Locks"): the
// student's plan row first, then the offerings involved in offering_id order, then the enrolment rows.
// Only a promotion locks a further offering later in the same transaction; a deadlock this leaves is
// resolved by retrying the whole transaction (catalog.Retried).

// lockOfferings locks the offerings in offering_id order (empty IDs are left out).
func lockOfferings(ctx context.Context, tx pgx.Tx, ids ...string) error {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == "" })
	_, err := tx.Exec(ctx, `SELECT 1 FROM module_offerings WHERE offering_id = ANY($1::uuid[]) ORDER BY offering_id FOR UPDATE`, ids)
	return err
}

// lockForEnrolment takes the plan and then the offering of an enrolment (a valid UUID) of the given student,
// before the caller locks the enrolment itself. Both never change for an enrolment, so finding them
// unlocked is safe. An enrolment of another student, or an unknown one, locks nothing, so a caller who
// knows a foreign enrolment ID cannot hold that student's locks; the caller's own query answers NOT_FOUND.
func lockForEnrolment(ctx context.Context, tx pgx.Tx, enrolment, student string) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM epoch_plans WHERE plan_id = (
		SELECT en.plan_id FROM enrolments en JOIN epoch_plans p ON p.plan_id = en.plan_id
		WHERE en.enrolment_id = $1::uuid AND p.student_id = $2::uuid) FOR UPDATE`, enrolment, student); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM module_offerings WHERE offering_id = (
		SELECT en.offering_id FROM enrolments en JOIN epoch_plans p ON p.plan_id = en.plan_id
		WHERE en.enrolment_id = $1::uuid AND p.student_id = $2::uuid) FOR UPDATE`, enrolment, student)
	return err
}

// LockPlans locks the plan rows of an offering's enrolments in plan_id order, before the caller locks the
// offering itself (offerings.Places): the lock order of *Locks* for a command of the offering that rewrites
// enrolments of many plans. onlyWaitlisted leaves out every plan without a waitlisted enrolment there (a
// promotion); otherwise every pending, requested, confirmed or waitlisted enrolment counts (a cancel). An
// unknown offering locks nothing.
func (s *Service) LockPlans(ctx context.Context, tx pgx.Tx, offeringID string, onlyWaitlisted bool) error {
	// An offering of a series (slice 2D.24) works on the enrolments of every offering of it: the places of a whole-year series
	// are one, and a promotion, a draw or a change of the series rewrites them all.
	_, err := tx.Exec(ctx, `
		SELECT 1 FROM epoch_plans WHERE plan_id IN (
			SELECT plan_id FROM enrolments WHERE offering_id IN (
			      SELECT m.offering_id FROM module_offerings o JOIN module_offerings m ON m.series_id = o.series_id
			      WHERE o.offering_id = $1::uuid
			      UNION SELECT $1::uuid)
			  AND CASE WHEN $2 THEN status = 'WAITLISTED' ELSE status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED') END)
		ORDER BY plan_id FOR UPDATE`, offeringID, onlyWaitlisted)
	return err
}
