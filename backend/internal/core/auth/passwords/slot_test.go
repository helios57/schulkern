package passwords

import (
	"context"
	"errors"
	"sync"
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

// A batch waits for a first slot like one computation, then keeps the slots it holds until its end:
// with one slot free and every computation taking SlotWait, ten computations take ten times SlotWait
// and none gets ErrBusy (hashed one by one, the second would wait for the first and give up). With
// every slot free it takes as many as it can use, never more than the semaphore holds.
func TestInSlots_aBatchNeverWaitsForItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		sem := make(chan struct{}, Slots)
		hold := make(chan struct{})
		for range Slots - 1 {
			go func() { _ = inSlot(ctx, sem, SlotWait, func() { <-hold }) }()
		}
		synctest.Wait()

		var mu sync.Mutex
		ran, running, most := map[int]bool{}, 0, 0
		slow := func(i int) bool {
			mu.Lock()
			ran[i], running = true, running+1
			most = max(most, running)
			mu.Unlock()
			time.Sleep(SlotWait)
			mu.Lock()
			running--
			mu.Unlock()
			return false
		}
		start := time.Now()
		if err := inSlots(ctx, sem, SlotWait, 10, slow); err != nil {
			t.Fatalf("one free slot: %v", err)
		}
		if took := time.Since(start); took != 10*SlotWait || len(ran) != 10 || most != 1 {
			t.Fatalf("one free slot: took %v, ran %d, at most %d at once; want 10×SlotWait, 10, 1", took, len(ran), most)
		}
		close(hold)
		synctest.Wait()

		ran, most = map[int]bool{}, 0
		start = time.Now()
		if err := inSlots(ctx, sem, SlotWait, 10, slow); err != nil {
			t.Fatalf("every slot free: %v", err)
		}
		if took := time.Since(start); took != 3*SlotWait || len(ran) != 10 || most != Slots {
			t.Fatalf("every slot free: took %v, ran %d, at most %d at once; want 3×SlotWait, 10, %d", took, len(ran), most, Slots)
		}
		if len(sem) != 0 {
			t.Fatalf("%d slots still taken after the batch", len(sem))
		}

		// The end of the caller's context ends the batch before its next computation.
		cancelled, cancel := context.WithCancel(ctx)
		ran = map[int]bool{}
		err := inSlots(cancelled, sem, SlotWait, 10, func(i int) bool {
			slow(i)
			cancel()
			return false
		})
		if !errors.Is(err, context.Canceled) || len(ran) != Slots {
			t.Fatalf("a cancelled batch: %v after %d computations, want context.Canceled after %d", err, len(ran), Slots)
		}
	})
}

// A batch that has its answer starts no further computation: with one slot and the third of ten
// computations answering, three run, and the batch ends without an error.
func TestInSlots_endsWithItsAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sem := make(chan struct{}, 1)
		var ran []int
		err := inSlots(context.Background(), sem, SlotWait, 10, func(i int) bool {
			ran = append(ran, i)
			time.Sleep(time.Second)
			return i == 2
		})
		if err != nil || len(ran) != 3 {
			t.Fatalf("inSlots = %v after %v; want no error after 0, 1, 2", err, ran)
		}
	})
}
