package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const origin = "https://schule.example.ch"

// ticket asks for a WebSocket ticket with the given cookies and headers.
func (s *site) ticket(cookies []*http.Cookie, headers ...string) (int, string) {
	s.t.Helper()
	res := s.do("POST", "/auth/ws-ticket", "", cookies, headers...)
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, ""
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		s.t.Fatal("a ticket may be cached")
	}
	return res.StatusCode, decode[struct{ Ticket string }](s.t, res).Ticket
}

// serve puts the site's handler on a real loopback server, for socket handshakes.
func (s *site) serve() string {
	s.t.Helper()
	srv := httptest.NewServer(s.handler)
	s.t.Cleanup(func() {
		_ = s.rpc.Shutdown(context.Background())
		srv.Close()
	})
	return srv.URL + RPCPath
}

func TestTicket_onlyForASessionAndOnlyFromTheSameOrigin(t *testing.T) {
	s := newSite(t)
	cookies := s.signIn(seed.Mirjam)

	if code, _ := s.ticket(nil); code != http.StatusUnauthorized {
		t.Fatalf("without a session: %d", code)
	}
	for _, site := range []string{"cross-site", "same-site"} {
		if code, _ := s.ticket(cookies, "Sec-Fetch-Site", site); code != http.StatusForbidden {
			t.Fatalf("Sec-Fetch-Site %s: %d, want 403", site, code)
		}
	}
	if code, _ := s.ticket(cookies, "Origin", "https://evil.example"); code != http.StatusForbidden {
		t.Fatalf("a foreign Origin: %d, want 403", code)
	}
	if got := s.count(`SELECT count(*) FROM auth_ws_tickets`); got != 0 {
		t.Fatalf("%d tickets minted for refused requests", got)
	}
	code, ticket := s.ticket(cookies, "Sec-Fetch-Site", "same-origin")
	if code != http.StatusOK || len(ticket) != 43 {
		t.Fatalf("same origin: %d %q", code, ticket)
	}
	if got := s.count(`SELECT count(*) FROM auth_ws_tickets`); got != 1 {
		t.Fatalf("%d tickets stored, want 1", got)
	}
}

func TestSocket_upgradesOnceWithAFreshTicketFromTheOrigin(t *testing.T) {
	s := newSite(t)
	target := s.serve()
	cookies := s.signIn(seed.Mirjam)
	fresh := func() string {
		t.Helper()
		_, ticket := s.ticket(cookies)
		return ticket
	}
	offer := func(ticket string) []string { return []string{Subprotocol, TicketPrefix + ticket} }

	ticket := fresh()
	// Another page's origin: refused before the ticket is looked at, so it still works afterwards.
	if got := testfx.Handshake(t, target, "https://evil.example", offer(ticket)...); got.Status != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", got.Status)
	}
	// Without the constant subprotocol: refused before the ticket is looked at.
	if got := testfx.Handshake(t, target, origin, TicketPrefix+ticket); got.Status != http.StatusBadRequest {
		t.Fatalf("without %s: %d", Subprotocol, got.Status)
	}
	ok := testfx.Handshake(t, target, origin, offer(ticket)...)
	if ok.Status != http.StatusSwitchingProtocols || ok.Protocol != Subprotocol {
		t.Fatalf("a fresh ticket: %d, protocol %q", ok.Status, ok.Protocol)
	}
	ok.Close()

	// Used, expired, unknown, missing: 401 before the upgrade.
	stale := fresh()
	s.clock.Advance(auth.TicketTTL)
	for name, protocols := range map[string][]string{
		"used":    offer(ticket),
		"expired": offer(stale),
		"unknown": offer(strings.Repeat("A", 43)),
		"missing": {Subprotocol},
	} {
		if got := testfx.Handshake(t, target, origin, protocols...); got.Status != http.StatusUnauthorized {
			t.Errorf("%s ticket: %d, want 401", name, got.Status)
		}
	}
	stats := s.rpc.Stats()
	if stats.ConnectionsRejected != 1 || stats.AuthRejected != 4 || stats.ConnectionsAccepted != 1 {
		t.Fatalf("stats: %+v", stats)
	}
}

