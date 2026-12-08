package clock

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// Under synctest the timer of Wait is moved, not waited for: this is how a
// backoff or a poll loop is tested without real time passing.
func TestWait_returnsAfterTheDurationOrWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if err := Wait(t.Context(), 30*time.Second); err != nil {
			t.Fatalf("Wait = %v, want nil", err)
		}
		if waited := time.Since(start); waited != 30*time.Second {
			t.Fatalf("waited %v, want 30s", waited)
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start = time.Now()
		if err := Wait(ctx, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Wait with a context that ends first = %v, want its error", err)
		}
		if waited := time.Since(start); waited != time.Second {
			t.Fatalf("waited %v, want the context's 1s", waited)
		}

		done, stop := context.WithCancel(t.Context())
		stop()
		if err := Wait(done, time.Minute); !errors.Is(err, context.Canceled) {
			t.Fatalf("Wait with a context that is done = %v, want its error", err)
		}
	})
}
