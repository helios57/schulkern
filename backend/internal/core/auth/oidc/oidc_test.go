package oidc_test

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

// The provider side of slice 1C.4 (UJ-01.S2, S7, E1, E10) against the local providers of
// internal/testfx/oidctest: PKCE S256, the code exchange and every check of the ID token.

const redirect = "https://app.schulkern.test/auth/oauth/google/callback"

type fixture struct {
	idp   *oidctest.IdP
	clock *clocktest.FakeClock
}

func setup(t *testing.T) *fixture {
	t.Helper()
	c := clocktest.NewFakeClock(testfx.FixtureStart())
	idp, err := oidctest.Start(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idp.Close(context.Background()) })
	return &fixture{idp: idp, clock: c}
}

func (f *fixture) client(p oidc.Provider) *oidc.Client { return oidc.NewClient(p, nil, f.clock) }

// authorize follows the authorization URL as a browser would and returns the answer's parameters.
func authorize(t *testing.T, at string) url.Values {
	t.Helper()
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := browser.Get(at)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("authorize: %d", res.StatusCode)
	}
	back, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return back.Query()
}

// The code flow end to end: the URL carries S256, state and nonce; the code is traded with the
// verifier for a verified identity, and only once.
func TestExchange_codeFlowWithPKCE(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	verifier := rand.Text() + rand.Text() // as the server makes one: 52 characters
	for _, c := range []struct {
		provider oidc.Provider
		who      oidctest.Identity
		email    string
	}{
		{f.idp.Google(), oidctest.Identity{Subject: "g-1", Email: "Reto@Example.ch", EmailVerified: oidctest.Verified(true)}, "reto@example.ch"},
		{f.idp.Microsoft(), oidctest.Identity{Subject: "m-1", Email: "nora.keller@example.ch"}, "nora.keller@example.ch"},
	} {
		client := f.client(c.provider)
		f.idp.SetIdentity(c.provider.Name, c.who)
		at := client.AuthorizationURL(redirect, "the-state", "the-nonce", verifier)
		u, _ := url.Parse(at)
		q := u.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") != oidc.Challenge(verifier) ||
			q.Get("state") != "the-state" || q.Get("nonce") != "the-nonce" || q.Get("scope") != "openid email profile" || q.Get("prompt") != "select_account" {
			t.Fatalf("%s: %s", c.provider.Name, at)
		}
		back := authorize(t, at)
		if back.Get("state") != "the-state" || back.Get("code") == "" {
			t.Fatalf("%s: back %v", c.provider.Name, back)
		}
		// A wrong verifier gets no tokens (and uses the code up, as a provider does).
		if _, err := client.Exchange(ctx, back.Get("code"), redirect, "another-verifier", "the-nonce"); !errors.Is(err, oidc.ErrExchange) {
			t.Fatalf("%s: wrong verifier: %v", c.provider.Name, err)
		}
		back = authorize(t, at)
		who, err := client.Exchange(ctx, back.Get("code"), redirect, verifier, "the-nonce")
		if err != nil || who.Subject != c.who.Subject || who.Email != c.email {
			t.Fatalf("%s: %+v %v", c.provider.Name, who, err)
		}
		if _, err := client.Exchange(ctx, back.Get("code"), redirect, verifier, "the-nonce"); !errors.Is(err, oidc.ErrExchange) {
			t.Fatalf("%s: the code worked twice: %v", c.provider.Name, err)
		}
	}
	// A cancelled sign-in comes back with an error and no code.
	f.idp.SetIdentity(oidc.Google, oidctest.Identity{Deny: true})
	back := authorize(t, f.client(f.idp.Google()).AuthorizationURL(redirect, "s", "n", "v"))
	if back.Get("error") != "access_denied" || back.Get("code") != "" {
		t.Fatalf("denied: %v", back)
	}
}

// A provider that cannot be reached, or answers with garbage, is ErrExchange, never ErrToken.
func TestExchange_providerDown(t *testing.T) {
	f := setup(t)
	p := f.idp.Google()
	p.TokenURL = "http://127.0.0.1:1/token"
	if _, err := f.client(p).Exchange(context.Background(), "code", redirect, "v", "n"); !errors.Is(err, oidc.ErrExchange) {
		t.Fatalf("unreachable: %v", err)
	}
	p = f.idp.Google()
	p.TokenURL = f.idp.URL + "/google/jwks" // a GET-only route: 405
	if _, err := f.client(p).Exchange(context.Background(), "code", redirect, "v", "n"); !errors.Is(err, oidc.ErrExchange) {
		t.Fatalf("405: %v", err)
	}
	p.TokenURL = "://no url"
	if _, err := f.client(p).Exchange(context.Background(), "code", redirect, "v", "n"); !errors.Is(err, oidc.ErrExchange) {
		t.Fatalf("bad URL: %v", err)
	}
}

