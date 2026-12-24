package events_test

import (
	"context"
	"errors"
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
	child, broken := uuidN(1), false
	svc := events.NewService(pool, hub).WithKept(func(_ context.Context, userID string) ([]string, error) {
		if broken {
			return nil, errors.New("no database")
		}
		if userID == "" {
			return nil, errors.New("asked for nobody")
		}
		if userID == "reto" {
			return []string{child}, nil
		}
		return nil, nil
	})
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
	// His rights are read again and nobody can say who is kept from him: he hears nothing until he subscribes anew.
	broken = true
	svc.FactsChanged(context.Background(), []string{"reto"})
	rpc, _ := testfx.ServePipe(t, s.srv, claims("reto"))
	stream := rpc.Open(subscribe, &eventsv1.SubscribeRequest{})
	if r, ok := rpc.Recv(stream, &eventsv1.SubscribeResponse{}); ok || r.Message != "subscribe again" {
		t.Errorf("without a database: %+v", r)
	}
}
