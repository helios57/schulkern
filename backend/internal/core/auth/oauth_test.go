package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

// Google and Microsoft (slice 1C.4; UJ-01.S2, S7, E1, E10), on a clone against the local providers:
// the state, nonce and PKCE verifier are single use and bound to the browser, a provider account is
// connected only from a session with the same address, and a sign-in finds an account only through
// that connection.

// oauthFixture is the fixture with both local providers configured and switched on.
type oauthFixture struct {
	*fixture
	idp *oidctest.IdP
}

func setupOAuth(t *testing.T) *oauthFixture {
	t.Helper()
	f := setup(t)
	idp, err := oidctest.Start(context.Background(), f.clock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idp.Close(context.Background()) })
	f.runner = jobs.NewRunner(f.pool, f.clock, quiet())
	f.svc = auth.New(auth.Options{Pool: f.pool, Clock: f.clock, Log: quiet(), Mailer: f.box, BaseURL: baseURL, FieldKeys: f.keys,
		OAuth: []oidc.Provider{idp.Google(), idp.Microsoft()}})
	f.svc.Register(f.runner)
	o := &oauthFixture{fixture: f, idp: idp}
	o.switchProviders(t, true)
	return o
}

func (o *oauthFixture) switchProviders(t *testing.T, on bool) {
	t.Helper()
	if _, err := o.pool.Exec(context.Background(), `UPDATE school_settings SET sign_in_google = $1, sign_in_microsoft = $1`, on); err != nil {
		t.Fatal(err)
	}
}

// attempt is a started attempt as the browser holds it after the provider sent it back.
type attempt struct {
	state, code, browser, err string
}

// run starts an attempt (link: the session to connect) and follows the provider's answer.
func (o *oauthFixture) run(t *testing.T, provider string, link *auth.Identity) attempt {
	t.Helper()
	return o.runIn(t, provider, link, auth.Tokens{})
}

