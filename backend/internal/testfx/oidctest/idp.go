// Package oidctest is the local identity provider of the tests (AGENTS.md §6.1: local httptest
// servers for OAuth instead of mocks): one HTTP server that plays Google and Microsoft with several
// tenants, with real RSA keys, the code flow with PKCE S256 and signed ID tokens. The Go tests and
// the journey build (cmd/schulkern-e2e) use it; the release binary never links it.
//
// Who signs in is set beforehand (SetIdentity): the authorization endpoint answers at once with a
// redirect back, as a provider does for a person who is already signed in there.
package oidctest

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime/pprof"
	"strings"
	"sync"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
)

// Tenants of the Microsoft side: the school's own and a foreign one (UJ-01.E10).
const (
	SchoolTenant = "tid-school"
	OtherTenant  = "tid-other"
)

// Identity is the account the provider signs in next.
type Identity struct {
	Subject string `json:"sub"`
	Email   string `json:"email"`
	// EmailVerified is Google's claim; nil leaves it out.
	EmailVerified *bool `json:"email_verified,omitempty"`
	// Tenant is the Microsoft tenant the account belongs to (default SchoolTenant); its key signs.
	Tenant string `json:"tenant,omitempty"`
	// Deny makes the provider answer error=access_denied (the person cancelled).
	Deny bool `json:"deny,omitempty"`
}

// IdP is the running provider.
type IdP struct {
	URL string
	// Client IDs and secrets the provider knows.
	GoogleClient, GoogleSecret       string
	MicrosoftClient, MicrosoftSecret string

	clock  clock.Clock
	server *http.Server
	// keys by key ID ("google", "tid-school", "tid-other"), made on first use: a journey server that
	// never signs anyone in spends no time on them.
	keyMu sync.Mutex
	keys  map[string]*rsa.PrivateKey

	mu    sync.Mutex
	next  map[string]Identity // by provider name
	codes map[string]grant
}

type grant struct {
	provider, clientID, redirectURI, challenge, nonce string
	who                                               Identity
}

// Start runs the provider on a loopback port until Close. Its tokens carry instants of c. base is
// the context of its goroutines (cmd/schulkern-e2e labels them as its own).
func Start(base context.Context, c clock.Clock) (*IdP, error) {
	// httptest opens the loopback socket (one place of the release wiring listens, ci/check-listeners.sh);
	// the provider serves it itself, so its goroutines carry the labels of base.
	srv := httptest.NewUnstartedServer(nil)
	listener := srv.Listener
	p := &IdP{
		URL:          "http://" + listener.Addr().String(),
		GoogleClient: "google-" + rand.Text(), GoogleSecret: rand.Text(),
		MicrosoftClient: "microsoft-" + rand.Text(), MicrosoftSecret: rand.Text(),
		clock: c, keys: map[string]*rsa.PrivateKey{}, next: map[string]Identity{}, codes: map[string]grant{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /google/authorize", func(w http.ResponseWriter, r *http.Request) { p.authorize(w, r, oidc.Google, "") })
	mux.HandleFunc("POST /google/token", func(w http.ResponseWriter, r *http.Request) { p.token(w, r, oidc.Google) })
	mux.HandleFunc("GET /google/jwks", func(w http.ResponseWriter, _ *http.Request) { p.jwks(w, "google") })
	mux.HandleFunc("GET /{tenant}/oauth2/v2.0/authorize", func(w http.ResponseWriter, r *http.Request) {
		p.authorize(w, r, oidc.Microsoft, r.PathValue("tenant"))
	})
	mux.HandleFunc("POST /{tenant}/oauth2/v2.0/token", func(w http.ResponseWriter, r *http.Request) { p.token(w, r, oidc.Microsoft) })
	mux.HandleFunc("GET /{tenant}/discovery/v2.0/keys", func(w http.ResponseWriter, r *http.Request) { p.jwks(w, r.PathValue("tenant")) })
	p.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return base }}
	// One connection per request: nothing stays open between a test's steps.
	p.server.SetKeepAlivesEnabled(false)
	ready := make(chan struct{})
	go func() {
		// The accept loop and the connections it serves carry the labels of base (pprof), as the
		// control listener of cmd/schulkern-e2e does.
		pprof.SetGoroutineLabels(base)
		close(ready)
		_ = p.server.Serve(listener)
	}()
	<-ready
	return p, nil
}

// Close stops the provider.
func (p *IdP) Close(ctx context.Context) error { return p.server.Shutdown(ctx) }

// Google is the provider configuration an installation uses for this Google.
func (p *IdP) Google() oidc.Provider { return oidc.GoogleAt(p.URL, p.GoogleClient, p.GoogleSecret) }

