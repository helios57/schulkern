// Package clock is the one time source of Schulkern (REQ-TECH-SYS-007).
//
// Ported from lernja-proto/sdk/go/clock. Changes (AGENTS.md §3): SystemClock
// returns Europe/Zurich wall-clock instead of UTC, and the settable clock
// lives in the subpackage clocktest (mutex-guarded), which the release binary
// never links.
//
// Domain code never calls time.Now() and SQL never calls now() for business
// time: the instant comes from an injected Clock and travels as a parameter.
package clock

import (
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
