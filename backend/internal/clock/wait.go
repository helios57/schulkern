package clock

import (
	"context"
	"time"
)

// Wait blocks for d of real time, or until ctx is done; it then returns the
// context's error.
//
// Real time is not business time. Business time (a date, a deadline, "due
// now") is a Clock's Now, which a test sets. Waiting is what a loop does
// between two looks: the poll interval of the job runner and of the outbox
// relay, the backoff while the database or the mail server is down. It is the
// one timer of the release binary (ci/check-now.mjs allows no other), so every
// wait ends with its context: a shutdown never waits for a timer. The test
// build does not wait for it either: quiesce runs what is due at once, and a
// unit test of a backoff runs under testing/synctest, which moves this timer.
//
// A time limit for I/O needs no timer and no clock: context.WithTimeout, and
// for a connection deadline the context's Deadline.
func Wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
