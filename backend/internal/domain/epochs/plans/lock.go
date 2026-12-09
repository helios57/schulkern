package plans

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Lock order of every command that changes a student's enrolments (DATA-MODEL §4, "Locks"): the
// student's plan row first, then the offerings involved in offering_id order, then the enrolment rows.
// Only a promotion locks a further offering later in the same transaction; a deadlock this leaves is
// resolved by retrying the whole transaction (retried).

// retries is how often a command's transaction runs again after a deadlock or a serialization failure.
const retries = 3

// retryable tells whether PostgreSQL aborted the transaction to break a lock cycle (40P01) or a
// serialization conflict (40001): running it again from the start is safe.
func retryable(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40P01" || pg.Code == "40001")
}

// retried runs a transaction and runs it again, without waiting, while PostgreSQL aborts it for a deadlock
// or a serialization failure, at most retries more times. The abort itself releases the locks of the cycle.
func retried(run func() error) error {
	for attempt := 0; ; attempt++ {
		err := run()
		if attempt < retries && retryable(err) {
			continue
		}
		return err
	}
}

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
