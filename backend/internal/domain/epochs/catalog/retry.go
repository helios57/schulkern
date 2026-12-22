package catalog

import (
	"errors"
	"sync/atomic"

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
			retried.Add(1)
			continue
		}
		return err
	}
}

// retried counts the transactions Retried ran again.
var retried atomic.Int64

// RetryCount is the number of transactions Retried has run again since the start: a test that provokes an interleaving reads it before
// and after, to see that no deadlock was hidden by a retry. It counts for the whole process, so such a test never runs in parallel
// (no t.Parallel): another test's retry would count too.
func RetryCount() int64 { return retried.Load() }