// Signing out closes the session's sockets with 1008; another person's socket stays open.
func TestSocket_signOutClosesTheSessionsSocketsWith1008(t *testing.T) {
	s := newSite(t)
	target := s.serve()
	mirjam, karin := s.signIn(seed.Mirjam), s.fullStaff(seed.Karin).cookies
	open := func(cookies []*http.Cookie) *testfx.Socket {
		t.Helper()
		_, ticket := s.ticket(cookies)
		socket := testfx.Handshake(t, target, origin, Subprotocol, TicketPrefix+ticket)
		if socket.Status != http.StatusSwitchingProtocols {
			t.Fatalf("handshake: %d", socket.Status)
		}
		return socket
	}
	mine, theirs := open(mirjam), open(karin)
	testfx.Eventually(t, "both sockets are served", func() bool { return s.rpc.Stats().ActiveConnections == 2 })

	if res := s.do("POST", "/auth/logout", "", mirjam); res.StatusCode != http.StatusNoContent {
		t.Fatalf("logout: %d", res.StatusCode)
	}
	if code := mine.CloseCode(t); code != PolicyViolation {
		t.Fatalf("close code %d, want 1008", code)
	}
	testfx.Eventually(t, "only Karin's socket is left", func() bool { return s.rpc.Stats().ActiveConnections == 1 })
	theirs.Close()
}

// Ending a session races its handshakes (slice 1A.3; go test -race): a socket either is refused
// (its ticket went with the session) or is admitted and then closed with 1008 by
// CloseConnectionsWhere, which also reaches a connection that was still being upgraded. No socket
// of the ended session stays open.
func TestSocket_endingASessionRacesItsHandshakes(t *testing.T) {
	s := newSite(t)
	target := s.serve()
	cookies := s.signIn(seed.Mirjam)
	const tabs = 4
	tickets := make([]string, tabs)
	for i := range tickets {
		_, tickets[i] = s.ticket(cookies)
	}
	sockets := make([]*testfx.Socket, tabs)
	var wg sync.WaitGroup
	for i, ticket := range tickets {
		wg.Go(func() { sockets[i] = testfx.Handshake(t, target, origin, Subprotocol, TicketPrefix+ticket) })
	}
	if res := s.do("POST", "/auth/logout", "", cookies); res.StatusCode != http.StatusNoContent {
		t.Fatalf("logout: %d", res.StatusCode)
	}
	wg.Wait()
	for i, socket := range sockets {
		switch socket.Status {
		case http.StatusUnauthorized:
		case http.StatusSwitchingProtocols:
			if code := socket.CloseCode(t); code != PolicyViolation {
				t.Errorf("socket %d: close code %d, want 1008", i, code)
			}
		default:
			t.Errorf("socket %d: handshake %d", i, socket.Status)
		}
		socket.Close()
	}
	testfx.Eventually(t, "no socket of the ended session is open", func() bool { return s.rpc.Stats().ActiveConnections == 0 })
	if n := s.count(`SELECT count(*) FROM auth_ws_tickets`); n != 0 {
		t.Fatalf("%d tickets left", n)
	}
}

