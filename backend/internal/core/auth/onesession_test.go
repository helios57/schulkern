package auth_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

// signInBeside signs p in, in the browser that holds the tokens before, as internal/httpapi does.
func (f *fixture) signInBeside(t *testing.T, p seed.Person, before auth.Tokens) (auth.Identity, auth.Tokens) {
	t.Helper()
	id, tokens, err := f.svc.ConfirmLink(context.Background(), f.link(t, p))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.OneSession(context.Background(), &id, before.Session, before.Refresh, ""); err != nil {
		t.Fatal(err)
	}
	return id, tokens
}

// opens is the session the tokens open, "" when they open none, and holder whose browser it is.
func (f *fixture) opens(t *testing.T, tokens auth.Tokens) string {
	t.Helper()
	id, err := f.svc.Authenticate(context.Background(), tokens.Session)
	if err != nil && !errors.Is(err, auth.ErrNoSession) {
		t.Fatal(err)
	}
	return id.SessionID
}

func (f *fixture) holder(t *testing.T, tokens auth.Tokens) (account, name string) {
	t.Helper()
	account, err := f.svc.BrowserAccount(context.Background(), tokens.Session, tokens.Refresh)
	if err != nil {
		t.Fatal(err)
	}
	name, ok, err := f.svc.SignedIn(context.Background(), tokens.Session, tokens.Refresh)
	if err != nil || ok != (name != "") {
		t.Fatalf("SignedIn: %q %v %v", name, ok, err)
	}
	return account, name
}

