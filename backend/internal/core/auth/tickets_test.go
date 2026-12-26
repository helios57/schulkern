package auth_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/passwords"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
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
	t.Parallel() // the two long races of this package, beside each other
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

// EndAllSessions from a session that holds a ticket against the activation of a second factor, which
// deletes that ticket and then marks its own session: both take the account's row first, so neither
// waits on the other's session or ticket rows in the opposite order (40P01). Either order is fine for
// the outcome: the sign-out commits, or it asks for the code the activation just made necessary.
func TestTickets_endAllSessionsAndTheActivationDoNotDeadlock(t *testing.T) {
	t.Parallel() // the two long races of this package, beside each other
	f := setup(t)
	ctx := context.Background()
	p := seed.Mirjam
	for round := 0; round < 20; round++ {
		mine, _ := f.signInOn(t, p, chromeUA)
		caller, _ := f.signInOn(t, p, iPadUA)
		if _, err := f.svc.IssueTicket(ctx, caller); err != nil {
			t.Fatal(err)
		}
		setup, err := f.svc.BeginTOTP(ctx, mine, "")
		if err != nil {
			t.Fatal(err)
		}
		code := f.code(t, setup.Secret)
		start := make(chan struct{})
		var wg sync.WaitGroup
		var activateErr, endErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, activateErr = f.svc.ActivateTOTP(ctx, mine, code, "")
		}()
		go func() {
			defer wg.Done()
			<-start
			endErr = f.svc.EndAllSessions(ctx, caller.UserID, caller.SessionID, fmt.Sprintf("00000000-0000-7000-8000-%012d", round))
		}()
		close(start)
		wg.Wait()
		if activateErr != nil && !errors.Is(activateErr, auth.ErrNoSession) {
			t.Fatalf("round %d: ActivateTOTP: %v", round, activateErr)
		}
		if endErr != nil && !errors.Is(endErr, auth.ErrStepUpRequired) {
			t.Fatalf("round %d: EndAllSessions: %v", round, endErr)
		}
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

// A ticket written as its session is deleted: the answer is "no session" (or the ticket), never the
// second factor's 403 and never a foreign-key error.
func TestTickets_issueAsTheSessionEndsAnswersNoSession(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for round := 0; round < 20; round++ {
		id, _ := f.signInOn(t, seed.Mirjam, chromeUA)
		start := make(chan struct{})
		stop := make(chan struct{})
		var wg sync.WaitGroup
		var bad []error
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for {
				_, err := f.svc.Tickets().Issue(ctx, wsgrpc.TicketClaims{SessionID: id.SessionID, Roles: []string{"GUARDIAN"}}, 0)
				if err != nil && !errors.Is(err, auth.ErrNoSession) {
					bad = append(bad, err)
				}
				if errors.Is(err, auth.ErrNoSession) {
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
		if _, err := f.pool.Exec(ctx, `DELETE FROM auth_sessions WHERE session_id = $1::uuid`, id.SessionID); err != nil {
			t.Fatal(err)
		}
		close(stop)
		wg.Wait()
		if len(bad) != 0 {
			t.Fatalf("round %d: %v", round, bad)
		}
		if _, err := f.svc.Tickets().Issue(ctx, wsgrpc.TicketClaims{SessionID: id.SessionID, Roles: []string{"GUARDIAN"}}, 0); !errors.Is(err, auth.ErrNoSession) {
			t.Fatalf("round %d: Issue after the deletion: %v", round, err)
		}
	}
}

// Every command that ends sessions takes the account's row before any session or ticket row (the
// order of Tickets.Issue and the activation of a second factor), so none can wait on a row the other
// holds while it holds one the other wants. Proved without a race: while the account's row is held,
// the command waits at it and has locked no session yet.
func TestSessions_endingCommandsLockTheAccountFirst(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for name, run := range map[string]func(caller, other auth.Identity) error{
		"EndSession": func(caller, other auth.Identity) error {
			return f.svc.EndSession(ctx, caller.UserID, caller.SessionID, "00000000-0000-7000-8000-000000000001", other.SessionID)
		},
		"EndAllSessions": func(caller, other auth.Identity) error {
			return f.svc.EndAllSessions(ctx, caller.UserID, caller.SessionID, "00000000-0000-7000-8000-000000000002")
		},
	} {
		caller, _ := f.signInOn(t, seed.Mirjam, chromeUA)
		other, _ := f.signInOn(t, seed.Mirjam, iPadUA)
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, caller.UserID); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- run(caller, other) }()
		testfx.Eventually(t, name+" waits for the account's row", func() bool {
			var waiting int
			if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			return waiting > 0
		})
		// It holds no session row yet: this would fail at once if it did.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM auth_sessions WHERE user_id = $1::uuid FOR UPDATE NOWAIT`, caller.UserID); err != nil {
			t.Fatalf("%s locked a session before the account's row: %v", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := f.runner.RunDue(ctx); err != nil { // the notice of the ended session leaves
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(ctx, `DELETE FROM auth_sessions`); err != nil {
			t.Fatal(err)
		}
	}
}

// A sign-in opens its session by sweeping the account's expired sessions (and their tickets): it takes
// the account's row first, like every command that deletes sessions, so an expired session that was
// never swept cannot make it wait on a row another command holds while that one waits on it. A changed
// password does the same. Without a race: while the account's row is held, each waits at it and has
// locked no session yet.
func TestSessions_signInAndPasswordChangeLockTheAccountFirst(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	hold := func(t *testing.T, userID, name string, run func() error) {
		t.Helper()
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, userID); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- run() }()
		testfx.Eventually(t, name+" waits for the account's row", func() bool {
			var waiting int
			if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			return waiting > 0
		})
		if _, err := tx.Exec(ctx, `SELECT 1 FROM auth_sessions WHERE user_id = $1::uuid FOR UPDATE NOWAIT`, userID); err != nil {
			t.Fatalf("%s locked a session before the account's row: %v", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	// A session that ran out and was never swept; the sign-in after it.
	old, _ := f.signInOn(t, seed.Mirjam, iPadUA)
	f.clock.Advance(auth.RefreshTTL + time.Minute)
	if _, err := f.svc.IssueTicket(ctx, auth.Identity{UserID: old.UserID, SessionID: old.SessionID, Roles: old.Roles, State: auth.StateFull}); err == nil {
		t.Fatal("a ticket for a session that ran out")
	}
	link := f.link(t, seed.Mirjam)
	hold(t, old.UserID, "the sign-in", func() error {
		_, _, err := f.svc.ConfirmLink(ctx, link)
		return err
	})
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE session_id = $1::uuid`, old.SessionID); n != 0 {
		t.Fatal("the expired session was not swept by the sign-in")
	}

	// A changed password ends the other sessions.
	f.setPassword(t, seed.Mirjam, "Erste-Passphrase-2027")
	var first string
	if err := f.pool.QueryRow(ctx, `SELECT hash FROM auth_passwords WHERE user_id = $1::uuid`, old.UserID).Scan(&first); err != nil {
		t.Fatal(err)
	}
	second, err := passwords.Hash(ctx, "Zweite-Passphrase-2027", passwords.DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	me, _ := f.signInOn(t, seed.Mirjam, chromeUA)
	f.signInOn(t, seed.Mirjam, iPhoneUA)
	hold(t, old.UserID, "the password change", func() error {
		return f.svc.StorePasswordStep(ctx, me, second, first, false, f.clock.Now())
	})
}

// The global lock order (lockAccount): command lock, the address's attempts row, the account, the
// credentials, the sessions, the tickets. Proved without a race, one row held at a time: the
// transaction under test waits at the held row and holds nothing that comes after it in the order
// (the holder's NOWAIT probes of the later rows succeed) and, where it has gone past a row, only what
// comes before.
func TestLockOrder_passwordSignInAndPasswordChange(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	const pw, next = "Erste-Passphrase-2027", "Zweite-Passphrase-2027"
	me, _ := f.signInOn(t, seed.Mirjam, chromeUA)
	other, _ := f.signInOn(t, seed.Mirjam, iPhoneUA)
	_ = other
	f.setPassword(t, seed.Mirjam, pw)
	var first string
	if err := f.pool.QueryRow(ctx, `SELECT hash FROM auth_passwords WHERE user_id = $1::uuid`, me.UserID).Scan(&first); err != nil {
		t.Fatal(err)
	}
	second, err := passwords.Hash(ctx, next, passwords.DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	// An attempts row to hold: two wrong guesses of the address.
	for range 2 {
		if _, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, "falsch-falsch-falsch"); !errors.Is(err, auth.ErrPasswordInvalid) {
			t.Fatalf("a wrong password: %v", err)
		}
	}
	const (
		attempts = `SELECT 1 FROM auth_password_attempts WHERE email = '{email}' FOR UPDATE`
		account  = `SELECT 1 FROM users WHERE user_id = '{uid}'::uuid FOR NO KEY UPDATE`
		creds    = `SELECT 1 FROM auth_passwords WHERE user_id = '{uid}'::uuid FOR UPDATE`
		sessions = `SELECT 1 FROM auth_sessions WHERE user_id = '{uid}'::uuid FOR UPDATE`
	)
	// probe says: after this statement succeeds with NOWAIT, the waiter holds nothing of that row.
	fill := strings.NewReplacer("{email}", seed.Mirjam.Email, "{uid}", me.UserID)
	nowait := func(q string) string { return fill.Replace(q) + " NOWAIT" }
	cases := []struct {
		name  string
		holds string   // the statement the holder runs
		free  []string // rows the waiter must not hold yet
		run   func() error
	}{
		{"sign-in waits at the attempts row holding nothing", attempts, []string{account, creds, sessions}, func() error {
			_, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, pw)
			return err
		}},
		{"sign-in waits at the account holding no credential or session", account, []string{creds, sessions}, func() error {
			_, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, pw)
			return err
		}},
		{"a password change waits at the attempts row holding nothing", attempts, []string{account, creds, sessions}, func() error {
			return f.svc.StorePasswordStep(ctx, me, second, first, false, f.clock.Now())
		}},
		{"a password change waits at the account holding no credential or session", account, []string{creds, sessions}, func() error {
			return f.svc.StorePasswordStep(ctx, me, second, first, false, f.clock.Now())
		}},
	}
	for _, c := range cases {
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, fill.Replace(c.holds)); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- c.run() }()
		testfx.Eventually(t, c.name, func() bool {
			var waiting int
			if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			return waiting > 0
		})
		for _, q := range c.free {
			if _, err := tx.Exec(ctx, nowait(q)); err != nil {
				t.Fatalf("%s: it already held a later row: %v", c.name, err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		// The next case starts from the same password: the change above is undone.
		if _, err := f.pool.Exec(ctx, `UPDATE auth_passwords SET hash = $2 WHERE user_id = $1::uuid`, me.UserID, first); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(ctx, `
			INSERT INTO auth_password_attempts (email, failures, last_failed_at) VALUES ($1, 2, $2)
			ON CONFLICT (email) DO UPDATE SET failures = 2, last_failed_at = $2, locked_until = NULL`, seed.Mirjam.Email, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(ctx, `DELETE FROM auth_sessions WHERE user_id = $1::uuid AND session_id <> $2::uuid`, me.UserID, me.SessionID); err != nil {
			t.Fatal(err)
		}
	}
}

// The same proof for SignOut, Tickets.Issue and ActivateTOTP: while the account's row is held, each
// waits at it and has locked no credential, session or ticket row yet (the holder's NOWAIT probes of
// the later rows succeed). The sign-in sweep, EndSession and EndAllSessions are proved above.
func TestLockOrder_signOutIssueAndActivation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	codeHash, err := passwords.Hash(ctx, "ABCDEFGH", passwords.DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		run  func(id auth.Identity, tokens auth.Tokens, code string) error
	}{
		{"SignOut", func(id auth.Identity, tokens auth.Tokens, _ string) error {
			return f.svc.SignOut(ctx, tokens.Session, tokens.Refresh)
		}},
		{"Issue", func(id auth.Identity, _ auth.Tokens, _ string) error {
			_, err := f.svc.IssueTicket(ctx, id)
			return err
		}},
		{"ActivateTOTP", func(id auth.Identity, _ auth.Tokens, code string) error {
			_, err := f.svc.ActivateTOTP(ctx, id, code, "")
			return err
		}},
	} {
		id, tokens := f.signInOn(t, seed.Mirjam, chromeUA)
		code := ""
		if c.name == "ActivateTOTP" {
			setup, err := f.svc.BeginTOTP(ctx, id, "")
			if err != nil {
				t.Fatal(err)
			}
			code = f.code(t, setup.Secret)
		}
		// Rows for every probe to find, so each can fail: a credential row of each kind and a ticket.
		if _, err := f.pool.Exec(ctx, `INSERT INTO auth_totp (user_id, secret, created_at) VALUES ($1::uuid, $2, $3) ON CONFLICT (user_id) DO NOTHING`,
			id.UserID, []byte{0}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO auth_recovery_codes (user_id, code_hash, created_at) VALUES ($1::uuid, $2, $3)`, id.UserID, codeHash, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.IssueTicket(ctx, id); err != nil {
			t.Fatal(err)
		}
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`SELECT 1 FROM users WHERE user_id = '%s'::uuid FOR NO KEY UPDATE`, id.UserID)); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- c.run(id, tokens, code) }()
		testfx.Eventually(t, c.name+" waits for the account's row", func() bool {
			var waiting int
			if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			return waiting > 0
		})
		for _, probe := range []string{
			`SELECT 1 FROM auth_totp WHERE user_id = '%s'::uuid FOR UPDATE NOWAIT`,
			`SELECT 1 FROM auth_recovery_codes WHERE user_id = '%s'::uuid FOR UPDATE NOWAIT`,
			`SELECT 1 FROM auth_sessions WHERE user_id = '%s'::uuid FOR UPDATE NOWAIT`,
			`SELECT 1 FROM auth_ws_tickets t JOIN auth_sessions s USING (session_id) WHERE s.user_id = '%s'::uuid FOR UPDATE OF t NOWAIT`,
		} {
			if _, err := tx.Exec(ctx, fmt.Sprintf(probe, id.UserID)); err != nil {
				t.Fatalf("%s already held a row after the account's: %v", c.name, err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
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

// StepUpHeld keeps the actor's session alive until the command commits: while a transaction has read it
// with StepUpHeld, deleting that session waits (here: lock_timeout fails it), and once the transaction
// has committed the deletion goes through.
func TestStepUpHeld_theSessionLastsUntilTheCommit(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id, _ := f.signInOn(t, seed.Mirjam, chromeUA)
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.StepUpHeld(ctx, tx, id.SessionID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	del := func() error {
		return pgx.BeginFunc(ctx, f.pool, func(other pgx.Tx) error {
			if _, err := other.Exec(ctx, `SET LOCAL lock_timeout = '300ms'`); err != nil {
				return err
			}
			_, err := other.Exec(ctx, `DELETE FROM auth_sessions WHERE session_id = $1::uuid`, id.SessionID)
			return err
		})
	}
	var pgErr *pgconn.PgError
	if err := del(); !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Fatalf("a deletion of the session while a command depends on it: %v", err)
	}
	// A plain read does not hold a session: another one, read with StepUp in the same transaction, can
	// be deleted at once.
	plain, _ := f.signInOn(t, seed.Mirjam, iPadUA)
	if err := auth.StepUp(ctx, tx, plain.SessionID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, f.pool, func(other pgx.Tx) error {
		if _, err := other.Exec(ctx, `SET LOCAL lock_timeout = '300ms'`); err != nil {
			return err
		}
		_, err := other.Exec(ctx, `DELETE FROM auth_sessions WHERE session_id = $1::uuid`, plain.SessionID)
		return err
	}); err != nil {
		t.Fatalf("a deletion of a session that was only read: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := del(); err != nil {
		t.Fatalf("the deletion after the commit: %v", err)
	}
	if err := auth.StepUpHeld(ctx, f.pool, id.SessionID, f.clock.Now()); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("StepUpHeld on a deleted session: %v", err)
	}
}

// While another transaction holds the account's row, every command that takes it first gives up when its
// context ends and answers an error, writing nothing: the first lock of the order is the one that fails.
func TestLockOrder_aCommandThatCannotGetTheAccountGivesUp(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.setPassword(t, seed.Mirjam, "Erste-Passphrase-2027")
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	staff := f.fullStaff(t, seed.Mirjam) // a second factor and recovery codes
	var first string
	if err := f.pool.QueryRow(ctx, `SELECT hash FROM auth_passwords WHERE user_id = $1::uuid`, staff.id.UserID).Scan(&first); err != nil {
		t.Fatal(err)
	}
	second, err := passwords.Hash(ctx, "Zweite-Passphrase-2027", passwords.DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil { // the notices of the factor and the password leave
		t.Fatal(err)
	}
	link := f.link(t, seed.Mirjam)
	required, requiredTokens := f.identity(t, seed.Mirjam) // MFA_REQUIRED: she has a factor now
	if required.State != auth.StateRequired {
		t.Fatalf("her next session: %s", required.State)
	}
	cases := map[string]func(c context.Context) error{
		"SignOut": func(c context.Context) error { return f.svc.SignOut(c, requiredTokens.Session, requiredTokens.Refresh) },
		"EndSession": func(c context.Context) error {
			return f.svc.EndSession(c, staff.id.UserID, staff.id.SessionID, "00000000-0000-7000-8000-0000000000a1", required.SessionID)
		},
		"EndAllSessions": func(c context.Context) error {
			return f.svc.EndAllSessions(c, staff.id.UserID, staff.id.SessionID, "00000000-0000-7000-8000-0000000000a2")
		},
		"VerifyTOTP":      func(c context.Context) error { return f.svc.VerifyTOTP(c, required, f.code(t, staff.secret)) },
		"UseRecoveryCode": func(c context.Context) error { return f.svc.UseRecoveryCode(c, required, staff.codes[0]) },
		"password change": func(c context.Context) error {
			return f.svc.StorePasswordStep(c, staff.id, second, first, false, f.clock.Now())
		},
		"sign-in with the password": func(c context.Context) error {
			_, _, err := f.svc.SignInWithPassword(c, seed.Mirjam.Email, "Erste-Passphrase-2027")
			return err
		},
		"sign-in with a link": func(c context.Context) error { _, _, err := f.svc.ConfirmLink(c, link); return err },
		"a ticket": func(c context.Context) error {
			_, err := f.svc.Tickets().Issue(c, wsgrpc.TicketClaims{SessionID: staff.id.SessionID, Roles: []string{"GUARDIAN"}}, 0)
			return err
		},
		"the recovery link": func(c context.Context) error {
			return f.svc.SendRecoveryLinkStep(c, auth.EncodeUserJob(staff.id.UserID))
		},
		"a demo sign-in": func(c context.Context) error {
			_, _, err := f.demo().DemoSignIn(c, seed.Mirjam.Email)
			return err
		},
		"the sign-in link job": func(c context.Context) error {
			_, err := f.runner.RunDue(c)
			return err
		},
	}
	// The account's later rows that these commands touch, each with a row to find so that no probe can
	// pass for want of one: her password, second factor, recovery codes, OAuth link, a sign-in link token
	// and a recovery token (the commands delete different kinds), and her sessions. (Invitations and
	// tickets are not probed here: the tickets have their own case above.)
	if _, err := f.pool.Exec(ctx, `INSERT INTO auth_oauth_links (provider, subject, user_id, linked_at) VALUES ('GOOGLE', 'google-mirjam-lock', $1::uuid, $2)`,
		staff.id.UserID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `
		INSERT INTO auth_email_tokens (token_hash, kind, user_id, created_at, expires_at)
		VALUES (sha256(gen_random_uuid()::text::bytea), 'RECOVERY', $1::uuid, $2, $3)`,
		staff.id.UserID, f.clock.Now(), f.clock.Now().Add(auth.RecoveryTTL)); err != nil {
		t.Fatal(err)
	}
	var laterRows []string
	for _, row := range []struct{ table, where string }{
		{"auth_passwords", ""}, {"auth_totp", ""}, {"auth_recovery_codes", ""}, {"auth_oauth_links", ""},
		{"auth_email_tokens", " AND kind = 'MAGIC_LINK'"}, {"auth_email_tokens", " AND kind = 'RECOVERY'"}, {"auth_sessions", ""},
	} {
		where := fmt.Sprintf(`WHERE user_id = '%s'::uuid%s`, staff.id.UserID, row.where)
		var n int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM `+row.table+` `+where).Scan(&n); err != nil || n == 0 {
			t.Fatalf("no row of %s %s to probe: %d, %v", row.table, row.where, n, err)
		}
		laterRows = append(laterRows, `SELECT 1 FROM `+row.table+` `+where+` FOR UPDATE`)
	}
	// The job of the last case is queued before anything is held (a request is not what must give up).
	if err := f.svc.RequestLink(ctx, seed.Mirjam.Email); err != nil {
		t.Fatal(err)
	}
	for name, run := range cases {
		before := snapshotAuthTables(t, f.pool)
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`SELECT 1 FROM users WHERE user_id = '%s'::uuid FOR NO KEY UPDATE`, staff.id.UserID)); err != nil {
			t.Fatal(err)
		}
		giveUpWhileHeld(t, f.pool, tx, name, laterRows, run)
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		if after := snapshotAuthTables(t, f.pool); after != before {
			t.Fatalf("%s: a command that gave up wrote something: before %s, after %s", name, before, after)
		}
	}
}

// authTablesOfTheOrder are the tables a command of the lock order could write.
var authTablesOfTheOrder = []string{"users", "auth_password_attempts", "auth_passwords", "auth_totp", "auth_recovery_codes",
	"auth_oauth_links", "auth_email_tokens", "invitations", "auth_sessions", "auth_ws_tickets", "auth_oauth_states", "processed_commands"}

// snapshotAuthTables is a digest of the rows of every table of the order (the job runner's own
// bookkeeping aside): equal digests mean nothing was written.
func snapshotAuthTables(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var parts []string
	for _, table := range authTablesOfTheOrder {
		var digest string
		if err := pool.QueryRow(context.Background(), `SELECT md5(coalesce(string_agg(x::text, ',' ORDER BY x::text), '')) FROM `+table+` x`).Scan(&digest); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, table+"="+digest[:8])
	}
	return strings.Join(parts, " ")
}

// giveUpWhileHeld runs a command while holder holds a row it needs, waits (testfx.Eventually, no fixed
// wait) until a backend is blocked by the holder's, probes that the command holds none of laterRows
// (statements of the holder, each run FOR UPDATE NOWAIT), then cancels the command's context and asserts
// that it gave up with the cancellation: a command that failed for another reason, or that never
// waited for the row, fails here.
func giveUpWhileHeld(t *testing.T, pool *pgxpool.Pool, holder pgx.Tx, name string, laterRows []string, run func(ctx context.Context) error) {
	t.Helper()
	bg := context.Background()
	// A failed test must not leave the holder's lock for the command's goroutine and the pool to wait on.
	t.Cleanup(func() { _ = holder.Rollback(bg) })
	var pid int
	if err := holder.QueryRow(bg, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	c, cancel := context.WithCancel(bg)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(c) }()
	testfx.Eventually(t, name+" waits for the row the holder has", func() bool {
		var blocked int
		if err := pool.QueryRow(bg, `SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		return blocked > 0
	})
	// It waits at the first row of the order: it holds none of the later ones, or the holder could not
	// take them now (NOWAIT, 55P03) -- a command that took a credential or session row before the account.
	for _, probe := range laterRows {
		if _, err := holder.Exec(bg, probe+" NOWAIT"); err != nil {
			var pgErr *pgconn.PgError
			state := ""
			if errors.As(err, &pgErr) {
				state = pgErr.Code
			}
			t.Errorf("%s already held a later row (%s): SQLSTATE %s: %v", name, probe, state, err)
			break // the holder's transaction is aborted by the failed probe
		}
	}
	cancel()
	err := <-done
	var pgErr *pgconn.PgError
	if !errors.Is(err, context.Canceled) && !(errors.As(err, &pgErr) && pgErr.Code == "57014") {
		t.Fatalf("%s: gave up with %v, want the cancellation", name, err)
	}
}

// UJ-10.E3: a change of what a person may see leaves her no ticket from before, and other people theirs.
func TestDropTickets(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, _ := f.identity(t, seed.Mirjam)
	i := slices.IndexFunc(seed.Pupils, func(p seed.Pupil) bool { return p.Status == auth.StatusActive && p.Email() != "" })
	pupil := seed.Pupils[i]
	student, _ := f.identity(t, seed.Person{Email: pupil.Email(), FirstName: pupil.FirstName, LastName: pupil.LastName, Roles: authz.RoleStudentOS})
	hers, _ := f.svc.IssueTicket(ctx, mirjam)
	other, _ := f.svc.IssueTicket(ctx, student)
	drop := func(before string) error {
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if before != "" {
			if _, err := tx.Exec(ctx, before); err != nil {
				t.Fatal(err)
			}
		}
		if err := auth.DropTickets(ctx, tx, mirjam.UserID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	for _, broken := range []string{`ALTER TABLE users RENAME TO users_away`, `ALTER TABLE auth_ws_tickets RENAME TO tickets_away`} {
		if err := drop(broken); err == nil {
			t.Errorf("%s: no error", broken)
		}
	}
	if err := drop(""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Tickets().Redeem(ctx, hers); !errors.Is(err, wsgrpc.ErrTicketInvalid) {
		t.Errorf("her ticket: %v", err)
	}
	if _, err := f.svc.Tickets().Redeem(ctx, other); err != nil {
		t.Errorf("the ticket of somebody else: %v", err)
	}
}
