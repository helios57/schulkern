// Package oidc is the provider side of the sign-in with Google and Microsoft (AUTH-AND-SECURITY §1;
// UJ-01.S2, S7, E1, E10): the authorization URL with PKCE S256, the code exchange and the
// verification of the ID token against the provider's JWKS, all on the standard library (no
// coreos/go-oidc, no golang-jwt, AGENTS.md §4). The state, the nonce and the PKCE verifier live in
// PostgreSQL (internal/core/auth, oauth.go); this package holds no state but the cached keys.
//
// Ported from lernja-identity/internal/handlers/oauth.go (generatePKCE, the provider configs, the
// strict email_verified reading). Changed: the identity comes from the ID token, verified here,
// not from the userinfo endpoint; Microsoft is bound to one tenant (issuer and tid), because its
// tokens carry no reliable email_verified; every instant comes from the injected clock.
package oidc

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
)

// The providers by name, as they are stored (auth_oauth_links.provider) and as they appear in URLs
// in lower case (/auth/oauth/google/start).
const (
	Google    = "GOOGLE"
	Microsoft = "MICROSOFT"
)

// Provider is one configured identity provider: the client the school registered there and where
// its endpoints are.
type Provider struct {
	// Name is Google or Microsoft.
	Name         string
	ClientID     string
	ClientSecret string
	AuthURL      string
	TokenURL     string
	JWKSURL      string
	// Issuers are the iss values an ID token may carry (Google has two spellings).
	Issuers []string
	// Tenant is the school's Microsoft tenant (the tid claim); empty for Google.
	Tenant string
}

// The real endpoints. Google: https://accounts.google.com/.well-known/openid-configuration;
// Microsoft: https://login.microsoftonline.com/{tenant}/v2.0/.well-known/openid-configuration.
const (
	googleBase    = "https://accounts.google.com"
	microsoftBase = "https://login.microsoftonline.com"
)

// GoogleProvider is Google with the school's client.
func GoogleProvider(clientID, secret string) Provider {
	return Provider{
		Name: Google, ClientID: clientID, ClientSecret: secret,
		AuthURL:  googleBase + "/o/oauth2/v2/auth",
		TokenURL: "https://oauth2.googleapis.com/token",
		JWKSURL:  "https://www.googleapis.com/oauth2/v3/certs",
		Issuers:  []string{googleBase, "accounts.google.com"},
	}
}

// MicrosoftProvider is Microsoft Entra ID with the school's client, bound to the school's tenant.
func MicrosoftProvider(clientID, secret, tenant string) Provider {
	return MicrosoftAt(microsoftBase, clientID, secret, tenant)
}

// MicrosoftAt is Microsoft with its endpoints under base (the local test provider of the journey
// runs; the real one is MicrosoftProvider).
func MicrosoftAt(base, clientID, secret, tenant string) Provider {
	t := base + "/" + url.PathEscape(tenant)
	return Provider{
		Name: Microsoft, ClientID: clientID, ClientSecret: secret, Tenant: tenant,
		AuthURL:  t + "/oauth2/v2.0/authorize",
		TokenURL: t + "/oauth2/v2.0/token",
		JWKSURL:  t + "/discovery/v2.0/keys",
		Issuers:  []string{t + "/v2.0"},
	}
}

// GoogleAt is Google with its endpoints under base (the local test provider of the journey runs).
func GoogleAt(base, clientID, secret string) Provider {
	g := base + "/google"
	return Provider{
		Name: Google, ClientID: clientID, ClientSecret: secret,
		AuthURL: g + "/authorize", TokenURL: g + "/token", JWKSURL: g + "/jwks",
		Issuers: []string{g},
	}
}

// ValidTenant reports whether text can be a tenant ID: letters, digits and dashes, and none of
// Microsoft's shared endpoints, which would let every tenant in.
func ValidTenant(text string) bool {
	switch strings.ToLower(text) {
	case "", "common", "organizations", "consumers":
		return false
	}
	for _, c := range text {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return len(text) <= 64
}

// Identity is what a verified ID token says about the person.
type Identity struct {
	// Subject is the provider's stable ID of the account (sub); the link is stored on it.
	Subject string
	// Email is the address the token names, in lower case: Google's email (only when verified),
	// Microsoft's email or else preferred_username.
	Email string
}

// Errors of a sign-in that did not go through. None of them tells the person more than "it did
// not work" or "not invited".
var (
	// ErrToken means the ID token is not one this installation accepts: signature, issuer,
	// audience, time, nonce, tenant or a missing or unverified address.
	ErrToken = errors.New("oidc: the ID token is not valid")
	// ErrExchange means the provider did not hand out tokens for the code.
	ErrExchange = errors.New("oidc: the code exchange failed")
)

// Client talks to one provider.
type Client struct {
	provider Provider
	http     *http.Client
	clock    clock.Clock
	keys     *keySet
}

// NewClient returns the client of a provider. httpClient may be nil: then a client without
// keep-alive connections (a sign-in makes one or two requests) and a 10 s limit per request.
func NewClient(p Provider, httpClient *http.Client, c clock.Clock) *Client {
	if httpClient == nil {
		httpClient = &http.Client{
			Transport: &http.Transport{DisableKeepAlives: true, Proxy: http.ProxyFromEnvironment},
			// A provider never redirects its token or key endpoint.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return &Client{provider: p, http: httpClient, clock: c, keys: &keySet{url: p.JWKSURL}}
}

// Provider returns the provider's configuration.
func (c *Client) Provider() Provider { return c.provider }

// requestTimeout limits each request to the provider.
const requestTimeout = 10 * time.Second

// maxBody limits what is read of an answer of the provider.
const maxBody = 256 << 10

// AuthorizationURL is where the browser goes to sign in: the code flow with PKCE S256, the state
// and the nonce of this attempt.
func (c *Client) AuthorizationURL(redirectURI, state, nonce, verifier string) string {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", c.provider.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", Challenge(verifier))
	q.Set("code_challenge_method", "S256")
	if c.provider.Name == Google {
		// The person picks the account every time: a shared computer offers no silent sign-in.
		q.Set("prompt", "select_account")
	} else {
		q.Set("response_mode", "query")
		q.Set("prompt", "select_account")
	}
	sep := "?"
	if strings.Contains(c.provider.AuthURL, "?") {
		sep = "&"
	}
	return c.provider.AuthURL + sep + q.Encode()
}

// Challenge is the PKCE S256 challenge of a verifier (RFC 7636 §4.2).
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Exchange trades the code for the tokens (with the PKCE verifier and the client secret) and
// returns the verified identity of the ID token.
func (c *Client) Exchange(ctx context.Context, code, redirectURI, verifier, nonce string) (Identity, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", c.provider.ClientID)
	form.Set("client_secret", c.provider.ClientSecret)
	form.Set("code_verifier", verifier)
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.provider.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %v", ErrExchange, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: the provider is not reachable", ErrExchange)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil || res.StatusCode != http.StatusOK {
		// The answer may name the code or the client: never its text.
		return Identity{}, fmt.Errorf("%w: status %d", ErrExchange, res.StatusCode)
	}
	var tokens struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tokens); err != nil || tokens.IDToken == "" {
		return Identity{}, fmt.Errorf("%w: no ID token", ErrExchange)
	}
	return c.Verify(ctx, tokens.IDToken, nonce)
}
