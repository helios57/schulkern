package events_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/helios57/NgGoRPC/wsgrpc/v2"

	"github.com/helios57/schulkern/backend/internal/core/events"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-SAFE-012: an event about somebody whom a pickup restriction keeps from a person does not reach her stream, neither live nor when she comes back
// for what she missed; what is written to her own account does, and everybody else hears all of it. While the database cannot tell, nothing does.
func TestSubscribe_whoIsKeptFromHer(t *testing.T) {
	pool, hub := testfx.NewPool(t), events.NewHub()
	s := &streamSite{t: t, pool: pool, relay: startRelay(t, pool, hub), relayHub: hub, srv: httpapi.NewRPCServer(nil, nil, nil)}
	const keeping = "test.Kept"
	child, broken, kept := uuidN(1), atomic.Bool{}, atomic.Value{}
	kept.Store([]string{child})
	asked := sync.Map{} // who is kept from somebody else
	svc := events.NewService(pool, hub).WithKept(func(_ context.Context, userID string) ([]string, error) {
		if broken.Load() {
			return nil, errors.New("no database")
		}
		if userID == "" {
			return nil, errors.New("asked for nobody")
		}
		if userID == "reto" {
			return slices.Clone(kept.Load().([]string)), nil
		}
		more, _ := asked.Load(userID)
		ids, _ := more.([]string)
		return ids, nil
	}, keeping)
	eventsv1.RegisterEventServiceServer(s.srv, svc)
	write := func(scope, id string) {
		t.Helper()
		appendEvent(t, pool, scope, id, at)
		if err := s.relay.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	write("school", child)    // seq 1
	write("school", uuidN(2)) // seq 2
	write("school", child)    // seq 3
	write("user:reto", child) // seq 4
	write("school", uuidN(2)) // seq 5
	seqs := func(b *eventsv1.SubscribeResponse) (out []int64) {
		for _, e := range b.Events {
			out = append(out, e.PublishedSeq)
		}
		return out
	}
	// A paired tablet is no person: no restriction names it, and its stream opens like every other (UJ-11.S6).
	tablet, _ := testfx.ServePipe(t, s.srv, &wsgrpc.TicketClaims{Subject: "tablet", SessionID: "tablet", Roles: []string{"device:kitchen"}})
	first := &eventsv1.SubscribeResponse{}
	if r, ok := tablet.Recv(tablet.Open(subscribe, &eventsv1.SubscribeRequest{}), first); !ok || first.Head != 5 {
		t.Errorf("a tablet hears nothing: %+v", r)
	}
	him, his, missed := s.subscribe("reto", 1)
	if got := seqs(missed); len(got) != 3 || got[0] != 2 || got[1] != 4 || got[2] != 5 || missed.Head != 5 {
		t.Errorf("he missed %v up to %d", got, missed.Head)
	}
	if _, _, all := s.subscribe("mirjam", 1); len(all.Events) != 3 || all.Events[1].PublishedSeq != 3 {
		t.Errorf("somebody else missed %v", seqs(all))
	}
	write("school", child)    // seq 6
	write("school", uuidN(3)) // seq 7
	live := &eventsv1.SubscribeResponse{}
	for len(live.Events) == 0 {
		if _, ok := him.Recv(his, live); !ok {
			t.Fatal("his stream ended")
		}
	}
	if got := seqs(live); len(got) != 1 || got[0] != 7 {
		t.Errorf("live he hears %v", got)
	}
	// Another child is kept from him too. The event of his own account comes first; with it he is asked for again, before anything else of the change
	// goes out: his pages load everything anew, and nothing of the change reaches him.
	kept.Store([]string{child, uuidN(3)})
	appendTyped(t, pool, keeping, "user:reto", child, at) // seq 8
	appendEvent(t, pool, "school", uuidN(3), at)          // seq 9
	if err := s.relay.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := &eventsv1.SubscribeResponse{}
	for again.SnapshotRequired == nil {
		if _, ok := him.Recv(his, again); !ok || len(again.Events) > 0 {
			t.Fatalf("he hears %v (the stream is open: %t)", seqs(again), ok)
		}
	}
	write("school", uuidN(3)) // seq 10
	write("school", uuidN(2)) // seq 11
	for live.Reset(); len(live.Events) == 0; {
		if _, ok := him.Recv(his, live); !ok {
			t.Fatal("his stream ended")
		}
	}
	if got := seqs(live); len(got) != 1 || got[0] != 11 {
		t.Errorf("afterwards he hears %v", got)
	}
	// Somebody whom no restriction named is asked for again only with such an event: from then on the child is kept from her too.
	her, hers, _ := s.subscribe("sandra", 11)
	asked.Store("sandra", []string{child})
	// Any other event to her own account goes out as it is, also about a child: a page that keeps what it read asks again for just that.
	write("user:sandra", uuidN(3)) // seq 12
	for live.Reset(); len(live.Events) == 0; {
		if _, ok := her.Recv(hers, live); !ok || live.SnapshotRequired != nil {
			t.Fatalf("a change to her children is not told to her: %v (the stream is open: %t)", live, ok)
		}
	}
	if e := live.Events[0]; e.Type != "test.Thing" || e.EntityId != uuidN(3) {
		t.Errorf("she hears %v", live.Events)
	}
	restricted := func(user string) {
		t.Helper()
		appendTyped(t, pool, keeping, "user:"+user, child, at)
		if err := s.relay.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	restricted("sandra") // seq 13
	for again.Reset(); again.SnapshotRequired == nil; {
		if _, ok := her.Recv(hers, again); !ok || len(again.Events) > 0 {
			t.Fatalf("she hears %v (the stream is open: %t)", seqs(again), ok)
		}
	}
	// Her stream was down while it was recorded: her pages are older than that, so they load again, and nothing is replayed.
	if _, _, back := s.subscribe("sandra", 12); back.SnapshotRequired == nil || len(back.Events) != 0 || back.Head != 13 {
		t.Errorf("back after the restriction she gets %v", back)
	}
	if _, _, back := s.subscribe("mirjam", 12); back.SnapshotRequired != nil {
		t.Error("somebody else loads everything again")
	}
	// A stream that opened after the restriction, but before its event was delivered: it knows who is kept from her already, her pages do not.
	asked.Store("karin", []string{child})
	other, others, _ := s.subscribe("karin", 13)
	restricted("karin") // seq 14
	for again.Reset(); again.SnapshotRequired == nil; {
		if _, ok := other.Recv(others, again); !ok || len(again.Events) > 0 {
			t.Fatalf("she hears %v (the stream is open: %t)", seqs(again), ok)
		}
	}
	// Nobody can say who is kept from him: his stream ends, and no new one opens.
	broken.Store(true)
	write("school", uuidN(2)) // seq 15
	for open := true; open; {
		r, ok := him.Recv(his, live)
		if open = ok; !ok && r.Message != "subscribe again" {
			t.Errorf("without a database: %+v", r)
		}
	}
	rpc, _ := testfx.ServePipe(t, s.srv, claims("reto"))
	stream := rpc.Open(subscribe, &eventsv1.SubscribeRequest{})
	if r, ok := rpc.Recv(stream, &eventsv1.SubscribeResponse{}); ok || r.Message != "subscribe again" {
		t.Errorf("without a database: %+v", r)
	}
}