func (f *fixture) sessions(t *testing.T, p seed.Person) int {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM auth_sessions JOIN users USING (user_id) WHERE email = $1`, p.Email)
}

// Signing in again in the same browser renews the session: a socket and a ticket of it live on, a copy of the old cookies opens nothing any
// more, and the proof of presence counts from the new sign-in.
func TestOneSession_renewsHerOwn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var closed ended
	f.svc.OnSessionEnd(closed.hook)
	_, phone := f.identity(t, seed.Mirjam)
	first, old := f.identity(t, seed.Mirjam)
	f.clock.Advance(11 * time.Minute)
	if err := f.svc.SetPassword(ctx, first, "Vierzehn-Zeichen-2027", ""); !errors.Is(err, auth.ErrSignInAgain) {
		t.Fatalf("a first password from an older session: %v", err)
	}
	ticket, err := f.svc.IssueTicket(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	id, renewed := f.signInBeside(t, seed.Mirjam, old)
	if id.SessionID != first.SessionID || f.opens(t, renewed) != first.SessionID || f.sessions(t, seed.Mirjam) != 2 {
		t.Fatalf("the session %s, want %s; %d sessions", id.SessionID, first.SessionID, f.sessions(t, seed.Mirjam))
	}
	if claims, err := f.svc.Tickets().Redeem(ctx, ticket); err != nil || claims.SessionID != first.SessionID {
		t.Errorf("the ticket of her other tab: %+v, %v", claims, err)
	}
	if got := closed.list(); len(got) != 0 {
		t.Errorf("the sockets of %v were closed", got)
	}
	if err := f.svc.SetPassword(ctx, id, "Vierzehn-Zeichen-2027", ""); err != nil {
		t.Errorf("a first password after signing in again: %v", err)
	}
	// Whoever copied the cookies before holds nothing.
	if f.opens(t, old) != "" {
		t.Error("the old session token opens the renewed session")
	}
	if _, _, err := f.svc.Refresh(ctx, old.Refresh); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("the old refresh token: %v", err)
	}
	if account, name := f.holder(t, old); account != "" || name != "" {
		t.Errorf("the old cookies belong to %q %q", account, name)
	}
	if account, name := f.holder(t, renewed); account != first.UserID || name != "Mirjam Keller" {
		t.Errorf("the new cookies belong to %q %q", account, name)
	}
	if _, _, err := f.svc.Refresh(ctx, renewed.Refresh); err != nil {
		t.Errorf("the new refresh token: %v", err)
	}
	if _, _, err := f.svc.Refresh(ctx, phone.Refresh); err != nil {
		t.Errorf("her phone: %v", err)
	}
}

// Somebody else at the same computer: the session before her ends with its sockets, the same person's phone stays, and cookies that open
// nothing end nothing.
func TestOneSession_endsSomebodyElses(t *testing.T) {
	f := setup(t)
	var closed ended
	f.svc.OnSessionEnd(closed.hook)
	_, phone := f.identity(t, seed.Mirjam)
	mirjam, browser := f.identity(t, seed.Mirjam)

	id, tokens := f.signInBeside(t, seed.Lukas, browser)
	if f.opens(t, browser) != "" || f.opens(t, tokens) != id.SessionID || f.opens(t, phone) == "" {
		t.Error("after somebody else signed in")
	}
	if got := closed.list(); !slices.Equal(got, []string{mirjam.SessionID}) {
		t.Errorf("closed the sockets of %v, want %s", got, mirjam.SessionID)
	}
	if account, name := f.holder(t, browser); account != "" || name != "" {
		t.Errorf("her cookies still belong to %q %q", account, name)
	}

	guessed := auth.Tokens{Session: phone.Session[1:] + "x", Refresh: phone.Refresh[1:] + "x"}
	for _, before := range []auth.Tokens{{}, guessed} {
		if other, _ := f.signInBeside(t, seed.Lukas, before); other.SessionID == id.SessionID {
			t.Error("cookies that open nothing renewed a session")
		}
	}
	if account, _ := f.holder(t, auth.Tokens{}); account != "" {
		t.Errorf("no cookies belong to %q", account)
	}
	if f.opens(t, phone) == "" || f.sessions(t, seed.Lukas) != 3 {
		t.Errorf("her phone, and %d sessions of his", f.sessions(t, seed.Lukas))
	}
}

// A sign-in that owes its second factor renews nothing until the factor is right, whichever it is: the full session goes on, a wrong code
// changes nothing, and nobody becomes full without one. The step-up later joins nothing more.
func TestOneSession_waitsForTheSecondFactor(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin := f.fullStaff(t, seed.Karin)
	laptop := device(t)
	f.addPasskey(t, karin.id, laptop, "Laptop")
	browser := karin.tokens
	for name, give := range map[string]func(id auth.Identity) error{
		"code":          func(id auth.Identity) error { return f.svc.VerifyTOTP(ctx, id, f.code(t, karin.secret)) },
		"recovery code": func(id auth.Identity) error { return f.svc.UseRecoveryCode(ctx, id, karin.codes[0]) },
		"passkey": func(id auth.Identity) error {
			c, err := f.svc.BeginPasskeyCheck(ctx, id)
			if err != nil {
				return err
			}
			return f.svc.VerifyPasskey(ctx, id, c.Token, laptop.Get(c.Options))
		},
	} {
		f.clock.Advance(time.Minute)
		browser = f.refreshed(t, browser)
		pending, tokens := f.signInBeside(t, seed.Karin, browser)
		if pending.State != auth.StateRequired || pending.SessionID == karin.id.SessionID {
			t.Fatalf("%s: the new sign-in is %s", name, pending.State)
		}
		if _, err := f.svc.IssueTicket(ctx, pending); !errors.Is(err, auth.ErrSecondFactorRequired) {
			t.Errorf("%s: a ticket before it: %v", name, err)
		}
		if err := f.svc.VerifyTOTP(ctx, pending, "000000"); !errors.Is(err, auth.ErrCodeInvalid) {
			t.Errorf("%s: a wrong code: %v", name, err)
		}
		if f.opens(t, browser) != karin.id.SessionID || f.again(t, tokens).State != auth.StateRequired {
			t.Errorf("%s: the full session did not go on as it was", name)
		}
		if err := give(pending); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if f.opens(t, tokens) != karin.id.SessionID || f.opens(t, browser) != "" || f.sessions(t, seed.Karin) != 1 {
			t.Errorf("%s: opens %s, want %s; %d sessions", name, f.opens(t, tokens), karin.id.SessionID, f.sessions(t, seed.Karin))
		}
		browser = tokens
	}
	f.clock.Advance(11 * time.Minute)
	if err := auth.StepUp(ctx, f.pool, karin.id.SessionID, f.clock.Now()); err == nil {
		t.Error("an old factor still counts for a sensitive action")
	}
	browser = f.refreshed(t, browser)
	if err := f.svc.VerifyTOTP(ctx, f.again(t, browser), f.code(t, karin.secret)); err != nil {
		t.Fatal(err)
	}
	if err := auth.StepUp(ctx, f.pool, karin.id.SessionID, f.clock.Now()); err != nil || f.opens(t, browser) != karin.id.SessionID {
		t.Errorf("after the step-up: %v", err)
	}
}

// refreshed are the tokens after a refresh, as the browser holds them.
func (f *fixture) refreshed(t *testing.T, tokens auth.Tokens) auth.Tokens {
	t.Helper()
	_, next, err := f.svc.Refresh(context.Background(), tokens.Refresh)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

// Signing out before the code ends both sessions of the browser; another try in between takes the place of the abandoned one.
func TestOneSession_anAbandonedAttempt(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin := f.fullStaff(t, seed.Karin)
	f.clock.Advance(time.Minute)
	first, abandoned := f.signInBeside(t, seed.Karin, karin.tokens)
	_, second := f.signInBeside(t, seed.Karin, abandoned)
	if f.opens(t, abandoned) != "" || f.opens(t, karin.tokens) != karin.id.SessionID || f.sessions(t, seed.Karin) != 2 {
		t.Fatalf("after a second try: %d sessions", f.sessions(t, seed.Karin))
	}
	if err := f.svc.VerifyTOTP(ctx, first, f.code(t, karin.secret)); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("a code for the abandoned sign-in: %v", err)
	}
	if err := f.svc.SignOut(ctx, second.Session, second.Refresh); err != nil {
		t.Fatal(err)
	}
	if f.sessions(t, seed.Karin) != 0 {
		t.Errorf("%d sessions after she signed out", f.sessions(t, seed.Karin))
	}
}

// The full session runs out while the code is still owed: the new sign-in stands on its own then.
func TestOneSession_theFullOneRanOut(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin := f.fullStaff(t, seed.Karin)
	f.clock.Advance(7*24*time.Hour - 5*time.Minute)
	pending, tokens := f.signInBeside(t, seed.Karin, karin.tokens)
	f.clock.Advance(10 * time.Minute)
	if err := f.svc.VerifyTOTP(ctx, pending, f.code(t, karin.secret)); err != nil {
		t.Fatal(err)
	}
	if got := f.again(t, tokens); got.SessionID != pending.SessionID || got.State != auth.StateFull {
		t.Errorf("%s %s", got.SessionID, got.State)
	}
	if _, _, err := f.svc.Refresh(ctx, karin.tokens.Refresh); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("the session that ran out: %v", err)
	}
}

// When the renewal cannot be made, nothing of it happens: the database refuses the last write, after the row of the new sign-in was deleted, or
// the new sign-in was ended meanwhile (an exit, a recovery).
func TestOneSession_nothingOrAll(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	first, browser := f.identity(t, seed.Mirjam)
	id, tokens := f.identity(t, seed.Mirjam)
	opened := id.SessionID
	if _, err := f.pool.Exec(ctx, `
		CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$;
		CREATE TRIGGER refuse BEFORE UPDATE ON auth_sessions FOR EACH ROW WHEN (OLD.refresh_hash <> NEW.refresh_hash) EXECUTE FUNCTION refuse()`); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.OneSession(ctx, &id, browser.Session, browser.Refresh, ""); err == nil {
		t.Error("the refused write was no error")
	}
	if id.SessionID != opened || f.opens(t, tokens) != opened || f.opens(t, browser) != first.SessionID {
		t.Errorf("after the refused write: the new sign-in opens %q, her session %q", f.opens(t, tokens), f.opens(t, browser))
	}
	if _, err := f.pool.Exec(ctx, `DROP TRIGGER refuse ON auth_sessions`); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SignOut(ctx, tokens.Session, tokens.Refresh); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.OneSession(ctx, &id, browser.Session, browser.Refresh, ""); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("a sign-in that was ended meanwhile: %v", err)
	}
	if f.opens(t, browser) != first.SessionID {
		t.Error("her session went with it")
	}
}

// A database that does not answer is an error, never the word that nobody is signed in: the page would take the cookies for nobody's.
func TestOneSession_aMissingDatabaseIsNotNobody(t *testing.T) {
	f := setup(t)
	_, browser := f.identity(t, seed.Mirjam)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.svc.BrowserAccount(gone, browser.Session, ""); err == nil {
		t.Error("BrowserAccount")
	}
	if _, _, err := f.svc.SignedIn(gone, browser.Session, ""); err == nil {
		t.Error("SignedIn")
	}
}

// Google sends the browser back without its cookies: what it held at the start is renewed or ended all the same.
func TestOneSession_afterGoogle(t *testing.T) {
	o := setupOAuth(t)
	mirjam, browser := o.identity(t, seed.Mirjam)
	o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "google-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	if _, err := o.complete(oidc.Google, o.run(t, oidc.Google, &mirjam)); err != nil {
		t.Fatal(err)
	}
	again, err := o.complete(oidc.Google, o.runIn(t, oidc.Google, nil, browser))
	if err != nil || again.Tokens == nil {
		t.Fatalf("%+v %v", again, err)
	}
	if again.Identity.SessionID != mirjam.SessionID || o.opens(t, *again.Tokens) != mirjam.SessionID || o.opens(t, browser) != "" {
		t.Errorf("her own session was not renewed: %s, want %s", again.Identity.SessionID, mirjam.SessionID)
	}
	_, lukas := o.identity(t, seed.Lukas)
	next, err := o.complete(oidc.Google, o.runIn(t, oidc.Google, nil, lukas))
	if err != nil || next.Tokens == nil || o.opens(t, *next.Tokens) == "" {
		t.Fatalf("%+v %v", next, err)
	}
	if o.opens(t, lukas) != "" || o.sessions(t, seed.Lukas) != 0 {
		t.Error("the one before her is still signed in")
	}
}
