package auth_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// identity signs a person in and returns the identity of the new session, as the ticket endpoint
// reads it from the session cookie.
func (f *fixture) identity(t *testing.T, p seed.Person) (auth.Identity, auth.Tokens) {
	t.Helper()
	tokens := f.signIn(t, p)
	id, err := f.svc.Authenticate(context.Background(), tokens.Session)
	if err != nil {
		t.Fatal(err)
	}
	return id, tokens
}

func TestSession_identityCarriesTheSessionID(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	confirmed, tokens, err := f.svc.ConfirmLink(ctx, f.link(t, seed.Mirjam))
	if err != nil {
		t.Fatal(err)
	}
	if len(confirmed.SessionID) != 36 {
		t.Fatalf("ConfirmLink: session ID %q", confirmed.SessionID)
	}
	authenticated, err := f.svc.Authenticate(ctx, tokens.Session)
	if err != nil || authenticated.SessionID != confirmed.SessionID {
		t.Fatalf("Authenticate: %q, %v; want %q", authenticated.SessionID, err, confirmed.SessionID)
	}
	refreshed, _, err := f.svc.Refresh(ctx, tokens.Refresh)
	if err != nil || refreshed.SessionID != confirmed.SessionID {
		t.Fatalf("Refresh: %q, %v", refreshed.SessionID, err)
	}
	byID, err := f.svc.SessionIdentity(ctx, confirmed.SessionID)
	if err != nil || byID.Email != seed.Mirjam.Email || byID.SessionID != confirmed.SessionID {
		t.Fatalf("SessionIdentity: %+v, %v", byID, err)
	}
	if err := f.svc.SignOut(ctx, tokens.Session, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SessionIdentity(ctx, confirmed.SessionID); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("SessionIdentity after sign-out: %v", err)
	}
}

func TestTickets_workOnceAndAreStoredHashed(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id, _ := f.identity(t, seed.Mirjam)

	ticket, err := f.svc.IssueTicket(ctx, id)
	if err != nil || len(ticket) != 43 {
		t.Fatalf("IssueTicket = %q, %v", ticket, err)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_ws_tickets WHERE ticket_hash = $1 AND session_id = $2::uuid AND roles = 1`, sha(ticket), id.SessionID); got != 1 {
		t.Fatal("the ticket is not stored as its hash with its session and roles")
	}
	var raw []byte
	if err := f.pool.QueryRow(ctx, `SELECT ticket_hash FROM auth_ws_tickets`).Scan(&raw); err != nil || bytes.Contains(raw, []byte(ticket)) {
		t.Fatal("the ticket itself is stored")
	}

	claims, err := f.svc.Tickets().Redeem(ctx, ticket)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != id.UserID || claims.SessionID != id.SessionID || !slices.Equal(claims.Roles, []string{"GUARDIAN"}) ||
		!claims.ExpiresAt.Equal(f.clock.Now().Add(auth.TicketTTL)) {
		t.Fatalf("claims: %+v", claims)
	}
	if _, err := f.svc.Tickets().Redeem(ctx, ticket); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
		t.Fatalf("a second redemption: %v", err)
	}
	for _, bad := range []string{"", "x", strings.Repeat("A", 43)} {
		if _, err := f.svc.Tickets().Redeem(ctx, bad); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
			t.Errorf("Redeem(%q) = %v", bad, err)
		}
	}
}

func TestTickets_liveThirtySeconds(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id, _ := f.identity(t, seed.Mirjam)
	store := f.svc.Tickets()

	fresh, _ := f.svc.IssueTicket(ctx, id)
	f.clock.Advance(29 * time.Second)
	if _, err := store.Redeem(ctx, fresh); err != nil {
		t.Fatalf("after 29 s: %v", err)
	}
	old, _ := f.svc.IssueTicket(ctx, id)
	f.clock.Advance(auth.TicketTTL)
	if _, err := store.Redeem(ctx, old); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
		t.Fatalf("after 30 s: %v", err)
	}
	// A longer life is not granted; the expired tickets are swept at the next issue.
	long, err := store.Issue(ctx, wsgrpc.TicketClaims{SessionID: id.SessionID, Roles: []string{"GUARDIAN"}}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	stale, _ := f.svc.IssueTicket(ctx, id)
	f.clock.Advance(auth.TicketTTL)
	if _, err := f.svc.IssueTicket(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_ws_tickets`); got != 1 {
		t.Fatalf("%d tickets stored; the expired ones must be gone", got)
	}
	for _, ticket := range []string{long, stale} {
		if _, err := store.Redeem(ctx, ticket); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
			t.Fatalf("a ticket asked for an hour, after 30 s: %v", err)
		}
	}
}

