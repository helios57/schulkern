package catalog

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// Retries is how often a command's transaction runs again after a deadlock or a serialization failure.
const Retries = 3

// Retryable tells whether PostgreSQL aborted the transaction to break a lock cycle (40P01) or a
// serialization conflict (40001): running it again from the start is safe.
func Retryable(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40P01" || pg.Code == "40001")
}

// Retried runs a transaction and runs it again, without waiting, while PostgreSQL aborts it for a deadlock
// or a serialization failure, at most Retries more times. The abort itself releases the locks of the cycle.
func Retried(run func() error) error {
	for attempt := 0; ; attempt++ {
		err := run()
		if attempt < Retries && Retryable(err) {
			continue
		}
		return err
	}
}
