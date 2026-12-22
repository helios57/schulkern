package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

// Two people on one computer: whoever signs in ends the session of the one before her, whose tabs would share the connection with hers.
// The same person signing in again keeps what is open in her other tabs, and another browser of hers stays signed in.
func TestAuth_aSignInEndsTheSessionOfAnotherPersonInThisBrowser(t *testing.T) {
	s := newSite(t)
	phone := s.signIn(seed.Mirjam)
	first := s.signIn(seed.Mirjam)
	again := s.signInWith(seed.Mirjam, first)
	if status, _ := s.ticket(first); status != http.StatusOK {
		t.Fatalf("the same person: a ticket for her other tab %d, want 200", status)
	}
	lukas := s.signInWith(seed.Lukas, again)
	if status, _ := s.ticket(again); status != http.StatusUnauthorized {
		t.Errorf("the one before him: a ticket %d, want 401", status)
	}
	if res := s.do("POST", "/auth/refresh", "", again); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("the one before him: a refresh %d, want 401", res.StatusCode)
	}
	if res := s.do("GET", "/auth/session", "", lukas); res.StatusCode != http.StatusOK {
		t.Errorf("he himself: %d", res.StatusCode)
	}
	if status, _ := s.ticket(phone); status != http.StatusOK {
		t.Errorf("her phone: a ticket %d, want 200", status)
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
	// She herself signs in again: her other tab goes on.
	if res := google(mirjam); cookieNamed(res.Cookies(), SessionCookie) == nil {
		t.Fatal("no session")
	}
	if status, _ := s.ticket(mirjam); status != http.StatusOK {
		t.Fatalf("the same person: a ticket for her other tab %d, want 200", status)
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