// runIn is run in a browser that holds the tokens of a session.
func (o *oauthFixture) runIn(t *testing.T, provider string, link *auth.Identity, held auth.Tokens) attempt {
	t.Helper()
	start, err := o.svc.StartOAuth(context.Background(), provider, link, held.Session, held.Refresh)
	if err != nil {
		t.Fatalf("StartOAuth(%s): %v", provider, err)
	}
	u, _ := url.Parse(start.URL)
	if u.Query().Get("redirect_uri") != baseURL+"/auth/oauth/"+strings.ToLower(provider)+"/callback" {
		t.Fatalf("redirect_uri %q", u.Query().Get("redirect_uri"))
	}
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := browser.Get(start.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	back, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	q := back.Query()
	return attempt{state: q.Get("state"), code: q.Get("code"), browser: start.Browser, err: q.Get("error")}
}

func (o *oauthFixture) complete(provider string, a attempt) (auth.OAuthResult, error) {
	return o.svc.CompleteOAuth(context.Background(), provider, a.state, a.code, a.browser, a.err)
}

func (o *oauthFixture) links(t *testing.T) int {
	return o.count(t, `SELECT count(*) FROM auth_oauth_links`)
}

// For UJ-01.S2 (Go part): Reto (here Mirjam, a guardian with an active account) connects Google from
// her session; the next day Google signs her in with a full session of method GOOGLE, without an
// email. The connection is mailed; the state works once.
func TestOAuth_googleConnectedThenSignsIn(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	me := o.session(t, seed.Mirjam)
	o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "google-mirjam", Email: "Mirjam@Example.ch", EmailVerified: oidctest.Verified(true)})

	a := o.run(t, oidc.Google, &me)
	res, err := o.complete(oidc.Google, a)
	if err != nil || res.Tokens != nil || res.Identity.UserID != me.UserID {
		t.Fatalf("connect: %+v %v", res, err)
	}
	var subject, user string
	var at time.Time
	if err := o.pool.QueryRow(ctx, `SELECT subject, user_id::text, linked_at FROM auth_oauth_links WHERE provider = 'GOOGLE'`).Scan(&subject, &user, &at); err != nil {
		t.Fatal(err)
	}
	if subject != "google-mirjam" || user != me.UserID || !at.Equal(o.clock.Now()) {
		t.Fatalf("link %s %s %s", subject, user, at)
	}
	// Once only: the same answer again finds no state.
	if _, err := o.complete(oidc.Google, a); !errors.Is(err, auth.ErrOAuthFailed) {
		t.Fatalf("second use: %v", err)
	}
	if n := o.count(t, `SELECT count(*) FROM auth_oauth_states`); n != 0 {
		t.Fatalf("%d states left", n)
	}
	if _, err := o.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	mails := o.box.To(t, seed.Mirjam.Email)
	if mails[0].Subject != "Neue Anmeldemethode: Google-Konto" || !strings.Contains(mails[0].Text, "jetzt mit deinem Google-Konto verbunden") ||
		!strings.Contains(mails[0].Text, baseURL+"/login") {
		t.Fatalf("notice %q\n%s", mails[0].Subject, mails[0].Text)
	}
	before := len(mails)

	// Connecting the same account again changes nothing and mails nothing.
	if _, err := o.complete(oidc.Google, o.run(t, oidc.Google, &me)); err != nil {
		t.Fatal(err)
	}

	// The next day: Google signs her in.
	o.clock.Advance(24 * time.Hour)
	res, err = o.complete(oidc.Google, o.run(t, oidc.Google, nil))
	if err != nil || res.Tokens == nil || res.Identity.UserID != me.UserID || res.Identity.State != auth.StateFull {
		t.Fatalf("sign-in: %+v %v", res, err)
	}
	if n := o.count(t, `SELECT count(*) FROM auth_sessions WHERE method = 'GOOGLE' AND user_id = $1::uuid`, me.UserID); n != 1 {
		t.Fatalf("%d Google sessions", n)
	}
	if _, err := o.svc.Authenticate(ctx, res.Tokens.Session); err != nil {
		t.Fatal(err)
	}
	if _, err := o.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(o.box.To(t, seed.Mirjam.Email)); got != before {
		t.Fatalf("%d mails after the sign-in, want %d", got, before)
	}

	// Another Google account of hers replaces the first.
	o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "google-mirjam-2", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	if _, err := o.complete(oidc.Google, o.run(t, oidc.Google, &me)); err != nil {
		t.Fatal(err)
	}
	if n := o.count(t, `SELECT count(*) FROM auth_oauth_links WHERE subject = 'google-mirjam-2'`); n != 1 || o.links(t) != 1 {
		t.Fatalf("replaced: %d of %d", n, o.links(t))
	}
}

// For UJ-01.S7 (Go part): a staff member connects the school account from the session before her
// second factor (the invitation's method step); the Microsoft sign-in then still asks for it.
func TestOAuth_microsoftKeepsTheSecondFactor(t *testing.T) {
	o := setupOAuth(t)
	lukas := o.session(t, seed.Lukas)
	if lukas.State != auth.StateSetupRequired {
		t.Fatalf("Lukas: %s", lukas.State)
	}
	o.idp.SetIdentity(oidc.Microsoft, oidctest.Identity{Subject: "ms-lukas", Email: seed.Lukas.Email})
	if _, err := o.complete(oidc.Microsoft, o.run(t, oidc.Microsoft, &lukas)); err != nil {
		t.Fatal(err)
	}
	// The notice names the school account in the person's language.
	if _, err := o.runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	noticed := false
	for _, m := range o.box.To(t, seed.Lukas.Email) {
		noticed = noticed || strings.Contains(m.Subject, "Schulkonto (Microsoft)")
	}
	if !noticed {
		t.Fatal("no notice about the school account")
	}
	res, err := o.complete(oidc.Microsoft, o.run(t, oidc.Microsoft, nil))
	if err != nil || res.Identity.State != auth.StateSetupRequired || res.Tokens == nil {
		t.Fatalf("sign-in: %+v %v", res, err)
	}
	if n := o.count(t, `SELECT count(*) FROM auth_sessions WHERE method = 'MICROSOFT'`); n != 1 {
		t.Fatalf("%d Microsoft sessions", n)
	}
}

