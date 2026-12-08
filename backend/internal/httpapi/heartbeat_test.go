package httpapi

import (
	"testing"
	"testing/synctest"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"

	"github.com/helios57/schulkern/backend/internal/core/events"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The event stream under the transport's real options (NewRPCServer: IdleTimeout 5 min, checked
// every minute, keep-alive PINGs every 30 s), in a synctest bubble where those minutes pass at once
// (REQ-TECH-RPC-002, REALTIME-AND-TRANSPORT §2.6). No database: a fresh stream needs none.

const subscribe = "/schulkern.events.v1.EventService/Subscribe"

func eventServer(heartbeat time.Duration) (*wsgrpc.Server, *events.Hub) {
	srv := NewRPCServer(nil, nil, nil)
	hub := events.NewHub()
	svc := events.NewService(nil, hub)
	svc.Heartbeat = heartbeat
	eventsv1.RegisterEventServiceServer(srv, svc)
	return srv, hub
}

var nora = &wsgrpc.TicketClaims{Subject: "0190a000-0000-7000-8000-000000000003", SessionID: "s-1", Roles: []string{"STUDENT_OS"}}

// The stream that carries a live list stays open while nothing happens.
func TestEventStream_aQuietStreamOutlivesTheIdleTimeoutWithItsHeartbeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, hub := eventServer(events.Heartbeat)
		rpc, closeConn := testfx.ServePipe(t, srv, nora)
		stream := rpc.Open(subscribe, &eventsv1.SubscribeRequest{})
		start := time.Now()

		var batch eventsv1.SubscribeResponse
		if r, ok := rpc.Recv(stream, &batch); !ok {
			t.Fatalf("no first batch: %+v", r)
		}
		// Ten minutes without an event, twice the idle timeout: one empty batch a minute, and the stream stays.
		for i := 1; i <= 10; i++ {
			batch.Reset()
			if r, ok := rpc.Recv(stream, &batch); !ok {
				t.Fatalf("the quiet stream ended after %v: %+v", time.Since(start), r)
			}
			if len(batch.Events) != 0 || time.Since(start) != time.Duration(i)*time.Minute {
				t.Fatalf("heartbeat %d: %d events after %v, want none after %d min", i, len(batch.Events), time.Since(start), i)
			}
		}
		// Still live: an event of Nora's scope arrives, one of someone else's does not.
		hub.Publish([]events.Event{
			{Seq: 1, Scopes: []string{"user:someone-else"}, Type: "t", EntityID: "e1", RowVersion: 1},
			{Seq: 2, Scopes: []string{events.UserScope(nora.Subject)}, Type: "t", EntityID: "e2", RowVersion: 1},
		})
		batch.Reset()
		if _, ok := rpc.Recv(stream, &batch); !ok || len(batch.Events) != 1 || batch.Events[0].EntityId != "e2" || batch.Head != 2 {
			t.Fatalf("after ten quiet minutes: %v", &batch)
		}
		closeConn()
		synctest.Wait()
		if n := hub.Count(); n != 0 {
			t.Fatalf("%d subscribers after the connection closed", n)
		}
	})
}

// The control: without the heartbeat the same transport ends the quiet stream, so the test above
// measures the heartbeat and not a transport that never times out.
func TestEventStream_withoutAHeartbeatTheIdleTimeoutEndsTheStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, hub := eventServer(time.Hour)
		rpc, _ := testfx.ServePipe(t, srv, nora)
		stream := rpc.Open(subscribe, &eventsv1.SubscribeRequest{})
		start := time.Now()
		var batch eventsv1.SubscribeResponse
		if _, ok := rpc.Recv(stream, &batch); !ok {
			t.Fatal("no first batch")
		}
		r, ok := rpc.Recv(stream, &batch)
		if ok || !r.Done {
			t.Fatalf("the quiet stream sent %v", &batch)
		}
		if waited := time.Since(start); waited <= 5*time.Minute || waited > 6*time.Minute {
			t.Fatalf("ended after %v, want between 5 and 6 min (idle timeout, checked every minute)", waited)
		}
		synctest.Wait()
		if n := hub.Count(); n != 0 {
			t.Fatalf("%d subscribers after the stream ended", n)
		}
	})
}
