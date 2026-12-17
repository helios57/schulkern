package jobs

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// The wait loop runs in a synctest bubble: time is fake and moves only when every goroutine of the
// bubble waits. This file holds no database test (a bubble cannot see a goroutine blocked on the
// network); the SQL is tested on a clone in jobs_test.go.

func TestLoop_stepsAfterEveryIntervalAndStopsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var loop Loop
		var steps atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			loop.Run(ctx, 10*time.Second, func(context.Context) { steps.Add(1) })
			close(done)
		}()

		synctest.Wait()
		if got := steps.Load(); got != 1 {
			t.Fatalf("%d steps at the start, want 1: the loop looks before it waits", got)
		}
		time.Sleep(9 * time.Second)
		synctest.Wait()
		if got := steps.Load(); got != 1 {
			t.Fatalf("%d steps after 9 s, want 1", got)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if got := steps.Load(); got != 2 {
			t.Fatalf("%d steps after 10 s, want 2", got)
		}
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if got := steps.Load(); got != 5 {
			t.Fatalf("%d steps after 40 s, want 5", got)
		}

		// A shutdown never waits for the rest of the interval.
		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("the loop did not end with its context")
		}
		if got := steps.Load(); got != 5 {
			t.Fatalf("%d steps after the end, want 5", got)
		}
	})
}

func TestLoop_wakeRunsTheStepAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var loop Loop
		var steps atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go loop.Run(ctx, time.Hour, func(context.Context) { steps.Add(1) })

		synctest.Wait()
		loop.Wake()
		synctest.Wait()
		if got := steps.Load(); got != 2 {
			t.Fatalf("%d steps after a wake, want 2 without any time passing", got)
		}
		// The interval starts again after a wake.
		time.Sleep(59 * time.Minute)
		synctest.Wait()
		if got := steps.Load(); got != 2 {
			t.Fatalf("%d steps 59 min after the wake, want 2", got)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := steps.Load(); got != 3 {
			t.Fatalf("%d steps an hour after the wake, want 3", got)
		}
	})
}

func TestLoop_wakesWhileAStepRunsAreOneReasonToLookNotTwo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var loop Loop
		var steps atomic.Int32
		hold := make(chan struct{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go loop.Run(ctx, time.Hour, func(context.Context) {
			// The second step is held, so both wakes arrive while the loop cannot react to either.
			if steps.Add(1) == 2 {
				<-hold
			}
		})
		synctest.Wait()
		loop.Wake()
		synctest.Wait() // the second step is running and held
		loop.Wake()
		loop.Wake()
		close(hold)
		synctest.Wait()
		if got := steps.Load(); got != 3 {
			t.Fatalf("%d steps after two wakes during one step, want 3", got)
		}
	})
}

func TestLoop_wakeDuringAStepIsNotLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var loop Loop
		var steps atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go loop.Run(ctx, time.Hour, func(context.Context) {
			// Work is enqueued while the first step is still looking.
			if steps.Add(1) == 1 {
				loop.Wake()
			}
		})
		synctest.Wait()
		if got := steps.Load(); got != 2 {
			t.Fatalf("%d steps, want 2: the wake during the first step must cause a second one", got)
		}
	})
}

func TestLoop_doesNotStartWithAContextThatIsDone(t *testing.T) {
	var loop Loop
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	loop.Run(ctx, time.Hour, func(context.Context) { t.Fatal("the step ran") })
}
