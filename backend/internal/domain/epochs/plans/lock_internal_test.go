package plans

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// A transaction aborted for a deadlock or a serialization failure runs again; any other error, and the
// fourth abort in a row, is the answer.
func TestRetried(t *testing.T) {
	deadlock := fmt.Errorf("enrolling: %w", &pgconn.PgError{Code: "40P01"})
	calls := 0
	if err := retried(func() error {
		calls++
		if calls == 1 {
			return deadlock
		}
		return nil
	}); err != nil || calls != 2 {
		t.Fatalf("a planted deadlock: %v after %d calls", err, calls)
	}

	calls = 0
	err := retried(func() error { calls++; return &pgconn.PgError{Code: "40001"} })
	if !retryable(err) || calls != retries+1 {
		t.Fatalf("a serialization failure every time: %v after %d calls", err, calls)
	}

	calls = 0
	other := &pgconn.PgError{Code: "23505"}
	if err := retried(func() error { calls++; return other }); !errors.Is(err, other) || calls != 1 {
		t.Fatalf("a unique violation is not retried: %v after %d calls", err, calls)
	}
	if retryable(errors.New("plain")) || retryable(nil) {
		t.Fatal("only PostgreSQL aborts are retried")
	}
}
