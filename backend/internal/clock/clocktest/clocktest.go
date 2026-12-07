// Package clocktest holds the settable clock of the tests and of the test
// build (cmd/schulkern-e2e, ADR-11). It is a package of its own so that the
// release binary cannot link it: ci/gates.sh fails when `go list -deps
// ./cmd/schulkern` names this path.
package clocktest

import (
	"sync"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
)

// FakeClock stands still until a test sets or advances it. It is safe for
// concurrent use: the test build sets it while the server reads it.
type FakeClock struct {
	mu  sync.Mutex
	now time.Time
}

var _ clock.Clock = (*FakeClock)(nil)

// NewFakeClock returns a clock that shows t.
func NewFakeClock(t time.Time) *FakeClock {
	return &FakeClock{now: t.In(clock.Zurich)}
}

// Now returns the instant the clock shows.
func (f *FakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Set moves the clock to t.
func (f *FakeClock) Set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = t.In(clock.Zurich)
}

// Advance moves the clock by d (backwards if d is negative) and returns the
// new instant.
func (f *FakeClock) Advance(d time.Duration) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	return f.now
}
