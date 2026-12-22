package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

// sessionOf is the session the cookies open, "" for none, and sessionsOf how many the person has.
func (s *site) sessionOf(cookies []*http.Cookie) string {
	s.t.Helper()
	id, err := s.sessions.Authenticate(context.Background(), cookieValueOf(cookies, SessionCookie))
	if err != nil && !errors.Is(err, auth.ErrNoSession) {
		s.t.Fatal(err)
	}
	return id.SessionID
}

func (s *site) sessionsOf(p seed.Person) int {
	s.t.Helper()
	return s.count(`SELECT count(*) FROM auth_sessions JOIN users USING (user_id) WHERE email = $1`, p.Email)
}

// One browser has one session. The same person signing in again renews hers: it keeps its ID, so the socket of her other tabs stays open, it
// takes the method and the times of the new sign-in, and the tokens it had are dead in the same second. Her phone is not touched. Whoever
// signs in after her ends it, and nothing of hers is left in that browser.
func TestAuth_oneBrowserHasOneSession(t *testing.T) {
	s := newSite(t)
	var closed []string
	s.sessions.OnSessionEnd(func(id string) { closed = append(closed, id) })
	phone := s.signIn(seed.Mirjam)
	first := s.signIn(seed.Mirjam)
	session := s.sessionOf(first)
	if _, err := s.pool.Exec(context.Background(), `UPDATE auth_sessions SET method = 'PASSWORD' WHERE session_id = $1::uuid`, session); err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(time.Hour)
	first = keep(first, s.do("POST", "/auth/refresh", "", first))
	phone = keep(phone, s.do("POST", "/auth/refresh", "", phone))
	again := s.signInWith(seed.Mirjam, first)
	if got := s.sessionOf(again); got != session || s.sessionsOf(seed.Mirjam) != 2 || len(closed) != 0 {
		t.Fatalf("the session %s, want %s; %d sessions, closed %v", got, session, s.sessionsOf(seed.Mirjam), closed)
	}
	if n := s.count(`SELECT count(*) FROM auth_sessions WHERE session_id = $1::uuid AND method = 'MAGIC_LINK' AND created_at = $2 AND former_session_id IS NULL`, session, s.clock.Now()); n != 1 {
		t.Error("the renewed session has not the method and the time of the new sign-in")
	}
	for i := range 2 {
		if status, _ := s.ticket(first); status != http.StatusUnauthorized {
			t.Errorf("the tokens of before, %d: a ticket %d, want 401", i, status)
		}
		if res := s.do("POST", "/auth/refresh", "", first); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("the tokens of before, %d: a refresh %d, want 401", i, res.StatusCode)
		}
	}
	for who, cookies := range map[string][]*http.Cookie{"she": again, "her phone": phone} {
		if res := s.do("POST", "/auth/refresh", "", cookies); res.StatusCode != http.StatusOK {
			t.Errorf("%s afterwards: %d", who, res.StatusCode)
		}
	}
	s.quiesce()
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = 'auth.session_ended'`); n != 0 {
		t.Errorf("%d mails about a device that was signed out", n)
	}

	lukas := s.signInWith(seed.Lukas, again)
	if s.sessionOf(again) != "" || s.sessionsOf(seed.Mirjam) != 1 || s.sessionOf(phone) == "" || !slices.Equal(closed, []string{session}) {
		t.Errorf("after somebody else signed in: %d sessions of hers, closed %v", s.sessionsOf(seed.Mirjam), closed)
	}
	if s.sessionOf(lukas) == "" {
		t.Error("he himself is not signed in")
	}
}

// A refresh with the old token beside the sign-in that renews the session: whichever comes first, only the new tokens open it afterwards.
func TestAuth_aRefreshBesideTheRenewalRevivesNothing(t *testing.T) {
	s := newSite(t)
	cookies := s.signIn(seed.Mirjam)
	for round := range 8 {
		s.clock.Advance(10 * time.Minute) // a refresh writes a new session token
		token := s.token(seed.Mirjam)
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() { _, _, _ = s.sessions.Refresh(context.Background(), cookieValueOf(cookies, RefreshCookie)) })
		}
		res := s.do("POST", "/auth/magic-link/confirm", `{"token":"`+token+`"}`, cookies)
		wg.Wait()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("round %d: %d", round, res.StatusCode)
		}
		if _, _, err := s.sessions.Refresh(context.Background(), cookieValueOf(cookies, RefreshCookie)); !errors.Is(err, auth.ErrNoSession) {
			t.Fatalf("round %d: the old token: %v", round, err)
		}
		cookies = res.Cookies()
		if s.sessionOf(cookies) == "" || s.sessionsOf(seed.Mirjam) != 1 {
			t.Fatalf("round %d: %d sessions", round, s.sessionsOf(seed.Mirjam))
		}
		s.clock.Advance(time.Hour) // the limit of links an hour
	}
}

// The same person signing in in two tabs in the same instant: both sign-ins hold, and whichever cookies the browser keeps work.
func TestAuth_twoSignInsOfOnePersonAtOnce(t *testing.T) {
	s := newSite(t)
	before := s.signIn(seed.Mirjam)
	tokens := []string{s.token(seed.Mirjam), s.token(seed.Mirjam)}
	answers := make([]*http.Response, 2)
	var wg sync.WaitGroup
	for i, token := range tokens {
		wg.Go(func() { answers[i] = s.do("POST", "/auth/magic-link/confirm", `{"token":"`+token+`"}`, before) })
	}
	wg.Wait()
	for i, res := range answers {
		if res.StatusCode != http.StatusOK || s.sessionOf(res.Cookies()) == "" {
			t.Errorf("tab %d: %d", i, res.StatusCode)
		}
	}
	if n := s.sessionsOf(seed.Mirjam); n > 2 || s.sessionOf(before) != "" {
		t.Errorf("%d sessions", n)
	}
}

// A sign-in that still owes its second factor lifts nothing and takes nothing away: the full session goes on as it was, also when the attempt
// is abandoned. The code renews it; signing out, or somebody else signing in, ends both.
func TestAuth_aSignInWithoutItsSecondFactorLeavesTheFullSession(t *testing.T) {
	s := newSite(t)
	karin := s.fullStaff(seed.Karin)
	session := s.sessionOf(karin.cookies)
	s.clock.Advance(time.Minute)
	pending := s.signInWith(seed.Karin, karin.cookies)
	if s.state(pending) != "MFA_REQUIRED" || s.sessionOf(pending) == session {
		t.Fatalf("the new sign-in: %s", s.state(pending))
	}
	if status, _ := s.ticket(pending); status != http.StatusForbidden {
		t.Errorf("a ticket without the code: %d, want 403", status)
	}
	if status, _ := s.ticket(karin.cookies); status != http.StatusOK || s.state(karin.cookies) != "FULL" {
		t.Errorf("the full session meanwhile: a ticket %d", status)
	}
	if res := s.do("POST", "/auth/totp/verify", `{"code":"000000"}`, pending); res.StatusCode != http.StatusUnprocessableEntity || s.sessionsOf(seed.Karin) != 2 {
		t.Errorf("a wrong code: %d, %d sessions", res.StatusCode, s.sessionsOf(seed.Karin))
	}
	// Another link instead of the code: the abandoned attempt goes, the full session stays.
	pending = s.signInWith(seed.Karin, pending)
	if s.sessionsOf(seed.Karin) != 2 || s.state(karin.cookies) != "FULL" {
		t.Fatalf("a second attempt: %d sessions", s.sessionsOf(seed.Karin))
	}
	if res := s.do("POST", "/auth/totp/verify", `{"code":"`+s.code(karin.secret)+`"}`, pending); res.StatusCode != http.StatusOK {
		t.Fatalf("the code: %d", res.StatusCode)
	}
	if s.sessionOf(pending) != session || s.sessionsOf(seed.Karin) != 1 || s.sessionOf(karin.cookies) != "" {
		t.Errorf("after the code: the session %s, want %s; %d sessions", s.sessionOf(pending), session, s.sessionsOf(seed.Karin))
	}
	for what, end := range map[string]func(cookies []*http.Cookie){
		"she signs out":          func(c []*http.Cookie) { s.do("POST", "/auth/logout", "", c) },
		"somebody else signs in": func(c []*http.Cookie) { s.signInWith(seed.Mirjam, c) },
	} {
		s.clock.Advance(time.Hour)
		full := s.signIn(seed.Karin)
		if res := s.do("POST", "/auth/totp/verify", `{"code":"`+s.code(karin.secret)+`"}`, full); res.StatusCode != http.StatusOK {
			t.Fatalf("%s: the code: %d", what, res.StatusCode)
		}
		others := s.sessionsOf(seed.Karin) - 1
		end(s.signInWith(seed.Karin, full))
		if n := s.sessionsOf(seed.Karin); n != others || s.sessionOf(full) != "" {
			t.Errorf("%s: %d sessions, want %d", what, n, others)
		}
	}
}

// A refresh that waits while the code joins the new sign-in to the full session: its token opens the renewed one, so it is answered with it and
// the cookies are not cleared.
func TestAuth_aRefreshThatWaitedForTheRenewalKeepsTheCookies(t *testing.T) {
	s := newSite(t)
	karin := s.fullStaff(seed.Karin)
	session := s.sessionOf(karin.cookies)
	s.clock.Advance(time.Minute)
	pending := s.signInWith(seed.Karin, karin.cookies)
	// The renewal stops after it deleted the row of the new sign-in, until the test lets it go on.
	var verified, refreshed *http.Response
	var wg sync.WaitGroup
	defer wg.Wait()
	release := testfx.Hold(t, s.pool, `BEFORE UPDATE ON auth_sessions FOR EACH ROW WHEN (OLD.refresh_hash <> NEW.refresh_hash)`)
	defer release()
	wg.Go(func() {
		verified = s.do("POST", "/auth/totp/verify", `{"code":"`+s.code(karin.secret)+`"}`, pending)
	})
	testfx.Eventually(t, "the renewal waits", testfx.Waiting(t, s.pool, 1))
	wg.Go(func() { refreshed = s.do("POST", "/auth/refresh", "", pending) })
	testfx.Eventually(t, "the refresh waits for it", testfx.Waiting(t, s.pool, 2))
	release()
	wg.Wait()
	if verified.StatusCode != http.StatusOK || refreshed.StatusCode != http.StatusOK {
		t.Fatalf("the code %d, the refresh %d", verified.StatusCode, refreshed.StatusCode)
	}
	if got := s.sessionOf(keep(pending, refreshed)); got != session {
		t.Errorf("the cookies open %q, want the renewed session %s", got, session)
	}
}

// A refresh of another tab waits while a sign-in without a second factor renews the session, which kills its token: the answer says so, and the
// cookies of the renewed session, which the browser may have by then, stay.
func TestAuth_aRefreshWithTheTokenBeforeTheRenewalKeepsTheCookies(t *testing.T) {
	s := newSite(t)
	before := s.signIn(seed.Mirjam)
	session := s.sessionOf(before)
	token := s.token(seed.Mirjam)
	var signedIn, refreshed *http.Response
	var wg sync.WaitGroup
	defer wg.Wait()
	release := testfx.Hold(t, s.pool, `BEFORE UPDATE ON auth_sessions FOR EACH ROW WHEN (OLD.refresh_hash <> NEW.refresh_hash)`)
	defer release()
	wg.Go(func() { signedIn = s.do("POST", "/auth/magic-link/confirm", `{"token":"`+token+`"}`, before) })
	testfx.Eventually(t, "the renewal waits", testfx.Waiting(t, s.pool, 1))
	wg.Go(func() { refreshed = s.do("POST", "/auth/refresh", "", before) })
	testfx.Eventually(t, "the refresh waits for it", testfx.Waiting(t, s.pool, 2))
	release()
	wg.Wait()
	if signedIn.StatusCode != http.StatusOK || refreshed.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the sign-in %d, the refresh %d", signedIn.StatusCode, refreshed.StatusCode)
	}
	// The answers arrive in either order, and a request that left with the old cookies arrives after both.
	for what, answers := range map[string][]*http.Response{
		"the refresh last": {signedIn, refreshed},
		"the sign-in last": {refreshed, signedIn},
		"a late refresh":   {signedIn, refreshed, s.do("POST", "/auth/refresh", "", before)},
	} {
		cookies := before
		for _, res := range answers {
			cookies = keep(cookies, res)
		}
		if got := s.sessionOf(cookies); got != session {
			t.Errorf("%s: the cookies open %q, want the renewed session %s", what, got, session)
		}
	}
}

// The other way round: the refresh of the other tab was first, and its answer arrives after the one of the sign-in. The session token it brings
// is dead by then, and the refresh token of the renewed session, which it leaves alone, brings a new one.
func TestAuth_aLateAnswerOfARefreshKeepsTheRenewedSession(t *testing.T) {
	s := newSite(t)
	before := s.signIn(seed.Mirjam)
	session := s.sessionOf(before)
	s.clock.Advance(10 * time.Minute)
	token := s.token(seed.Mirjam)
	var signedIn, refreshed *http.Response
	var wg sync.WaitGroup
	defer wg.Wait()
	release := testfx.Hold(t, s.pool, `BEFORE UPDATE ON auth_sessions FOR EACH ROW WHEN (OLD.refresh_hash = NEW.refresh_hash AND OLD.session_hash <> NEW.session_hash)`)
	defer release()
	wg.Go(func() { refreshed = s.do("POST", "/auth/refresh", "", before) })
	testfx.Eventually(t, "the refresh waits", testfx.Waiting(t, s.pool, 1))
	wg.Go(func() { signedIn = s.do("POST", "/auth/magic-link/confirm", `{"token":"`+token+`"}`, before) })
	testfx.Eventually(t, "the renewal waits for it", testfx.Waiting(t, s.pool, 2))
	release()
	wg.Wait()
	if signedIn.StatusCode != http.StatusOK || refreshed.StatusCode != http.StatusOK {
		t.Fatalf("the sign-in %d, the refresh %d", signedIn.StatusCode, refreshed.StatusCode)
	}
	cookies := keep(keep(before, signedIn), refreshed)
	res := s.do("POST", "/auth/refresh", "", cookies)
	if got := s.sessionOf(keep(cookies, res)); res.StatusCode != http.StatusOK || got != session {
		t.Errorf("the next refresh: %d, session %q, want the renewed session %s", res.StatusCode, got, session)
	}
}

// On a paired tablet a refused refresh shows the tablet's view and takes the person's cookies with it, also those of a sign-in that renewed her
// session meanwhile: nothing beside the view may open her session for whoever uses the tablet next.
func TestAuth_aRefusedRefreshOnATabletLeavesNoPerson(t *testing.T) {
	s := newSite(t)
	tablet := s.tablet()
	signIn := func(cookies []*http.Cookie) *http.Response {
		return s.do("POST", "/auth/magic-link/confirm", `{"token":"`+s.token(seed.Mirjam)+`"}`, cookies)
	}
	before := keep(tablet, signIn(tablet))
	renewed := signIn(before)
	refused := s.do("POST", "/auth/refresh", "", before)
	cookies := keep(keep(before, renewed), refused)
	if p := decode[person](t, refused); p.Device != "kitchen" || cookieNamed(cookies, RefreshCookie) != nil {
		t.Errorf("the refused refresh: %+v, the refresh cookie %+v", p, cookieNamed(cookies, RefreshCookie))
	}
	if p := decode[person](t, s.do("POST", "/auth/refresh", "", cookies)); p.Device != "kitchen" {
		t.Errorf("who is there afterwards: %+v", p)
	}
}

// On a paired tablet the renewed session is as short as a new one.
func TestAuth_aRenewedSessionOnASharedTablet(t *testing.T) {
	s := newSite(t)
	cookies := s.tablet()
	for range 2 {
		res := s.do("POST", "/auth/magic-link/confirm", `{"token":"`+s.token(seed.Mirjam)+`"}`, cookies)
		if res.StatusCode != http.StatusOK {
			t.Fatal(res.StatusCode)
		}
		cookies = keep(cookies, res)
		if n := s.count(`SELECT count(*) FROM auth_sessions WHERE idle_minutes = 15 AND refresh_expires_at = $1`, s.clock.Now().Add(15*time.Minute)); n != 1 || s.sessionsOf(seed.Mirjam) != 1 {
			t.Fatalf("%d short sessions of %d", n, s.sessionsOf(seed.Mirjam))
		}
		s.clock.Advance(5 * time.Minute)
	}
}

// Google sends the browser back from another site, so its strict cookies are missing: the session it held at the start ends all the same.
func TestOAuthRoutes_aSignInEndsTheSessionOfAnotherPersonInThisBrowser(t *testing.T) {
	s, idp := newOAuthSite(t, nil)
	if _, err := s.pool.Exec(context.Background(), `UPDATE school_settings SET sign_in_google = true`); err != nil {
		t.Fatal(err)
	}
	mirjam := s.signIn(seed.Mirjam)
	idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "g-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	start := s.do("GET", "/auth/oauth/google/link", "", mirjam, "Sec-Fetch-Site", "same-origin")
	if res := s.do("GET", follow(t, start.Header.Get("Location")), "", start.Cookies()); res.Header.Get("Location") != "/" {
		t.Fatalf("connected: %s", res.Header.Get("Location"))
	}
	google := func(browser []*http.Cookie) *http.Response {
		t.Helper()
		start := s.do("GET", "/auth/oauth/google/start", "", browser)
		return s.do("GET", follow(t, start.Header.Get("Location")), "", start.Cookies()) // the binding alone
	}
	// She herself signs in again: her session is renewed, as with a link.
	session := s.sessionOf(mirjam)
	if res := google(mirjam); s.sessionOf(res.Cookies()) != session || s.sessionOf(mirjam) != "" || s.sessionsOf(seed.Mirjam) != 1 {
		t.Fatalf("the same person: %d sessions", s.sessionsOf(seed.Mirjam))
	}
	// Lukas sat there before her.
	lukas := s.signIn(seed.Lukas)
	res := google(lukas)
	if cookieNamed(res.Cookies(), SessionCookie) == nil {
		t.Fatal("no session")
	}
	if got := s.do("GET", "/auth/session", "", lukas); got.StatusCode != http.StatusUnauthorized {
		t.Errorf("the one before her: %d, want 401", got.StatusCode)
	}
}

// When the session of the one before her cannot be ended, nobody is signed in: neither cookies nor a session are left.
func TestAuth_aSignInThatCannotEndTheOtherSessionFails(t *testing.T) {
	s := newSite(t)
	mirjam := s.signIn(seed.Mirjam)
	token := s.token(seed.Lukas)
	if _, err := s.pool.Exec(context.Background(), `
		CREATE FUNCTION keep_mirjam() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'kept'; END $$;
		CREATE TRIGGER keep_mirjam BEFORE DELETE ON auth_sessions FOR EACH ROW
			WHEN (OLD.method = 'MAGIC_LINK') EXECUTE FUNCTION keep_mirjam()`); err != nil {
		t.Fatal(err)
	}
	res := s.do("POST", "/auth/magic-link/confirm", `{"token":"`+token+`"}`, mirjam)
	if res.StatusCode != http.StatusInternalServerError || cookieNamed(res.Cookies(), SessionCookie) != nil || cookieNamed(res.Cookies(), RefreshCookie) != nil {
		t.Fatalf("%d with the cookies %v", res.StatusCode, res.Cookies())
	}
	if status, _ := s.ticket(mirjam); status != http.StatusOK {
		t.Errorf("the one before him: a ticket %d, want 200", status)
	}
}

// A ticket and the answers about a session name the account; a link that is only looked at does not.
func TestAuth_theAnswersNameTheAccount(t *testing.T) {
	s := newSite(t)
	var id string
	if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, seed.Mirjam.Email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	token := s.token(seed.Mirjam)
	if who := decode[person](t, s.do("POST", "/auth/magic-link/check", `{"token":"`+token+`"}`, nil)); who.ID != "" || who.Email != seed.Mirjam.Email {
		t.Errorf("a link that is looked at: %+v", who)
	}
	mirjam := s.do("POST", "/auth/magic-link/confirm", `{"token":"`+token+`"}`, nil).Cookies()
	if who := decode[person](t, s.do("GET", "/auth/session", "", mirjam)); who.ID != id {
		t.Errorf("the session names %q, want %q", who.ID, id)
	}
	if got := decode[struct{ User string }](t, s.do("POST", "/auth/ws-ticket", "", mirjam)); got.User != id {
		t.Errorf("the ticket names %q, want %q", got.User, id)
	}
}

// The same with Google: the session it just opened is taken back.
func TestOAuthRoutes_aSignInThatCannotEndTheOtherSessionFails(t *testing.T) {
	s, idp := newOAuthSite(t, nil)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `UPDATE school_settings SET sign_in_google = true`); err != nil {
		t.Fatal(err)
	}
	mirjam := s.signIn(seed.Mirjam)
	idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "g-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	link := s.do("GET", "/auth/oauth/google/link", "", mirjam, "Sec-Fetch-Site", "same-origin")
	if res := s.do("GET", follow(t, link.Header.Get("Location")), "", link.Cookies()); res.Header.Get("Location") != "/" {
		t.Fatalf("connected: %s", res.Header.Get("Location"))
	}
	lukas := s.signIn(seed.Lukas)
	start := s.do("GET", "/auth/oauth/google/start", "", lukas)
	if _, err := s.pool.Exec(ctx, `
		CREATE FUNCTION keep_links() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'kept'; END $$;
		CREATE TRIGGER keep_links BEFORE DELETE ON auth_sessions FOR EACH ROW WHEN (OLD.method = 'MAGIC_LINK') EXECUTE FUNCTION keep_links()`); err != nil {
		t.Fatal(err)
	}
	res := s.do("GET", follow(t, start.Header.Get("Location")), "", start.Cookies())
	if res.Header.Get("Location") != "/login?oauth=failed" || cookieNamed(res.Cookies(), SessionCookie) != nil {
		t.Errorf("to %s with the cookies %v", res.Header.Get("Location"), res.Cookies())
	}
	if n := s.count(`SELECT count(*) FROM auth_sessions WHERE method = 'GOOGLE'`); n != 0 {
		t.Errorf("%d sessions of the refused sign-in are left", n)
	}
}
