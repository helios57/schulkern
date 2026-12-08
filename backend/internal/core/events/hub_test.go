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
	for _, want := range []string{"a", "c"} {
		if e := <-nora.Events(); e.EntityID != want {
			t.Fatalf("Nora got %s, want %s", e.EntityID, want)
		}
	}
	if e := <-lukas.Events(); e.EntityID != "b" || len(lukas.Events()) != 0 {
		t.Fatalf("Lukas got %s and %d more", e.EntityID, len(lukas.Events()))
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
