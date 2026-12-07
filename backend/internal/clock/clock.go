// Package clock is the one time source of Schulkern (REQ-TECH-SYS-007).
//
// Ported from lernja-proto/sdk/go/clock. Changes (AGENTS.md §3): SystemClock
// returns Europe/Zurich wall-clock instead of UTC, and FakeClock is guarded by
// a mutex because the test build sets it while the server reads it.
//
// Domain code never calls time.Now() and SQL never calls now() for business
// time: the instant comes from an injected Clock and travels as a parameter.
package clock

import (
	"sync"
	"time"
	_ "time/tzdata" // the release image is FROM scratch and has no zoneinfo
)

// Zurich is the school's time zone. Every business date and deadline is
// Europe/Zurich wall-clock.
var Zurich = mustLoad("Europe/Zurich")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic("clock: " + err.Error())
	}
	return loc
}

// Clock returns the current instant in Europe/Zurich.
type Clock interface {
	Now() time.Time
}

// SystemClock is the real clock.
type SystemClock struct{}

// Now returns the current instant in Europe/Zurich.
func (SystemClock) Now() time.Time { return time.Now().In(Zurich) }

// FakeClock stands still until a test sets or advances it. It is safe for
// concurrent use.
type FakeClock struct {
	mu  sync.Mutex
	now time.Time
}

// NewFakeClock returns a clock that shows t.
func NewFakeClock(t time.Time) *FakeClock {
	return &FakeClock{now: t.In(Zurich)}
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
	f.now = t.In(Zurich)
}

// Advance moves the clock by d (backwards if d is negative) and returns the
// new instant.
func (f *FakeClock) Advance(d time.Duration) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	return f.now
}
