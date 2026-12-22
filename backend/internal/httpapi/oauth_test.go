package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

// The routes of slice 1C.4 (UJ-01.S2, S7, E1, E10) on a clone with the local providers: the start
// sends the browser to the provider with a Lax binding cookie, the way back sets the session's
// cookies on a 303 to / or answers /login?oauth=…, and a provider that is not available is not found.

// oauthSite is the site with both local providers configured, behind the same handler.
func newOAuthSite(t *testing.T, demo *Demo) (*site, *oidctest.IdP) {
	t.Helper()
	s := newSite(t)
	idp, err := oidctest.Start(context.Background(), s.clock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idp.Close(context.Background()) })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sessions := auth.New(auth.Options{Pool: s.pool, Clock: s.clock, Log: log, Mailer: s.box, BaseURL: "https://schule.example.ch",
		FieldKeys: testKeys(t), OAuth: []oidc.Provider{idp.Microsoft(), idp.Google()}})
	s.runner = jobs.NewRunner(s.pool, s.clock, log)
	sessions.Register(s.runner)
	s.sessions = sessions
	s.handler = NewHandler(Options{
		Web: build, Auth: sessions, Clock: s.clock, Log: log, Demo: demo,
		School: SchoolSource{
			School:    func(ctx context.Context) (settings.School, error) { return settings.ReadSchool(ctx, s.pool) },
			ThemeCSS:  func(ctx context.Context) (string, error) { return settings.ThemeCSS(ctx, s.pool) },
			Theme:     func(ctx context.Context) (*corev1.ThemeState, error) { return settings.ReadTheme(ctx, s.pool) },
			Logo:      func(ctx context.Context) ([]byte, error) { return settings.ReadLogo(ctx, s.pool) },
			Languages: func(ctx context.Context) (settings.Languages, error) { return settings.ReadLanguages(ctx, s.pool) },
			Providers: sessions.ProvidersOn,
		},
	})
	return s, idp
}

// follow sends the browser to the provider (the Location of a start) and returns the way back.
func follow(t *testing.T, location string) string {
	t.Helper()
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := browser.Get(location)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	back, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return back.RequestURI()
}

