package passwords

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// With every slot taken, a computation waits SlotWait and no longer, then gets ErrBusy without
// running; one that gets a slot within the wait runs. In a synctest bubble: time.Sleep moves the
// bubble's fake clock, nothing waits in real time.
func TestInSlot_givesUpAfterTheWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		sem := make(chan struct{}, Slots)
		hold := make(chan struct{})
		for range Slots {
			go func() { _ = inSlot(ctx, sem, SlotWait, func() { <-hold }) }()
		}
		synctest.Wait()

		// A fifth waits the whole SlotWait, then gives up without running.
		busyErr := make(chan error, 1)
		go func() { busyErr <- inSlot(ctx, sem, SlotWait, func() { t.Error("ran without a slot") }) }()
		time.Sleep(SlotWait - time.Millisecond)
		synctest.Wait()
		select {
		case err := <-busyErr:
			t.Fatalf("gave up before SlotWait: %v", err)
		default:
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if err := <-busyErr; !errors.Is(err, ErrBusy) {
			t.Fatalf("after SlotWait: %v, want ErrBusy", err)
		}

		// With every slot still taken, the caller's own end wins over ErrBusy.
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if err := inSlot(cancelled, sem, SlotWait, func() { t.Error("ran without a slot") }); !errors.Is(err, context.Canceled) {
			t.Fatalf("a cancelled caller: %v", err)
		}

		// A sixth gets the slot that frees within its wait, and runs.
		ran := make(chan error, 1)
		go func() { ran <- inSlot(ctx, sem, SlotWait, func() {}) }()
		time.Sleep(time.Second)
		hold <- struct{}{}
		if err := <-ran; err != nil {
			t.Fatalf("a slot freed within the wait: %v", err)
		}

		close(hold)
		synctest.Wait()
	})
}