// Microsoft is the configuration for this Microsoft, bound to the school's tenant.
func (p *IdP) Microsoft() oidc.Provider {
	return oidc.MicrosoftAt(p.URL, p.MicrosoftClient, p.MicrosoftSecret, SchoolTenant)
}

// SetIdentity sets who signs in at the provider (oidc.Google or oidc.Microsoft) from now on.
func (p *IdP) SetIdentity(provider string, who Identity) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next[provider] = who
}

// Verified is a pointer to b, for Identity.EmailVerified.
func Verified(b bool) *bool { return &b }

func (p *IdP) authorize(w http.ResponseWriter, r *http.Request, provider, tenant string) {
	q := r.URL.Query()
	clientID, redirect := p.GoogleClient, q.Get("redirect_uri")
	if provider == oidc.Microsoft {
		clientID = p.MicrosoftClient
		if tenant != SchoolTenant && tenant != OtherTenant {
			http.Error(w, "unknown tenant", http.StatusBadRequest)
			return
		}
	}
	target, err := url.Parse(redirect)
	if err != nil || q.Get("client_id") != clientID || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" ||
		q.Get("nonce") == "" || !strings.Contains(q.Get("scope"), "openid") {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	who, ok := p.next[provider]
	p.mu.Unlock()
	back := url.Values{}
	back.Set("state", q.Get("state"))
	if !ok || who.Deny {
		back.Set("error", "access_denied")
	} else {
		if provider == oidc.Microsoft && who.Tenant == "" {
			who.Tenant = SchoolTenant
		}
		code := rand.Text()
		p.mu.Lock()
		p.codes[code] = grant{provider: provider, clientID: clientID, redirectURI: redirect, challenge: q.Get("code_challenge"), nonce: q.Get("nonce"), who: who}
		p.mu.Unlock()
		back.Set("code", code)
	}
	target.RawQuery = back.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}

func (p *IdP) token(w http.ResponseWriter, r *http.Request, provider string) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	code := r.PostForm.Get("code")
	p.mu.Lock()
	g, ok := p.codes[code]
	delete(p.codes, code) // single use
	p.mu.Unlock()
	secret := p.GoogleSecret
	if provider == oidc.Microsoft {
		secret = p.MicrosoftSecret
	}
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !ok || g.provider != provider || r.PostForm.Get("grant_type") != "authorization_code" ||
		r.PostForm.Get("client_id") != g.clientID || subtle.ConstantTimeCompare([]byte(r.PostForm.Get("client_secret")), []byte(secret)) != 1 ||
		r.PostForm.Get("redirect_uri") != g.redirectURI || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	now := p.clock.Now()
	claims := map[string]any{
		"sub": g.who.Subject, "aud": g.clientID, "nonce": g.nonce,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	kid := "google"
	if provider == oidc.Google {
		claims["iss"] = p.URL + "/google"
		claims["email"] = g.who.Email
		if g.who.EmailVerified != nil {
			claims["email_verified"] = *g.who.EmailVerified
		}
	} else {
		kid = g.who.Tenant
		claims["iss"] = p.URL + "/" + g.who.Tenant + "/v2.0"
		claims["tid"] = g.who.Tenant
		claims["nbf"] = now.Unix()
		claims["preferred_username"] = g.who.Email
		claims["email"] = g.who.Email
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": rand.Text(), "token_type": "Bearer", "expires_in": 3600, "id_token": p.sign(kid, claims),
	})
}

// Sign returns a JWS of claims signed with the key kid ("google", a tenant), for the tests that
// hand a token to the verifier directly.
func (p *IdP) Sign(kid string, claims map[string]any) string { return p.sign(kid, claims) }

func (p *IdP) sign(kid string, claims map[string]any) string {
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": kid})
	body, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(head) + "." + base64.RawURLEncoding.EncodeToString(body)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key(kid), crypto.SHA256, digest[:])
	if err != nil {
		panic("oidctest: signing: " + err.Error())
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (p *IdP) jwks(w http.ResponseWriter, kid string) {
	if kid != "google" && kid != SchoolTenant && kid != OtherTenant {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	key := p.key(kid)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": kid,
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}})
}

// key returns the signing key of kid, made the first time it is needed.
func (p *IdP) key(kid string) *rsa.PrivateKey {
	p.keyMu.Lock()
	defer p.keyMu.Unlock()
	if k, ok := p.keys[kid]; ok {
		return k
	}
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic("oidctest: a key: " + err.Error())
	}
	p.keys[kid] = k
	return k
}
