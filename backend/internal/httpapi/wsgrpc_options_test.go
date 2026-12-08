package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
)

// Risk check of PLAN §8 (slice K1): every wsgrpc/v2 option, type and method
// that AGENTS.md §5 names exists under that name, with the documented values,
// before slice K3 builds on it. If NgGoRPC renames one, this file stops
// compiling.
//
// The ticket store here is wsgrpc's own in-memory one; the installation uses
// the PostgreSQL store of internal/core/auth (tickets.go) behind the same
// interface, with the same options (NewRPCServer, rpc.go).
func TestWsgrpcV2_optionsOfAgentsSection5Exist(t *testing.T) {
	var store wsgrpc.TicketStore = wsgrpc.NewMemoryTicketStore()

	// The two methods of the TicketStore contract.
	ticket, err := store.Issue(context.Background(), wsgrpc.TicketClaims{
		Subject:   "user",
		SessionID: "session",
		Roles:     []string{"teacher"},
	}, 30*time.Second)
	if err != nil || ticket == "" {
		t.Fatalf("Issue: %q, %v", ticket, err)
	}
	if claims, err := store.Redeem(context.Background(), ticket); err != nil || claims.SessionID != "session" {
		t.Fatalf("Redeem: %+v, %v", claims, err)
	}
	if _, err := store.Redeem(context.Background(), ticket); err == nil {
		t.Fatal("a ticket was redeemed twice")
	}

	srv := wsgrpc.NewServer(wsgrpc.ServerOption{
		AllowedOrigins:       []string{"https://schule.example.ch"},
		Subprotocols:         []string{"nggorpc.v1"},
		Authenticate:         wsgrpc.TicketAuthenticator(store, "nggorpc.ticket."),
		MaxSendQueueBytes:    512 << 10,
		MaxRecvQueueBytes:    512 << 10,
		MaxPayloadSize:       256 << 10,
		MaxConcurrentStreams: 8,
		StreamWindowBytes:    64 << 10,
		WriteTimeout:         30 * time.Second,
		SlowConsumerPolicy:   wsgrpc.SlowConsumerResetStream,
		EnableCompression:    false,
		IdleTimeout:          5 * time.Minute,
	})

	// On the shared mux, next to the plain HTTP routes.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", srv.HandleWebSocket)
	httpSrv := httptest.NewServer(mux)

	// An upgrade without a ticket is refused before any stream exists.
	res, err := http.Get(httpSrv.URL + "/ws")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode < 400 {
		t.Fatalf("GET /ws without upgrade or ticket: %d", res.StatusCode)
	}

	// Logout or role change: close the connections of one session with 1008.
	closed := srv.CloseConnectionsWhere(func(info wsgrpc.ConnectionInfo) bool {
		claims, ok := info.Principal.(*wsgrpc.TicketClaims)
		return ok && claims.SessionID == "session"
	}, 1008, "session ended")
	if closed != 0 {
		t.Fatalf("closed %d connections; none is open", closed)
	}

	// The leak check of AGENTS.md §6.6 reads these.
	stats := srv.Stats()
	if stats.ActiveConnections != 0 || stats.ActiveStreams != 0 {
		t.Fatalf("stats: %+v", stats)
	}

	// Shutdown calls both.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("wsgrpc Shutdown: %v", err)
	}
	httpSrv.Close()
}