func TestOAuthRoutes_connectAndSignIn(t *testing.T) {
	s, idp := newOAuthSite(t, nil)
	ctx := context.Background()
	// Switched off: not found, and the login page offers nothing.
	for _, target := range []string{"/auth/oauth/google/start", "/auth/oauth/microsoft/link", "/auth/oauth/other/start", "/auth/oauth/Google/start"} {
		if res := s.do("GET", target, "", nil); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s while off: %d", target, res.StatusCode)
		}
	}
	if got := decode[map[string]any](t, s.do("GET", "/school.json", "", nil)); len(got["providers"].([]any)) != 0 {
		t.Fatalf("providers while off: %v", got["providers"])
	}
	if _, err := s.pool.Exec(ctx, `UPDATE school_settings SET sign_in_google = true, sign_in_microsoft = true`); err != nil {
		t.Fatal(err)
	}
	if got := decode[map[string]any](t, s.do("GET", "/school.json", "", nil)); len(got["providers"].([]any)) != 2 || got["providers"].([]any)[0] != "MICROSOFT" {
		t.Fatalf("providers: %v", got["providers"])
	}

	// Mirjam connects Google from her session.
	cookies := s.signIn(seed.Mirjam)
	idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "g-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	// Not from another site, and not without a session.
	if res := s.do("GET", "/auth/oauth/google/link", "", cookies, "Sec-Fetch-Site", "cross-site"); res.StatusCode != http.StatusSeeOther ||
		res.Header.Get("Location") != "/login?oauth=failed" {
		t.Fatalf("cross-site link: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if res := s.do("GET", "/auth/oauth/google/link", "", nil); res.Header.Get("Location") != "/login?oauth=failed" {
		t.Fatalf("link without a session: %s", res.Header.Get("Location"))
	}
	start := s.do("GET", "/auth/oauth/google/link", "", cookies, "Sec-Fetch-Site", "same-origin")
	binding := cookieNamed(start.Cookies(), BrowserCookie)
	if start.StatusCode != http.StatusSeeOther || binding == nil || binding.SameSite != http.SameSiteLaxMode || !binding.HttpOnly ||
		!binding.Secure || binding.MaxAge != 600 || binding.Path != "/" || start.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("start: %d %+v", start.StatusCode, binding)
	}
	if !strings.HasPrefix(start.Header.Get("Location"), idp.URL+"/google/authorize?") {
		t.Fatalf("to %s", start.Header.Get("Location"))
	}
	back := follow(t, start.Header.Get("Location"))
	if !strings.HasPrefix(back, "/auth/oauth/google/callback?") {
		t.Fatalf("back to %s", back)
	}
	res := s.do("GET", back, "", []*http.Cookie{binding})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/" || cookieNamed(res.Cookies(), SessionCookie) != nil {
		t.Fatalf("connected: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if cleared := cookieNamed(res.Cookies(), BrowserCookie); cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("binding not cleared: %+v", cleared)
	}
	// The same answer again: failed.
	if res := s.do("GET", back, "", []*http.Cookie{binding}); res.Header.Get("Location") != "/login?oauth=failed" {
		t.Fatalf("replayed: %s", res.Header.Get("Location"))
	}

	// The sign-in: the session's cookies on the 303 to /.
	start = s.do("GET", "/auth/oauth/google/start", "", nil)
	res = s.do("GET", follow(t, start.Header.Get("Location")), "", start.Cookies())
	session := cookieNamed(res.Cookies(), SessionCookie)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/" || session == nil || cookieNamed(res.Cookies(), RefreshCookie) == nil {
		t.Fatalf("sign-in: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if who := decode[person](t, s.do("GET", "/auth/session", "", []*http.Cookie{session})); who.Email != seed.Mirjam.Email || who.State != "FULL" {
		t.Fatalf("session: %+v", who)
	}

	// Another browser's answer and a stranger: the generic answers, no session.
	start = s.do("GET", "/auth/oauth/google/start", "", nil)
	if res := s.do("GET", follow(t, start.Header.Get("Location")), "", nil); res.Header.Get("Location") != "/login?oauth=failed" ||
		cookieNamed(res.Cookies(), SessionCookie) != nil {
		t.Fatalf("no binding: %s", res.Header.Get("Location"))
	}
	idp.SetIdentity(oidc.Microsoft, oidctest.Identity{Subject: "m-x", Email: seed.Nora.Email, Tenant: oidctest.OtherTenant})
	start = s.do("GET", "/auth/oauth/microsoft/start", "", nil)
	if res := s.do("GET", follow(t, start.Header.Get("Location")), "", start.Cookies()); res.Header.Get("Location") != "/login?oauth=not_invited" ||
		cookieNamed(res.Cookies(), SessionCookie) != nil {
		t.Fatalf("other tenant: %s", res.Header.Get("Location"))
	}
	// Switched off while at the provider: not found.
	start = s.do("GET", "/auth/oauth/microsoft/start", "", nil)
	back = follow(t, start.Header.Get("Location"))
	if _, err := s.pool.Exec(ctx, `UPDATE school_settings SET sign_in_microsoft = false`); err != nil {
		t.Fatal(err)
	}
	if res := s.do("GET", back, "", start.Cookies()); res.StatusCode != http.StatusNotFound {
		t.Fatalf("off on the way back: %d", res.StatusCode)
	}
	if res := s.do("GET", "/auth/oauth/other/callback", "", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown provider's way back: %d", res.StatusCode)
	}
	// The database gone: the person is sent back with the generic failure.
	if _, err := s.pool.Exec(ctx, `ALTER TABLE auth_oauth_states RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if res := s.do("GET", "/auth/oauth/google/callback?state="+strings.Repeat("a", 43)+"&code=c", "", nil); res.Header.Get("Location") != "/login?oauth=failed" {
		t.Fatalf("broken database: %s", res.Header.Get("Location"))
	}
	if res := s.do("GET", "/auth/oauth/google/start", "", nil); res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("broken database start: %d", res.StatusCode)
	}
}

// A staff session that still has to enter its second factor connects nothing; a demo instance has
// no provider routes at all.
func TestOAuthRoutes_wrongSessionAndDemo(t *testing.T) {
	s, _ := newOAuthSite(t, nil)
	if _, err := s.pool.Exec(context.Background(), `UPDATE school_settings SET sign_in_google = true, sign_in_microsoft = true`); err != nil {
		t.Fatal(err)
	}
	cookies := s.signIn(seed.Lukas)
	if _, err := s.pool.Exec(context.Background(), `
		INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at)
		SELECT user_id, '\x00', $2, $2 FROM users WHERE email = $1`, seed.Lukas.Email, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if res := s.do("GET", "/auth/oauth/microsoft/link", "", cookies); res.Header.Get("Location") != "/login?oauth=failed" {
		t.Fatalf("MFA_REQUIRED: %s", res.Header.Get("Location"))
	}

	demo, _ := newOAuthSite(t, &Demo{})
	if _, err := demo.pool.Exec(context.Background(), `UPDATE school_settings SET sign_in_google = true`); err != nil {
		t.Fatal(err)
	}
	if res := demo.do("GET", "/auth/oauth/google/start", "", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("demo: %d", res.StatusCode)
	}
}