func TestTickets_endWithTheSessionAndTheAccount(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var ended []string
	f.svc.OnSessionEnd(func(id string) { ended = append(ended, id) })
	mirjam, tokens := f.identity(t, seed.Mirjam)
	karin := f.fullStaff(t, seed.Karin).id

	mine, _ := f.svc.IssueTicket(ctx, mirjam)
	theirs, _ := f.svc.IssueTicket(ctx, karin)
	if err := f.svc.SignOut(ctx, tokens.Session, ""); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ended, []string{mirjam.SessionID}) {
		t.Fatalf("OnSessionEnd saw %v, want the signed-out session", ended)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_ws_tickets WHERE session_id = $1::uuid`, mirjam.SessionID); got != 0 {
		t.Fatal("the tickets of a signed-out session are kept")
	}
	if _, err := f.svc.Tickets().Redeem(ctx, mine); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
		t.Fatalf("a ticket of a signed-out session: %v", err)
	}

	// An account locked after the ticket was issued gets no socket.
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE email = $1`, seed.Karin.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Tickets().Redeem(ctx, theirs); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
		t.Fatalf("a ticket of a locked account: %v", err)
	}

	// No session, no roles, unknown roles: nothing is issued.
	for name, claims := range map[string]wsgrpc.TicketClaims{
		"no session":    {Roles: []string{"GUARDIAN"}},
		"no roles":      {SessionID: karin.SessionID},
		"unknown roles": {SessionID: karin.SessionID, Roles: []string{"KING"}},
	} {
		if _, err := f.svc.Tickets().Issue(ctx, claims, 0); err == nil {
			t.Errorf("Issue with %s must fail", name)
		}
	}
}

// Of many redemptions of one ticket at the same time exactly one succeeds (DELETE … RETURNING).
func TestTickets_concurrentRedemptionsSucceedOnce(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id, _ := f.identity(t, seed.Mirjam)
	ticket, err := f.svc.IssueTicket(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won, lost := 0, 0
	for range 12 {
		wg.Go(func() {
			_, err := f.svc.Tickets().Redeem(ctx, ticket)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				won++
			case errors.Is(err, wsgrpc.ErrTicketInvalid):
				lost++
			default:
				t.Errorf("Redeem: %v", err)
			}
		})
	}
	wg.Wait()
	if won != 1 || lost != 11 {
		t.Fatalf("%d redemptions succeeded and %d failed; want 1 and 11", won, lost)
	}
}

// A database that fails is an error of its own, never "invalid ticket" or "no session".
func TestTickets_databaseErrorsAreNotRefusals(t *testing.T) {
	f := setup(t)
	id, _ := f.identity(t, seed.Mirjam)
	ticket, _ := f.svc.IssueTicket(context.Background(), id)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.svc.IssueTicket(ctx, id); err == nil {
		t.Error("IssueTicket must fail")
	}
	if _, err := f.svc.Tickets().Redeem(ctx, ticket); err == nil || errors.Is(err, wsgrpc.ErrTicketInvalid) {
		t.Errorf("Redeem = %v", err)
	}
	if _, err := f.svc.SessionIdentity(ctx, id.SessionID); err == nil || errors.Is(err, auth.ErrNoSession) {
		t.Errorf("SessionIdentity = %v", err)
	}
}

