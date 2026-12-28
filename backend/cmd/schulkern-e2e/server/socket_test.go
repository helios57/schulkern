//go:build e2e

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The socket steps of UJ-01 (slice K3), on the test build with its own clone: a person signs in
// for real (sign-in link from Mailpit), fetches a WebSocket ticket and upgrades the way the
// browser does, with forged headers where the step asks for them.

func (h *harness) stats() stats {
	h.t.Helper()
	code, body := h.call("GET", "/stats", "")
	var s stats
	if code != http.StatusOK || json.Unmarshal([]byte(body), &s) != nil {
		h.t.Fatalf("/stats: %d %s", code, body)
	}
	return s
}

// tickets counts the tickets stored in the server's clone.
func (h *harness) tickets() int {
	h.t.Helper()
	admin, err := testfx.AdminConfig()
	if err != nil {
		h.t.Fatal(err)
	}
	cfg := admin.Copy()
	cfg.Database = h.ready.Database
	conn, err := pgx.ConnectConfig(context.Background(), cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	defer conn.Close(context.Background())
	var n int
	if err := conn.QueryRow(context.Background(), `SELECT count(*) FROM auth_ws_tickets`).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

// @UJ-01.E2
func TestSocket_aUsedOrOldTicketIsRefusedBeforeTheUpgrade(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	cookies := h.signIn(seed.Mirjam)
	origin := h.ready.URL

	_, ticket := h.ticket(cookies)
	first := h.upgrade(origin, ticket)
	if first.Status != http.StatusSwitchingProtocols || first.Protocol != "nggorpc.v1" {
		t.Fatalf("the fresh ticket: %d, protocol %q", first.Status, first.Protocol)
	}
	first.Close()

	// Replayed after its use: 401 before the upgrade, counted in AuthRejected.
	before := h.stats().AuthRejected
	if replay := h.upgrade(origin, ticket); replay.Status != http.StatusUnauthorized {
		t.Fatalf("the used ticket: %d, want 401", replay.Status)
	}
	if got := h.stats().AuthRejected; got != before+1 {
		t.Fatalf("AuthRejected %d → %d, want +1", before, got)
	}

	// Older than 30 s on the server's clock: 401, AuthRejected +1.
	_, old := h.ticket(cookies)
	if code, body := h.call("POST", "/clock", `{"advance":"31s"}`); code != http.StatusOK {
		t.Fatalf("/clock: %d %s", code, body)
	}
	if late := h.upgrade(origin, old); late.Status != http.StatusUnauthorized {
		t.Fatalf("the 31 s old ticket: %d, want 401", late.Status)
	}
	if got := h.stats().AuthRejected; got != before+2 {
		t.Fatalf("AuthRejected %d → %d, want +2", before, got)
	}
}

// @UJ-01.E3
func TestSocket_aForeignOriginIsRefusedBeforeTheTicketIsChecked(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	cookies := h.signIn(seed.Mirjam)
	_, ticket := h.ticket(cookies)

	before := h.stats()
	if evil := h.upgrade("https://evil.example", ticket); evil.Status != http.StatusForbidden {
		t.Fatalf("Origin https://evil.example: %d, want 403", evil.Status)
	}
	after := h.stats()
	if after.ConnectionsRejected != before.ConnectionsRejected+1 {
		t.Fatalf("ConnectionsRejected %d → %d, want +1", before.ConnectionsRejected, after.ConnectionsRejected)
	}
	// The ticket was not looked at: nothing counted as an authentication failure, and it still
	// opens a socket from the app's own origin.
	if after.AuthRejected != before.AuthRejected {
		t.Fatalf("AuthRejected %d → %d; the ticket must not be checked", before.AuthRejected, after.AuthRejected)
	}
	if own := h.upgrade(h.ready.URL, ticket); own.Status != http.StatusSwitchingProtocols {
		t.Fatalf("the same ticket from the app's origin: %d, want 101", own.Status)
	}
}

// @UJ-01.E4
func TestTicket_aCrossSiteOrSameSiteRequestGets403AndNoTicket(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	cookies := h.signIn(seed.Mirjam)

	for _, site := range []string{"cross-site", "same-site"} {
		if code, ticket := h.ticket(cookies, "Sec-Fetch-Site", site); code != http.StatusForbidden || ticket != "" {
			t.Fatalf("Sec-Fetch-Site: %s: %d %q, want 403 and no ticket", site, code, ticket)
		}
	}
	if n := h.tickets(); n != 0 {
		t.Fatalf("%d tickets minted for refused requests", n)
	}
	// The same request from the app itself gets its ticket.
	if code, ticket := h.ticket(cookies, "Sec-Fetch-Site", "same-origin"); code != http.StatusOK || len(ticket) != 43 {
		t.Fatalf("Sec-Fetch-Site: same-origin: %d %q", code, ticket)
	}
	if n := h.tickets(); n != 1 {
		t.Fatalf("%d tickets stored, want 1", n)
	}
}
