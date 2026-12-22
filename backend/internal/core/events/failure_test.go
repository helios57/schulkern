package events_test

import (
	"context"
	"strings"
	"testing"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/events"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// downPool is a pool on the test's database that is already closed: a database that is down.
func downPool(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	down, err := pgxpool.NewWithConfig(context.Background(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	down.Close()
	return down
}

// An event without scopes, type or entity is refused before it is written; one the database
// refuses (an entity that is no UUID) fails the change's transaction with the event's type named.
func TestAppend_refusesIncompleteEventsAndReportsTheDatabase(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	ok := events.New{Scopes: []string{"school"}, Type: "test.Thing", EntityID: uuidN(1), RowVersion: 1}
	for name, e := range map[string]events.New{
		"no scopes": {Type: ok.Type, EntityID: ok.EntityID},
		"no type":   {Scopes: ok.Scopes, EntityID: ok.EntityID},
		"no entity": {Scopes: ok.Scopes, Type: ok.Type},
	} {
		if err := events.Append(ctx, pool, at, e); err == nil || !strings.Contains(err.Error(), "needs scopes, a type and an entity") {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := ok
	bad.EntityID = "kein-uuid"
	if err := events.Append(ctx, pool, at, bad); err == nil || !strings.Contains(err.Error(), "appending test.Thing") {
		t.Fatalf("an entity that is no UUID: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM domain_events`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d events written (%v)", n, err)
	}
	// An empty payload is stored as empty bytes, not NULL.
	if err := events.Append(ctx, pool, at, ok); err != nil {
		t.Fatal(err)
	}
	var empty bool
	if err := pool.QueryRow(ctx, `SELECT payload = '' FROM domain_events`).Scan(&empty); err != nil || !empty {
		t.Fatalf("the payload of an event without one: empty %v (%v)", empty, err)
	}
}

// A relay that starts on a database whose cursor is already at 7 (an installation restarted)
// continues from there: a fresh subscriber's head is 7 before anything new is published. An empty
// batch publishes nothing and moves no head.
func TestRelay_startsAtTheStoredCursor(t *testing.T) {
	pool := testfx.NewPool(t)
	if _, err := pool.Exec(context.Background(), `UPDATE outbox_cursor SET last_seq = 7`); err != nil {
		t.Fatal(err)
	}
	hub := events.NewHub()
	r := startRelay(t, pool, hub)
	if !r.Leading() || hub.Head() != 7 {
		t.Fatalf("leading %v, head %d, want 7", r.Leading(), hub.Head())
	}
	hub.Publish(nil)
	if hub.Head() != 7 {
		t.Fatalf("an empty batch moved the head to %d", hub.Head())
	}
	appendEvent(t, pool, "school", uuidN(1), at)
	if err := r.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if hub.Head() != 8 {
		t.Fatalf("head after one event: %d, want 8", hub.Head())
	}
}

// When the stamping pool's database is down, Drain reports it instead of pretending that nothing
// was left.
func TestRelay_drainReportsADatabaseThatIsDown(t *testing.T) {
	pool := testfx.NewPool(t)
	stamping, err := pgxpool.NewWithConfig(context.Background(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	r := startRelay(t, stamping, events.NewHub())
	if !r.Leading() {
		t.Fatal("the relay does not lead")
	}
	stamping.Close()
	if err := r.Drain(context.Background()); err == nil || !strings.Contains(err.Error(), "events: stamping") {
		t.Fatalf("Drain on a closed pool: %v", err)
	}
}

// A client that resumes while the database is down gets UNAVAILABLE and resumes later; it is never
// told that it missed nothing.
func TestSubscribe_replayOnADatabaseThatIsDownIsUnavailable(t *testing.T) {
	s := newStreamSite(t)
	s.publish("user:mirjam", 2)
	srv := httpapi.NewRPCServer(nil, nil, nil)
	eventsv1.RegisterEventServiceServer(srv, events.NewService(downPool(t, s.pool), s.relayHub))
	rpc, _ := testfx.ServePipe(t, srv, &wsgrpc.TicketClaims{Subject: "mirjam", SessionID: "s-mirjam", Roles: []string{"GUARDIAN"}})
	stream := rpc.Open(subscribe, &eventsv1.SubscribeRequest{LastSeenPubSeq: 1})
	if r, ok := rpc.Recv(stream, &eventsv1.SubscribeResponse{}); ok || r.Code != 14 || r.Message != "replay failed" {
		t.Fatalf("replay on a closed pool: %+v", r)
	}
}

// A quiet stream gets an empty batch with its head every Heartbeat, so the transport never ends it
// for being idle (REALTIME-AND-TRANSPORT §2.6).
func TestSubscribe_aQuietStreamGetsHeartbeats(t *testing.T) {
	s := newStreamSite(t)
	s.publish("user:mirjam", 1)
	srv := httpapi.NewRPCServer(nil, nil, nil)
	alive := make(chan session.Principal, 1)
	svc := events.NewService(s.pool, s.relayHub).WithAlive(func(_ context.Context, p session.Principal) {
		select {
		case alive <- p:
		default:
		}
	})
	svc.Heartbeat = time.Millisecond
	eventsv1.RegisterEventServiceServer(srv, svc)
	rpc, _ := testfx.ServePipe(t, srv, &wsgrpc.TicketClaims{Subject: "mirjam", SessionID: "s-mirjam", Roles: []string{"GUARDIAN"}})
	stream := rpc.Open(subscribe, &eventsv1.SubscribeRequest{})
	for i := range 3 {
		beat := &eventsv1.SubscribeResponse{}
		if r, ok := rpc.Recv(stream, beat); !ok || beat.Head != 1 || len(beat.Events) != 0 || beat.SnapshotRequired != nil {
			t.Fatalf("message %d: %+v %v", i, r, beat)
		}
	}
	// Each beat tells who still has a stream: a paired device is in use, an idle session can end.
	if p := <-alive; p.SessionID != "s-mirjam" {
		t.Errorf("alive: %+v", p)
	}
}