// A ticket issued while ActivateTOTP runs must not survive it: once the account has a second factor,
// its other sessions need the code, so they hold no ticket and none can be redeemed. Issue and the
// activation race over 20 rounds; afterwards no session that is not full holds or opens
// a socket.
func TestTickets_noTicketSurvivesTheActivationOfASecondFactor(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	p := seed.Mirjam
	for round := 0; round < 20; round++ {
		other, _ := f.signInOn(t, p, iPadUA)
		mine, _ := f.signInOn(t, p, chromeUA)
		setup, err := f.svc.BeginTOTP(ctx, mine, "")
		if err != nil {
			t.Fatal(err)
		}
		code := f.code(t, setup.Secret)
		// A ticket of the other session that has expired but is still stored: the sweep of Issue and the
		// deletion of the activation both want it (they must not deadlock, 40P01).
		if _, err := f.svc.IssueTicket(ctx, other); err != nil {
			t.Fatal(err)
		}
		f.clock.Advance(auth.TicketTTL + time.Second)
		start := make(chan struct{})
		stop := make(chan struct{})
		var issued []string
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for {
				ticket, err := f.svc.Tickets().Issue(ctx, wsgrpc.TicketClaims{Subject: other.UserID, SessionID: other.SessionID, Roles: other.Roles.Names()}, 0)
				if err == nil {
					issued = append(issued, ticket)
				} else if !errors.Is(err, auth.ErrSecondFactorRequired) {
					t.Errorf("Issue: %v", err)
					return
				}
				select {
				case <-stop:
					return
				default:
				}
			}
		}()
		close(start)
		if _, err := f.svc.ActivateTOTP(ctx, mine, code, ""); err != nil {
			t.Fatal(err)
		}
		// After the commit one more Issue is refused outright, then the spinner stops.
		if _, err := f.svc.Tickets().Issue(ctx, wsgrpc.TicketClaims{Subject: other.UserID, SessionID: other.SessionID, Roles: other.Roles.Names()}, 0); !errors.Is(err, auth.ErrSecondFactorRequired) {
			t.Fatalf("%s: a ticket for a session that needs its code: %v", p.Persona, err)
		}
		close(stop)
		wg.Wait()
		if n := f.count(t, `SELECT count(*) FROM auth_ws_tickets WHERE session_id = $1::uuid`, other.SessionID); n != 0 {
			t.Fatalf("%s: %d tickets of a session that needs its second factor", p.Persona, n)
		}
		for _, ticket := range issued {
			if _, err := f.svc.Tickets().Redeem(ctx, ticket); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
				t.Fatalf("%s: a ticket issued during the activation opened a socket: %v", p.Persona, err)
			}
		}
		// The next round starts without a second factor and without the notice job of this one.
		if _, err := f.runner.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{`DELETE FROM auth_totp`, `DELETE FROM auth_recovery_codes`, `DELETE FROM auth_sessions`} {
			if _, err := f.pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A ticket of a session that needs its second factor opens no socket, even when the factor appeared
// without the activation that deletes tickets (a row written directly): Redeem judges the state too.
func TestTickets_redeemRefusesASessionThatNeedsItsSecondFactor(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id, _ := f.identity(t, seed.Mirjam)
	ticket, err := f.svc.IssueTicket(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, $2, $3, $3)`,
		id.UserID, []byte{0}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_ws_tickets WHERE session_id = $1::uuid`, id.SessionID); n != 1 {
		t.Fatalf("%d tickets, want the one issued", n)
	}
	if _, err := f.svc.Tickets().Redeem(ctx, ticket); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
		t.Fatalf("a ticket of a session that now needs its code: %v", err)
	}
	// Issue says the session is gone when it is, and that it needs its code when it does.
	if _, err := f.svc.IssueTicket(ctx, id); !errors.Is(err, auth.ErrSecondFactorRequired) {
		t.Fatalf("IssueTicket: %v", err)
	}
	if _, err := f.svc.Tickets().Issue(ctx, wsgrpc.TicketClaims{SessionID: id.SessionID, Roles: []string{"GUARDIAN"}}, 0); !errors.Is(err, auth.ErrSecondFactorRequired) {
		t.Fatalf("Issue for a session that needs its code: %v", err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, id.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Tickets().Issue(ctx, wsgrpc.TicketClaims{SessionID: id.SessionID, Roles: []string{"GUARDIAN"}}, 0); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Issue for a locked account: %v", err)
	}
	f.clock.Advance(auth.RefreshTTL + time.Minute)
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, id.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Tickets().Issue(ctx, wsgrpc.TicketClaims{SessionID: id.SessionID, Roles: []string{"GUARDIAN"}}, 0); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("Issue for an expired session: %v", err)
	}
}
