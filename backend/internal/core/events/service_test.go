package events_test

import (
	"context"
	"testing"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/events"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const subscribe = "/schulkern.events.v1.EventService/Subscribe"

// The stream over the real transport (NgGoRPC frames into wsgrpc with the options and the authz
// interceptor of the installation), on a database clone with a running relay.
type streamSite struct {
	t        *testing.T
	pool     *pgxpool.Pool
	relay    *events.Relay
	relayHub *events.Hub
	srv      *wsgrpc.Server
}

func newStreamSite(t *testing.T) *streamSite {
	pool := testfx.NewPool(t)
	hub := events.NewHub()
	s := &streamSite{t: t, pool: pool, relay: startRelay(t, pool, hub), relayHub: hub, srv: httpapi.NewRPCServer(nil, nil, nil)}
	eventsv1.RegisterEventServiceServer(s.srv, events.NewService(pool, hub))
	return s
}

func (s *streamSite) publish(scope string, n int) {
	s.t.Helper()
	for i := range n {
		appendEvent(s.t, s.pool, scope, uuidN(i+1), at)
	}
	if err := s.relay.Drain(context.Background()); err != nil {
		s.t.Fatal(err)
	}
}

func claims(user string) *wsgrpc.TicketClaims {
	return &wsgrpc.TicketClaims{Subject: user, SessionID: "s-" + user, Roles: []string{"GUARDIAN"}}
}

func (s *streamSite) subscribe(user string, last int64) (*testfx.RPC, uint32, *eventsv1.SubscribeResponse) {
	s.t.Helper()
	rpc, _ := testfx.ServePipe(s.t, s.srv, claims(user))
	stream := rpc.Open(subscribe, &eventsv1.SubscribeRequest{LastSeenPubSeq: last})
	first := &eventsv1.SubscribeResponse{}
	if r, ok := rpc.Recv(stream, first); !ok {
		s.t.Fatalf("no first batch: %+v", r)
	}
	return rpc, stream, first
}

// A client that was away gets what it missed of its own scopes, in order, then live events.
func TestSubscribe_replaysTheMissedEventsOfItsScopesThenGoesLive(t *testing.T) {
	s := newStreamSite(t)
	s.publish("user:mirjam", 2)  // seq 1, 2
	s.publish("user:someone", 1) // seq 3
	s.publish("school", 1)       // seq 4

	rpc, stream, first := s.subscribe("mirjam", 1)
	if first.Head != 4 || first.SnapshotRequired != nil || len(first.Events) != 2 ||
		first.Events[0].PublishedSeq != 2 || first.Events[1].PublishedSeq != 4 {
		t.Fatalf("replay after 1: %v", first)
	}
	if e := first.Events[0]; e.Type != "test.Thing" || e.RowVersion != 1 || len(e.Payload) != 1 || e.EntityId != uuidN(2) {
		t.Fatalf("envelope: %v", e)
	}

	appendEvent(t, s.pool, "user:mirjam", uuidN(9), at)
	if err := s.relay.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	live := &eventsv1.SubscribeResponse{}
	if _, ok := rpc.Recv(stream, live); !ok || len(live.Events) != 1 || live.Events[0].PublishedSeq != 5 || live.Head != 5 {
		t.Fatalf("live: %v", live)
	}
}

// A fresh client gets no replay, only the head to resume from.
func TestSubscribe_aFreshClientStartsAtTheHead(t *testing.T) {
	s := newStreamSite(t)
	s.publish("user:mirjam", 3)
	_, _, first := s.subscribe("mirjam", 0)
	if first.Head != 3 || len(first.Events) != 0 || first.SnapshotRequired != nil {
		t.Fatalf("fresh: %v", first)
	}
}

// -1 is "connected before, no position known": the server answers with a reload, also with an empty log and with events, and
// 0 does not (slice 2D.27; proto comment of last_seen_pub_seq).
func TestSubscribe_minusOneMeansReload(t *testing.T) {
	s := newStreamSite(t)
	if _, _, first := s.subscribe("mirjam", -1); first.SnapshotRequired == nil || first.Head != 0 || len(first.Events) != 0 {
		t.Fatalf("-1 on an empty log: %v", first)
	}
	s.publish("user:mirjam", 2)
	if _, _, first := s.subscribe("mirjam", -1); first.SnapshotRequired == nil || first.Head != 2 || len(first.Events) != 0 {
		t.Fatalf("-1 with events: %v", first)
	}
	if _, _, first := s.subscribe("mirjam", 0); first.SnapshotRequired != nil || len(first.Events) != 0 {
		t.Fatalf("0 is a fresh start: %v", first)
	}
}

// REQ-TECH-RPC-005: more than 500 missed events, or a client ahead of the server (a restored
// database), reload instead of replaying.
func TestSubscribe_tooFarBehindOrAheadNeedsASnapshot(t *testing.T) {
	s := newStreamSite(t)
	if _, err := s.pool.Exec(context.Background(), `
		INSERT INTO domain_events (created_at, scopes, type, entity_id, row_version, payload)
		SELECT $1, ARRAY['user:mirjam'], 'test.Thing', gen_random_uuid(), 1, '\x01'::bytea FROM generate_series(1, $2::int)`,
		at, events.MaxReplay+2); err != nil {
		t.Fatal(err)
	}
	if err := s.relay.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, first := s.subscribe("mirjam", 1); first.SnapshotRequired == nil || len(first.Events) != 0 || first.Head != events.MaxReplay+2 {
		t.Fatalf("501 missed: %d events, snapshot %v, head %d", len(first.Events), first.SnapshotRequired, first.Head)
	}
	if _, _, first := s.subscribe("mirjam", 2); first.SnapshotRequired != nil || len(first.Events) != events.MaxReplay {
		t.Fatalf("exactly 500 missed: %d events, snapshot %v", len(first.Events), first.SnapshotRequired)
	}
	if _, _, first := s.subscribe("mirjam", 10_000); first.SnapshotRequired == nil {
		t.Fatalf("a client ahead of the server: %v", first)
	}
}
