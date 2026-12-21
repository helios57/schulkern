package events_test

import (
	"slices"
	"sync"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/events"
)

// AuthzFactsChanged (REALTIME-AND-TRANSPORT §3, slice 1A.3): only the streams of the named accounts
// are revised; one that lost a scope or its session ends as revoked, one that gained a scope keeps
// running with it, and everybody else's stream is untouched.
func TestHub_reviseEndsOnlyTheStreamsThatLostAScope(t *testing.T) {
	hub := events.NewHub()
	petra := events.Owner{UserID: "petra", SessionID: "p1"}
	petraTab := events.Owner{UserID: "petra", SessionID: "p2"}
	karin := events.Owner{UserID: "karin", SessionID: "k1"}
	lost, _ := hub.SubscribeAs(petra, []string{"user:petra", "office"})
	gained, _ := hub.SubscribeAs(petraTab, []string{"user:petra"})
	other, _ := hub.SubscribeAs(karin, []string{"user:karin", "office"})
	anonymous, _ := hub.Subscribe([]string{"school"})

	var asked []events.Owner
	ended := hub.Revise([]string{"petra"}, func(o events.Owner) ([]string, bool) {
		asked = append(asked, o)
		if o.SessionID == "p1" {
			return []string{"user:petra"}, true // lost office
		}
		return []string{"user:petra", "office"}, true // gained office
	})
	if ended != 1 || len(asked) != 2 || slices.Contains(asked, karin) {
		t.Fatalf("ended %d, asked %v", ended, asked)
	}
	if !hub.Revoked(lost) || hub.Revoked(gained) || hub.Revoked(other) || hub.Dropped(lost) {
		t.Fatalf("revoked: lost %v, gained %v, other %v", hub.Revoked(lost), hub.Revoked(gained), hub.Revoked(other))
	}
	if _, open := <-lost.Events(); open {
		t.Fatal("the revoked stream is still open")
	}
	// The stream that gained office now receives office events; Karin's still does.
	hub.Publish([]events.Event{{Seq: 1, Scopes: []string{"office"}, EntityID: "a"}})
	if e := (<-gained.Events())[0]; e.EntityID != "a" {
		t.Fatalf("the revised stream got %q", e.EntityID)
	}
	if e := (<-other.Events())[0]; e.EntityID != "a" {
		t.Fatalf("Karin got %q", e.EntityID)
	}
	// A session that ended ends its stream; an unknown account changes nothing.
	if n := hub.Revise([]string{"petra"}, func(events.Owner) ([]string, bool) { return nil, false }); n != 1 || !hub.Revoked(gained) {
		t.Fatalf("an ended session: %d streams ended", n)
	}
	if n := hub.Revise([]string{"nobody", ""}, func(events.Owner) ([]string, bool) { t.Fatal("derive called"); return nil, false }); n != 0 {
		t.Fatalf("%d streams ended for nobody", n)
	}
	hub.Unsubscribe(lost) // after a revocation, unsubscribing does nothing
	hub.Unsubscribe(other)
	hub.Unsubscribe(anonymous)
	if hub.Count() != 0 {
		t.Fatalf("%d subscribers left", hub.Count())
	}
}

// A stream that ends while its facts are being derived is left alone, not closed twice.
func TestHub_reviseSkipsAStreamThatEndedMeanwhile(t *testing.T) {
	hub := events.NewHub()
	sub, _ := hub.SubscribeAs(events.Owner{UserID: "petra", SessionID: "p1"}, []string{"office"})
	n := hub.Revise([]string{"petra"}, func(events.Owner) ([]string, bool) {
		hub.Unsubscribe(sub)
		return nil, false
	})
	if n != 0 || hub.Revoked(sub) {
		t.Fatalf("ended %d, revoked %v", n, hub.Revoked(sub))
	}
}

// Revise, Publish, Subscribe and Unsubscribe run at once (go test -race): every stream ends
// exactly once, events reach only the scopes a stream has, and no subscriber is left behind.
func TestHub_reviseRacesPublishAndSubscribe(t *testing.T) {
	hub := events.NewHub()
	const streams = 32
	var wg sync.WaitGroup
	subs := make(chan *events.Subscriber, streams)
	for i := range streams {
		wg.Go(func() {
			owner := events.Owner{UserID: []string{"petra", "karin"}[i%2], SessionID: string(rune('a' + i))}
			sub, _ := hub.SubscribeAs(owner, []string{"user:" + owner.UserID, "office"})
			subs <- sub
			for b := range sub.Events() {
				for _, e := range b {
					if e.Scopes[0] != "office" && e.Scopes[0] != "user:"+owner.UserID {
						t.Errorf("%s got an event of %v", owner.UserID, e.Scopes)
					}
				}
			}
		})
	}
	wg.Go(func() {
		for seq := range int64(200) {
			hub.Publish([]events.Event{{Seq: seq + 1, Scopes: []string{"office"}}})
		}
	})
	wg.Go(func() {
		for range 20 {
			hub.Revise([]string{"petra"}, func(o events.Owner) ([]string, bool) { return []string{"user:" + o.UserID}, true })
		}
	})
	got := make([]*events.Subscriber, 0, streams)
	for range streams {
		got = append(got, <-subs)
	}
	for _, sub := range got {
		hub.Unsubscribe(sub) // a revoked one is gone already
	}
	wg.Wait()
	if hub.Count() != 0 {
		t.Fatalf("%d subscribers left", hub.Count())
	}
}