// claims of a valid token of the local Google, to change one at a time.
func (f *fixture) googleClaims() map[string]any {
	now := f.clock.Now()
	return map[string]any{
		"iss": f.idp.URL + "/google", "sub": "g-7", "aud": f.idp.GoogleClient, "nonce": "n-1",
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "email": "reto@example.ch", "email_verified": true,
	}
}

func (f *fixture) microsoftClaims(tenant string) map[string]any {
	now := f.clock.Now()
	return map[string]any{
		"iss": f.idp.URL + "/" + tenant + "/v2.0", "sub": "m-7", "aud": f.idp.MicrosoftClient, "nonce": "n-1", "tid": tenant,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix(), "preferred_username": "Nora.Keller@example.ch",
	}
}

func with(claims map[string]any, key string, value any) map[string]any {
	out := map[string]any{}
	for k, v := range claims {
		out[k] = v
	}
	if value == nil {
		delete(out, key)
	} else {
		out[key] = value
	}
	return out
}

// Every check of the ID token: each token below differs from a valid one in one point.
func TestVerify_rejectsEveryFlaw(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	google := f.client(f.idp.Google())
	now := f.clock.Now()
	valid := f.googleClaims()
	if who, err := google.Verify(ctx, f.idp.Sign("google", valid), "n-1"); err != nil || who.Email != "reto@example.ch" || who.Subject != "g-7" {
		t.Fatalf("valid: %+v %v", who, err)
	}
	// Google's other issuer spelling, a list audience with azp and the text "true" pass too.
	plain := oidc.GoogleProvider(f.idp.GoogleClient, "")
	if !strings.HasPrefix(plain.AuthURL, "https://accounts.google.com/") || len(plain.Issuers) != 2 {
		t.Fatalf("Google: %+v", plain)
	}
	for name, claims := range map[string]map[string]any{
		"aud list with azp":   with(with(valid, "aud", []string{f.idp.GoogleClient, "other"}), "azp", f.idp.GoogleClient),
		"email_verified text": with(valid, "email_verified", "true"),
		"exp within the skew": with(valid, "exp", now.Add(-time.Minute).Unix()),
		"iat a little ahead":  with(valid, "iat", now.Add(time.Minute).Unix()),
		"aud list of one":     with(valid, "aud", []string{f.idp.GoogleClient}),
	} {
		if _, err := google.Verify(ctx, f.idp.Sign("google", claims), "n-1"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, claims := range map[string]map[string]any{
		"issuer":               with(valid, "iss", "https://evil.example"),
		"audience":             with(valid, "aud", "another-client"),
		"no audience":          with(valid, "aud", nil),
		"aud list without azp": with(valid, "aud", []string{f.idp.GoogleClient, "other"}),
		"expired":              with(valid, "exp", now.Add(-3*time.Minute).Unix()),
		"no exp":               with(valid, "exp", nil),
		"issued in future":     with(valid, "iat", now.Add(5*time.Minute).Unix()),
		"not yet valid":        with(valid, "nbf", now.Add(5*time.Minute).Unix()),
		"bad nbf":              with(valid, "nbf", "soon"),
		"nonce":                with(valid, "nonce", "n-2"),
		"no subject":           with(valid, "sub", nil),
		"unverified":           with(valid, "email_verified", false),
		"verified missing":     with(valid, "email_verified", nil),
		"no email":             with(valid, "email", nil),
	} {
		if _, err := google.Verify(ctx, f.idp.Sign("google", claims), "n-1"); !errors.Is(err, oidc.ErrToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	token := f.idp.Sign("google", valid)
	parts := strings.Split(token, ".")
	for name, bad := range map[string]string{
		"no nonce expected": token,
		"tampered claims":   parts[0] + "." + strings.Split(f.idp.Sign("google", with(valid, "sub", "g-8")), ".")[1] + "." + parts[2],
		"no signature":      parts[0] + "." + parts[1] + ".",
		"not base64":        parts[0] + "." + parts[1] + ".%%%",
		"two parts":         parts[0] + "." + parts[1],
		"alg none":          "eyJhbGciOiJub25lIiwia2lkIjoiZ29vZ2xlIn0." + parts[1] + ".",
		"bad header":        "e30x." + parts[1] + "." + parts[2],
		"too long":          strings.Repeat("a", 20000),
	} {
		nonce := "n-1"
		if name == "no nonce expected" {
			nonce = ""
		}
		if _, err := google.Verify(ctx, bad, nonce); !errors.Is(err, oidc.ErrToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A key the provider does not publish (here: a tenant's): unknown, also when asked again.
	for range 2 {
		if _, err := google.Verify(ctx, f.idp.Sign(oidctest.SchoolTenant, valid), "n-1"); !errors.Is(err, oidc.ErrToken) {
			t.Fatalf("foreign key: %v", err)
		}
	}
	f.clock.Advance(2 * time.Minute)
	if _, err := google.Verify(ctx, f.idp.Sign(oidctest.SchoolTenant, valid), "n-1"); !errors.Is(err, oidc.ErrToken) {
		t.Fatalf("foreign key after the gap: %v", err)
	}
}

// Microsoft: the school's tenant only (issuer, key and tid), xms_edov true when sent, the address
// from email or else preferred_username (UJ-01.S7, E10).
func TestVerify_microsoftTenant(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	ms := f.client(f.idp.Microsoft())
	school := f.microsoftClaims(oidctest.SchoolTenant)
	who, err := ms.Verify(ctx, f.idp.Sign(oidctest.SchoolTenant, school), "n-1")
	if err != nil || who.Email != "nora.keller@example.ch" || who.Subject != "m-7" {
		t.Fatalf("school tenant: %+v %v", who, err)
	}
	if who, err := ms.Verify(ctx, f.idp.Sign(oidctest.SchoolTenant, with(school, "email", "nora@example.ch")), "n-1"); err != nil || who.Email != "nora@example.ch" {
		t.Fatalf("email first: %+v %v", who, err)
	}
	if _, err := ms.Verify(ctx, f.idp.Sign(oidctest.SchoolTenant, with(school, "xms_edov", true)), "n-1"); err != nil {
		t.Fatalf("xms_edov true: %v", err)
	}
	other := f.microsoftClaims(oidctest.OtherTenant)
	for name, token := range map[string]string{
		"other tenant, own key":    f.idp.Sign(oidctest.OtherTenant, other),
		"other tenant, school key": f.idp.Sign(oidctest.SchoolTenant, other),
		"school issuer, other tid": f.idp.Sign(oidctest.SchoolTenant, with(school, "tid", oidctest.OtherTenant)),
		"no tid":                   f.idp.Sign(oidctest.SchoolTenant, with(school, "tid", nil)),
		"xms_edov false":           f.idp.Sign(oidctest.SchoolTenant, with(school, "xms_edov", false)),
		"no address":               f.idp.Sign(oidctest.SchoolTenant, with(school, "preferred_username", nil)),
	} {
		if _, err := ms.Verify(ctx, token, "n-1"); !errors.Is(err, oidc.ErrToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The real Microsoft is bound to the tenant it is given.
	real := oidc.MicrosoftProvider(f.idp.MicrosoftClient, f.idp.MicrosoftSecret, oidctest.SchoolTenant)
	if real.Issuers[0] != "https://login.microsoftonline.com/"+oidctest.SchoolTenant+"/v2.0" ||
		!strings.HasSuffix(real.JWKSURL, "/"+oidctest.SchoolTenant+"/discovery/v2.0/keys") {
		t.Fatalf("Microsoft: %+v", real)
	}
	if ms.Provider().Tenant != oidctest.SchoolTenant {
		t.Fatalf("Provider: %+v", ms.Provider())
	}
	// Without a tenant nothing passes.
	p := f.idp.Microsoft()
	p.Tenant = ""
	if _, err := f.client(p).Verify(ctx, f.idp.Sign(oidctest.SchoolTenant, school), "n-1"); !errors.Is(err, oidc.ErrToken) {
		t.Fatalf("no tenant: %v", err)
	}
	// A provider whose keys cannot be fetched.
	p = f.idp.Microsoft()
	p.JWKSURL = "http://127.0.0.1:1/keys"
	if _, err := f.client(p).Verify(ctx, f.idp.Sign(oidctest.SchoolTenant, school), "n-1"); err == nil || errors.Is(err, oidc.ErrToken) {
		t.Fatalf("keys down: %v", err)
	}
	p.JWKSURL = f.idp.URL + "/unknown/discovery/v2.0/keys"
	if _, err := f.client(p).Verify(ctx, f.idp.Sign(oidctest.SchoolTenant, school), "n-1"); err == nil || errors.Is(err, oidc.ErrToken) {
		t.Fatalf("keys 404: %v", err)
	}
	// An unknown provider name verifies nothing.
	p = f.idp.Microsoft()
	p.Name = "OTHER"
	if _, err := f.client(p).Verify(ctx, f.idp.Sign(oidctest.SchoolTenant, school), "n-1"); !errors.Is(err, oidc.ErrToken) {
		t.Fatalf("unknown provider: %v", err)
	}
}

// Only a tenant ID binds the sign-in to the school: the shared endpoints would let every tenant in.
func TestValidTenant(t *testing.T) {
	for text, want := range map[string]bool{
		"00000000-0000-0000-0000-000000000000": true, "tid-school": true,
		"": false, "common": false, "Organizations": false, "consumers": false, "a/b": false, "a.b": false,
		strings.Repeat("a", 65): false,
	} {
		if got := oidc.ValidTenant(text); got != want {
			t.Errorf("ValidTenant(%q) = %v", text, got)
		}
	}
}
