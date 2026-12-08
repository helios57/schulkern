package events_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/events"
)

// While the database is down the relay retries with a growing pause (1, 2, 4, 8, 16, then 30 s)
// instead of spinning, and stops at once when the installation shuts down. In a synctest bubble,
// without a database: the connector fails as a database that is down does.
func TestRelay_backsOffWhileTheDatabaseIsDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var attempts []time.Duration
		start := time.Now()
		down := func(context.Context) (*pgx.Conn, error) {
			attempts = append(attempts, time.Since(start))
			return nil, errors.New("connection refused")
		}
		r := events.NewRelay(nil, down, events.NewHub(), quiet())
		ctx, cancel := context.WithCancel(context.Background())
		ready, done := make(chan struct{}), make(chan struct{})
		go func() {
			r.Run(ctx, ready)
			close(done)
		}()
		<-ready // the first attempt failed: the installation starts anyway, without a leader
		time.Sleep(2 * time.Minute)
		cancel()
		<-done

		want := []time.Duration{0, 1, 3, 7, 15, 31, 61, 91}
		if len(attempts) < len(want) {
			t.Fatalf("attempts at %v, want %v s", attempts, want)
		}
		for i, w := range want {
			if attempts[i] != w*time.Second {
				t.Fatalf("attempt %d at %v, want %d s (all: %v)", i+1, attempts[i], w, attempts)
			}
		}
		if r.Leading() {
			t.Fatal("leading without a database")
		}
		if err := r.Drain(context.Background()); err != nil {
			t.Fatalf("Drain without leading: %v", err)
		}
	})
}

func TestBackoff(t *testing.T) {
	for failure, want := range map[int]time.Duration{0: time.Second, 1: time.Second, 2: 2 * time.Second, 5: 16 * time.Second, 6: 30 * time.Second, 100: 30 * time.Second} {
		if got := events.Backoff(failure); got != want {
			t.Errorf("Backoff(%d) = %v, want %v", failure, got, want)
		}
	}
}
