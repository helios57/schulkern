package jobs

import (
	"context"
	"sync"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
)

// Loop calls a step again and again: after every interval of real time
// (clock.Wait, which ends with its context), and at once when Wake is called.
// What the step finds due is its own business; it reads the injected clock.
// The zero value is ready.
type Loop struct {
	mu     sync.Mutex
	woken  bool               // a Wake arrived that no step has answered yet
	cancel context.CancelFunc // ends the wait under way, if any
}

// Run calls step until ctx is done. A Wake during a step, or between two
// steps, is not lost: the next step follows without a wait.
func (l *Loop) Run(ctx context.Context, interval time.Duration, step func(context.Context)) {
	for ctx.Err() == nil {
		step(ctx)

		l.mu.Lock()
		if l.woken {
			l.woken = false
			l.mu.Unlock()
			continue
		}
		wait, cancel := context.WithCancel(ctx)
		l.cancel = cancel
		l.mu.Unlock()

		_ = clock.Wait(wait, interval)

		l.mu.Lock()
		l.cancel = nil
		l.woken = false
		l.mu.Unlock()
		cancel()
	}
}

// Wake makes the loop run its step now instead of after the rest of the interval.
func (l *Loop) Wake() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.woken = true
	if l.cancel != nil {
		l.cancel()
	}
}