// For UJ-01.E1 and E10 (Go part): every account the school has not connected gets the one answer
// ErrNotInvited, and nothing is created or connected: a stranger, an invited address that was never
// connected, an unverified Google address, another tenant, another address than the session's, and
// a provider account connected to someone else.
func TestOAuth_notInvitedNeverConnects(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	users := o.count(t, `SELECT count(*) FROM users`)
	mirjam := o.session(t, seed.Mirjam)
	lukas := o.session(t, seed.Lukas)

	cases := []struct {
		name     string
		provider string
		who      oidctest.Identity
		link     *auth.Identity
	}{
		{"stranger", oidc.Google, oidctest.Identity{Subject: "g-stranger", Email: "stranger@gmail.com", EmailVerified: oidctest.Verified(true)}, nil},
		{"invited, not connected", oidc.Google, oidctest.Identity{Subject: "g-nora", Email: seed.Nora.Email, EmailVerified: oidctest.Verified(true)}, nil},
		{"active, not connected", oidc.Microsoft, oidctest.Identity{Subject: "m-lukas", Email: seed.Lukas.Email}, nil},
		{"unverified address", oidc.Google, oidctest.Identity{Subject: "g-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(false)}, &mirjam},
		{"other tenant", oidc.Microsoft, oidctest.Identity{Subject: "m-lukas", Email: seed.Lukas.Email, Tenant: oidctest.OtherTenant}, &lukas},
		{"other address", oidc.Google, oidctest.Identity{Subject: "g-x", Email: seed.Karin.Email, EmailVerified: oidctest.Verified(true)}, &mirjam},
	}
	for _, c := range cases {
		o.idp.SetIdentity(c.provider, c.who)
		if _, err := o.complete(c.provider, o.run(t, c.provider, c.link)); !errors.Is(err, auth.ErrNotInvited) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if o.links(t) != 0 || o.count(t, `SELECT count(*) FROM users`) != users ||
		o.count(t, `SELECT count(*) FROM auth_sessions WHERE method IN ('GOOGLE', 'MICROSOFT')`) != 0 {
		t.Fatal("something was connected, created or signed in")
	}

	// Lukas's school account is connected; a token of another tenant with the same subject and
	// address does not sign him in, and his account cannot be connected to Mirjam.
	o.idp.SetIdentity(oidc.Microsoft, oidctest.Identity{Subject: "m-lukas", Email: seed.Lukas.Email})
	if _, err := o.complete(oidc.Microsoft, o.run(t, oidc.Microsoft, &lukas)); err != nil {
		t.Fatal(err)
	}
	o.idp.SetIdentity(oidc.Microsoft, oidctest.Identity{Subject: "m-lukas", Email: seed.Lukas.Email, Tenant: oidctest.OtherTenant})
	if _, err := o.complete(oidc.Microsoft, o.run(t, oidc.Microsoft, nil)); !errors.Is(err, auth.ErrNotInvited) {
		t.Fatalf("other tenant: %v", err)
	}
	o.idp.SetIdentity(oidc.Microsoft, oidctest.Identity{Subject: "m-lukas", Email: seed.Mirjam.Email})
	if _, err := o.complete(oidc.Microsoft, o.run(t, oidc.Microsoft, &mirjam)); !errors.Is(err, auth.ErrNotInvited) {
		t.Fatalf("taken: %v", err)
	}
	// A locked account is not signed in by its connection.
	if _, err := o.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE email = $1`, seed.Lukas.Email); err != nil {
		t.Fatal(err)
	}
	o.idp.SetIdentity(oidc.Microsoft, oidctest.Identity{Subject: "m-lukas", Email: seed.Lukas.Email})
	if _, err := o.complete(oidc.Microsoft, o.run(t, oidc.Microsoft, nil)); !errors.Is(err, auth.ErrNotInvited) {
		t.Fatalf("locked: %v", err)
	}
	if o.links(t) != 1 {
		t.Fatalf("%d links", o.links(t))
	}
}

// The state is bound: to its browser, its provider, 10 minutes on the injected clock, and an
// answer with a code. Each failed answer uses it up.
func TestOAuth_stateIsSingleUseAndBound(t *testing.T) {
	o := setupOAuth(t)
	me := o.session(t, seed.Mirjam)
	o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "g-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})

	for name, change := range map[string]func(a *attempt) string{
		"another browser":  func(a *attempt) string { a.browser += "x"; return oidc.Google },
		"no browser":       func(a *attempt) string { a.browser = ""; return oidc.Google },
		"another provider": func(a *attempt) string { return oidc.Microsoft },
		"provider error":   func(a *attempt) string { a.err = "access_denied"; return oidc.Google },
		"no code":          func(a *attempt) string { a.code = ""; return oidc.Google },
		"too late": func(a *attempt) string {
			o.clock.Advance(auth.OAuthStateTTL)
			return oidc.Google
		},
	} {
		a := o.run(t, oidc.Google, &me)
		provider := change(&a)
		if _, err := o.complete(provider, a); !errors.Is(err, auth.ErrOAuthFailed) {
			t.Errorf("%s: %v", name, err)
		}
		a.browser, a.err = o.run(t, oidc.Google, &me).browser, "" // a fresh binding, the old state
		if name != "another provider" && name != "too late" {
			if _, err := o.complete(oidc.Google, a); !errors.Is(err, auth.ErrOAuthFailed) {
				t.Errorf("%s: the state worked after a failure: %v", name, err)
			}
		}
	}
	if _, err := o.complete(oidc.Google, attempt{state: "short", code: "c", browser: "b"}); !errors.Is(err, auth.ErrOAuthFailed) {
		t.Fatalf("short state: %v", err)
	}
	if o.links(t) != 0 {
		t.Fatal("connected by a failed attempt")
	}
	// Starts nobody finished go with the next start after their 10 minutes.
	o.clock.Advance(auth.OAuthStateTTL)
	o.run(t, oidc.Google, nil)
	if n := o.count(t, `SELECT count(*) FROM auth_oauth_states`); n != 1 {
		t.Fatalf("%d states", n)
	}
}

// Two answers with the same state at once: exactly one gets through.
func TestOAuth_concurrentCallbacks(t *testing.T) {
	o := setupOAuth(t)
	me := o.session(t, seed.Mirjam)
	o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "g-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	if _, err := o.complete(oidc.Google, o.run(t, oidc.Google, &me)); err != nil {
		t.Fatal(err)
	}
	a := o.run(t, oidc.Google, nil)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 4 {
		wg.Go(func() {
			if _, err := o.complete(oidc.Google, a); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("%d sign-ins from one state", ok)
	}
}

// A provider the school switched off (or that is not configured) is not started and not finished;
// a session that has to enter its second factor or a demo session connects nothing.
func TestOAuth_offAndWrongSessions(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	if got := o.svc.OAuthProviders(); len(got) != 2 || got[0] != oidc.Microsoft {
		t.Fatalf("OAuthProviders = %v", got)
	}
	me := o.session(t, seed.Mirjam)
	o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "g-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	a := o.run(t, oidc.Google, &me)
	o.switchProviders(t, false)
	if on, err := o.svc.ProvidersOn(ctx); err != nil || len(on) != 0 {
		t.Fatalf("ProvidersOn = %v %v", on, err)
	}
	if _, err := o.svc.StartOAuth(ctx, oidc.Google, nil, "", ""); !errors.Is(err, auth.ErrProviderOff) {
		t.Fatalf("start while off: %v", err)
	}
	if _, err := o.complete(oidc.Google, a); !errors.Is(err, auth.ErrProviderOff) {
		t.Fatalf("finished while off: %v", err)
	}
	o.switchProviders(t, true)
	if _, err := o.svc.StartOAuth(ctx, "OTHER", nil, "", ""); !errors.Is(err, auth.ErrProviderOff) {
		t.Fatalf("unknown provider: %v", err)
	}
	if _, err := o.svc.CompleteOAuth(ctx, "OTHER", a.state, a.code, a.browser, ""); !errors.Is(err, auth.ErrProviderOff) {
		t.Fatalf("unknown provider: %v", err)
	}

	// Not configured at all: nothing is offered.
	plain := auth.New(auth.Options{Pool: o.pool, Clock: o.clock, Log: quiet(), Mailer: o.box, BaseURL: baseURL})
	if on, err := plain.ProvidersOn(ctx); err != nil || len(on) != 0 || len(plain.OAuthProviders()) != 0 {
		t.Fatalf("plain: %v %v", on, err)
	}

	waiting := me
	waiting.State = auth.StateRequired
	if _, err := o.svc.StartOAuth(ctx, oidc.Google, &waiting, "", ""); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("MFA_REQUIRED: %v", err)
	}
	gone := me
	gone.SessionID = "00000000-0000-7000-8000-000000000000"
	if _, err := o.svc.StartOAuth(ctx, oidc.Google, &gone, "", ""); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("no session: %v", err)
	}
	if _, err := o.pool.Exec(ctx, `UPDATE auth_sessions SET method = 'DEMO' WHERE session_id = $1::uuid`, me.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := o.svc.StartOAuth(ctx, oidc.Google, &me, "", ""); !errors.Is(err, auth.ErrDemoSession) {
		t.Fatalf("demo: %v", err)
	}
	// A session that ended while the person was at the provider connects nothing.
	if _, err := o.pool.Exec(ctx, `UPDATE auth_sessions SET method = 'MAGIC_LINK' WHERE session_id = $1::uuid`, me.SessionID); err != nil {
		t.Fatal(err)
	}
	a = o.run(t, oidc.Google, &me)
	if _, err := o.pool.Exec(ctx, `UPDATE auth_sessions SET refresh_expires_at = $2 WHERE session_id = $1::uuid`, me.SessionID, o.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := o.complete(oidc.Google, a); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("ended session: %v", err)
	}
	if o.links(t) != 0 {
		t.Fatal("connected")
	}
}

// The notice job reads its payload strictly; a broken one is logged and dropped.
func TestOAuth_noticePayload(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	for _, payload := range [][]byte{nil, {0xff}, auth.EncodeProviderJob("u", "OTHER")} {
		if err := o.svc.SendProviderNoticeStep(ctx, payload); err != nil {
			t.Fatal(err)
		}
	}
	// The account is gone: nothing to mail.
	if err := o.svc.SendProviderNoticeStep(ctx, auth.EncodeProviderJob("00000000-0000-7000-8000-000000000000", oidc.Microsoft)); err != nil {
		t.Fatal(err)
	}
}

// UJ-11.S12 with a provider sign-in: the session a Google sign-in opens counts for the presence rule
// (created_at, whatever the method), so within RecentSignIn she sets up a second factor without a
// password; later the proof is missing, and she has no password to give.
func TestOAuth_signInCountsAsRecentForTheSecondFactor(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	me := o.session(t, seed.Mirjam)
	o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "google-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	if _, err := o.complete(oidc.Google, o.run(t, oidc.Google, &me)); err != nil {
		t.Fatal(err)
	}
	o.clock.Advance(24 * time.Hour)
	res, err := o.complete(oidc.Google, o.run(t, oidc.Google, nil))
	if err != nil || res.Tokens == nil {
		t.Fatalf("sign-in: %+v %v", res, err)
	}
	if _, err := o.svc.BeginTOTP(ctx, res.Identity, ""); err != nil {
		t.Fatalf("a set-up right after the Google sign-in: %v", err)
	}
	o.clock.Advance(auth.RecentSignIn + time.Minute)
	if _, err := o.svc.BeginTOTP(ctx, res.Identity, ""); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("a set-up from a Google session older than %s without a password: %v", auth.RecentSignIn, err)
	}
}

// A connection needs a session that still exists: an ended one starts nothing.
func TestOAuth_endedSessionStartsNothing(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	me := o.session(t, seed.Mirjam)
	if _, err := o.pool.Exec(ctx, `DELETE FROM auth_sessions WHERE session_id = $1::uuid`, me.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := o.svc.StartOAuth(ctx, oidc.Google, &me, "", ""); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("an ended session: %v", err)
	}
	if n := o.count(t, `SELECT count(*) FROM auth_oauth_states`); n != 0 {
		t.Fatalf("%d states", n)
	}
}

// Without the school's settings row no provider is on.
func TestOAuth_noSettingsNoProvider(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	if _, err := o.pool.Exec(ctx, `DELETE FROM school_settings`); err != nil {
		t.Fatal(err)
	}
	on, err := o.svc.ProvidersOn(ctx)
	if err != nil || len(on) != 0 {
		t.Fatalf("%v %v", on, err)
	}
}

// A provider that cannot be reached when the browser comes back: the generic failure, nothing connected.
func TestOAuth_providerUnreachable(t *testing.T) {
	o := setupOAuth(t)
	me := o.session(t, seed.Mirjam)
	a := o.run(t, oidc.Google, &me)
	if err := o.idp.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := o.complete(oidc.Google, a); !errors.Is(err, auth.ErrOAuthFailed) {
		t.Fatalf("an unreachable provider: %v", err)
	}
	if o.links(t) != 0 {
		t.Fatal("connected")
	}
}

// A notice job queued by slice 1C.4 before the upgrade has the user in field 1, the provider in
// field 2 and no field 3: written here byte by byte as that code wrote it, it must still decode and
// send, and its provider must not be read as an ended session.
func TestOAuth_noticeJobOfSlice1C4StillSends(t *testing.T) {
	o := setupOAuth(t)
	me := o.session(t, seed.Mirjam)
	var payload []byte
	payload = protowire.AppendTag(payload, 1, protowire.BytesType)
	payload = protowire.AppendString(payload, me.UserID)
	payload = protowire.AppendTag(payload, 2, protowire.BytesType)
	payload = protowire.AppendString(payload, oidc.Microsoft)
	if err := o.svc.SendProviderNoticeStep(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range o.box.To(t, seed.Mirjam.Email) {
		if m.Subject == "Neue Anmeldemethode: Schulkonto (Microsoft)" && strings.Contains(m.Text, "jetzt mit deinem Schulkonto (Microsoft) verbunden") {
			found = true
		}
	}
	if !found {
		t.Fatal("the notice of the 1C.4 job was not sent")
	}
	// What the current code writes is the same bytes.
	if got := auth.EncodeProviderJob(me.UserID, oidc.Microsoft); string(got) != string(payload) {
		t.Fatalf("the encoder writes %x, slice 1C.4 wrote %x", got, payload)
	}
}

// A connection holds its session's row before anything else is written (the lock order): while another
// transaction holds that row, the start gives up when its context ends and stores no state.
func TestOAuth_startGivesUpWhileTheSessionIsHeld(t *testing.T) {
	o := setupOAuth(t)
	bg := context.Background()
	me := o.session(t, seed.Mirjam)
	tx, err := o.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(bg, `SELECT 1 FROM auth_sessions WHERE session_id = $1::uuid FOR UPDATE`, me.SessionID); err != nil {
		t.Fatal(err)
	}
	giveUpWhileHeld(t, o.pool, tx, "StartOAuth", nil, func(c context.Context) error {
		_, err := o.svc.StartOAuth(c, oidc.Google, &me, "", "")
		return err
	})
	if err := tx.Rollback(bg); err != nil {
		t.Fatal(err)
	}
	if n := o.count(t, `SELECT count(*) FROM auth_oauth_states`); n != 0 {
		t.Fatalf("%d states stored", n)
	}
}