func TestAuthorize_denyByDefault(t *testing.T) {
	const whoAmI = "/schulkern.core.v1.SessionService/WhoAmI"
	claims := &wsgrpc.TicketClaims{Subject: "u1", SessionID: "s1", Roles: []string{"GUARDIAN"}}
	ctx, err := decide(context.Background(), claims, whoAmI)
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := session.PrincipalFrom(ctx); !ok || p.UserID != "u1" || p.SessionID != "s1" || p.Roles != authz.RoleGuardian {
		t.Fatalf("principal: %+v", p)
	}
	for name, tc := range map[string]struct {
		raw    any
		method string
		want   codes.Code
	}{
		"no principal":        {nil, whoAmI, codes.Unauthenticated},
		"another principal":   {"someone", whoAmI, codes.Unauthenticated},
		"claims of nothing":   {&wsgrpc.TicketClaims{}, whoAmI, codes.Unauthenticated},
		"unknown roles":       {&wsgrpc.TicketClaims{Subject: "u1", SessionID: "s1", Roles: []string{"KING"}}, whoAmI, codes.PermissionDenied},
		"an RPC without rule": {claims, "/schulkern.core.v1.SessionService/Everything", codes.PermissionDenied},
	} {
		if _, err := decide(context.Background(), tc.raw, tc.method); status.Code(err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
	// Outside a socket there is no principal at all.
	if _, err := authorize(context.Background(), whoAmI); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("authorize without a socket: %v", err)
	}
}

// One session opens at most MaxSocketsPerSession sockets: the 7th handshake is refused at redeem
// (its ticket was issued while there was room), and no further ticket is issued until a socket
// closes. A session gets at most TicketLimit tickets a minute.
func TestSocket_theSeventhSocketOfOneSessionIsRefused(t *testing.T) {
	s := newSite(t)
	target := s.serve()
	cookies := s.signIn(seed.Mirjam)
	var tickets []string
	for range MaxSocketsPerSession + 1 {
		code, ticket := s.ticket(cookies)
		if code != http.StatusOK {
			t.Fatalf("ticket: %d", code)
		}
		tickets = append(tickets, ticket)
	}
	var open []*testfx.Socket
	for _, ticket := range tickets[:MaxSocketsPerSession] {
		socket := testfx.Handshake(t, target, origin, Subprotocol, TicketPrefix+ticket)
		if socket.Status != http.StatusSwitchingProtocols {
			t.Fatalf("socket %d: %d", len(open)+1, socket.Status)
		}
		open = append(open, socket)
	}
	if got := testfx.Handshake(t, target, origin, Subprotocol, TicketPrefix+tickets[MaxSocketsPerSession]); got.Status != http.StatusUnauthorized {
		t.Fatalf("the 7th socket: %d, want 401", got.Status)
	}
	res := s.do("POST", "/auth/ws-ticket", "", cookies)
	if res.StatusCode != http.StatusTooManyRequests || decode[problem](t, res).Error != "too_many_sockets" {
		t.Fatalf("a ticket with 6 open sockets: %d", res.StatusCode)
	}
	// Another person's session is not affected.
	if code, _ := s.ticket(s.fullStaff(seed.Karin).cookies); code != http.StatusOK {
		t.Fatalf("another session's ticket: %d", code)
	}
	// A closed socket frees its place.
	open[0].Close()
	sk := socketsOf(s.rpc)
	testfx.Eventually(t, "the closed socket gave its place back", func() bool { return !sk.full("") && !s.sessionFull(sk, cookies) })
	if code, _ := s.ticket(cookies); code != http.StatusOK {
		t.Fatalf("a ticket after a socket closed: %d", code)
	}
	for _, socket := range open[1:] {
		socket.Close()
	}

	// Tickets per minute: the session has used 9 of 30.
	for i := range TicketLimit - 9 {
		if code, _ := s.ticket(cookies); code != http.StatusOK {
			t.Fatalf("ticket %d: %d", 10+i, code)
		}
	}
	if res := s.do("POST", "/auth/ws-ticket", "", cookies); res.StatusCode != http.StatusTooManyRequests || decode[problem](t, res).Error != "limited" {
		t.Fatalf("the 31st ticket in a minute: %d", res.StatusCode)
	}
	s.clock.Advance(TicketWindow)
	if code, _ := s.ticket(cookies); code != http.StatusOK {
		t.Fatalf("a ticket a minute later: %d", code)
	}
}

// sessionFull reports whether the session of the cookies has no room for another socket.
func (s *site) sessionFull(sk *sockets, cookies []*http.Cookie) bool {
	s.t.Helper()
	id, err := s.sessions.Authenticate(context.Background(), cookieValueOf(cookies, SessionCookie))
	if err != nil {
		s.t.Fatal(err)
	}
	return sk.full(id.SessionID)
}

func cookieValueOf(cookies []*http.Cookie, name string) string {
	if c := cookieNamed(cookies, name); c != nil {
		return c.Value
	}
	return ""
}
