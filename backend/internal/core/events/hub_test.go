package events_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/events"
)

func TestHub_deliversByScopeInOrder(t *testing.T) {
	hub := events.NewHub()
	nora, _ := hub.Subscribe([]string{"user:nora", "school"})
	lukas, _ := hub.Subscribe([]string{"user:lukas"})
	hub.Publish([]events.Event{
		{Seq: 1, Scopes: []string{"user:nora"}, EntityID: "a"},
		{Seq: 2, Scopes: []string{"user:lukas"}, EntityID: "b"},
		{Seq: 3, Scopes: []string{"school"}, EntityID: "c"},
	})
	if hub.Head() != 3 || hub.Count() != 2 {
		t.Fatalf("head %d, count %d", hub.Head(), hub.Count())
	}
	// One Publish is one batch per subscriber, with only its events, in order.
	if b := <-nora.Events(); len(b) != 2 || b[0].EntityID != "a" || b[1].EntityID != "c" {
		t.Fatalf("Nora got %+v, want a and c", b)
	}
	if b := <-lukas.Events(); len(b) != 1 || b[0].EntityID != "b" || len(lukas.Events()) != 0 {
		t.Fatalf("Lukas got %+v and %d more", b, len(lukas.Events()))
	}
	hub.Unsubscribe(nora)
	hub.Unsubscribe(nora) // twice is fine
	if hub.Count() != 1 {
		t.Fatalf("count %d after unsubscribing", hub.Count())
	}
}

// A subscriber that does not keep up is dropped once its buffer is full; the others keep going.
func TestHub_dropsASlowSubscriberOnly(t *testing.T) {
	hub := events.NewHub()
	slow, _ := hub.Subscribe([]string{"school"})
	fast, _ := hub.Subscribe([]string{"school"})
	got := 0
	for i := range events.SubscriberBuffer + 1 {
		hub.Publish([]events.Event{{Seq: int64(i + 1), Scopes: []string{"school"}}})
		<-fast.Events() // the fast one reads each event as it comes
		got++
	}
	if !hub.Dropped(slow) || hub.Dropped(fast) || hub.Count() != 1 {
		t.Fatalf("dropped: slow %v, fast %v, count %d", hub.Dropped(slow), hub.Dropped(fast), hub.Count())
	}
	n := 0
	for range slow.Events() { // closed after what fit
		n++
	}
	if n != events.SubscriberBuffer {
		t.Fatalf("the slow subscriber holds %d events, want %d", n, events.SubscriberBuffer)
	}
	hub.Unsubscribe(fast)
	if got != events.SubscriberBuffer+1 {
		t.Fatalf("the fast subscriber got %d events, want %d", got, events.SubscriberBuffer+1)
	}
}

// One large commit (an import of 66 drafts and its modules, issue #181) fills one slot, not one per
// event: a stream that is not reading at that moment is not dropped and gets every event in order.
func TestHub_oneLargePublishTakesOneSlot(t *testing.T) {
	hub := events.NewHub()
	busy, _ := hub.Subscribe([]string{"teachers"})
	big := make([]events.Event, events.BatchSize)
	for i := range big {
		big[i] = events.Event{Seq: int64(i + 1), Scopes: []string{"teachers"}}
	}
	hub.Publish(big)
	hub.Publish([]events.Event{{Seq: events.BatchSize + 1, Scopes: []string{"teachers"}}})
	if hub.Dropped(busy) || len(busy.Events()) != 2 {
		t.Fatalf("dropped %v, %d slots used, want 2", hub.Dropped(busy), len(busy.Events()))
	}
	var last int64
	for range 2 {
		for _, e := range <-busy.Events() {
			if e.Seq != last+1 {
				t.Fatalf("event %d after %d", e.Seq, last)
			}
			last = e.Seq
		}
	}
	if last != events.BatchSize+1 {
		t.Fatalf("got up to %d, want %d", last, events.BatchSize+1)
	}
	hub.Unsubscribe(busy)
}
