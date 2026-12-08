package oidc

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// clockSkew is how far the provider's clock may be off: exp, nbf and iat are judged with it.
const clockSkew = 2 * time.Minute

// maxToken limits the size of an ID token that is parsed at all.
const maxToken = 16 << 10

// claims are the parts of an ID token this installation reads.
type claims struct {
	Issuer   string          `json:"iss"`
	Subject  string          `json:"sub"`
	Audience json.RawMessage `json:"aud"`
	AZP      string          `json:"azp"`
	Expires  *json.Number    `json:"exp"`
	NotBefor *json.Number    `json:"nbf"`
	IssuedAt *json.Number    `json:"iat"`
	Nonce    string          `json:"nonce"`
	Email    string          `json:"email"`
	// EmailVerified is a boolean at Google; some providers send the text "true".
	EmailVerified json.RawMessage `json:"email_verified"`
	// Microsoft: the tenant of the account, its sign-in name, and whether the domain of the email
	// is verified (optional claim; must be true when it is there).
	Tenant            string          `json:"tid"`
	PreferredUsername string          `json:"preferred_username"`
	EmailDomainVerif  json.RawMessage `json:"xms_edov"`
}

// header is the JOSE header of the token.
type header struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

// Verify checks an ID token: an RS256 signature by a key of the provider's JWKS, the issuer, the
// audience (and azp with several), exp, nbf and iat against the injected clock, the nonce of the
// attempt, and per provider: Google's email_verified; Microsoft's tenant (tid) and xms_edov. It
// returns ErrToken for every token that fails, with the reason only in the error's text (never a
// claim's value).
func (c *Client) Verify(ctx context.Context, token, nonce string) (Identity, error) {
	if len(token) > maxToken {
		return Identity{}, fmt.Errorf("%w: too long", ErrToken)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Identity{}, fmt.Errorf("%w: not a JWS", ErrToken)
	}
	var h header
	if err := decodePart(parts[0], &h); err != nil {
		return Identity{}, fmt.Errorf("%w: header", ErrToken)
	}
	// Only RS256: Google and Microsoft sign with it; "none" and HMAC never pass.
	if h.Alg != "RS256" || h.Kid == "" {
		return Identity{}, fmt.Errorf("%w: algorithm", ErrToken)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Identity{}, fmt.Errorf("%w: signature encoding", ErrToken)
	}
	key, err := c.keys.key(ctx, c, h.Kid)
	if err != nil {
		return Identity{}, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return Identity{}, fmt.Errorf("%w: signature", ErrToken)
	}
	var cl claims
	if err := decodePart(parts[1], &cl); err != nil {
		return Identity{}, fmt.Errorf("%w: claims", ErrToken)
	}
	if err := c.check(cl, nonce); err != nil {
		return Identity{}, err
	}
	return c.identityOf(cl)
}

// check judges the claims every provider shares.
func (c *Client) check(cl claims, nonce string) error {
	p := c.provider
	if !slices.Contains(p.Issuers, cl.Issuer) {
		return fmt.Errorf("%w: issuer", ErrToken)
	}
	if cl.Subject == "" || len(cl.Subject) > 255 {
		return fmt.Errorf("%w: subject", ErrToken)
	}
	audiences, ok := audienceOf(cl.Audience)
	if !ok || !slices.Contains(audiences, p.ClientID) {
		return fmt.Errorf("%w: audience", ErrToken)
	}
	if len(audiences) > 1 && cl.AZP != p.ClientID {
		return fmt.Errorf("%w: authorized party", ErrToken)
	}
	now := c.clock.Now()
	exp, ok := instant(cl.Expires)
	if !ok || !now.Before(exp.Add(clockSkew)) {
		return fmt.Errorf("%w: expired", ErrToken)
	}
	iat, ok := instant(cl.IssuedAt)
	if !ok || iat.After(now.Add(clockSkew)) {
		return fmt.Errorf("%w: issued in the future", ErrToken)
	}
	if cl.NotBefor != nil {
		nbf, ok := instant(cl.NotBefor)
		if !ok || nbf.After(now.Add(clockSkew)) {
			return fmt.Errorf("%w: not yet valid", ErrToken)
		}
	}
	if nonce == "" || subtle.ConstantTimeCompare([]byte(cl.Nonce), []byte(nonce)) != 1 {
		return fmt.Errorf("%w: nonce", ErrToken)
	}
	return nil
}

// identityOf applies the provider's own rules and returns who signed in.
func (c *Client) identityOf(cl claims) (Identity, error) {
	switch c.provider.Name {
	case Google:
		// Only a verified address may be linked (AUTH-AND-SECURITY §1).
		if !truthy(cl.EmailVerified) || cl.Email == "" {
			return Identity{}, fmt.Errorf("%w: email not verified", ErrToken)
		}
		return Identity{Subject: cl.Subject, Email: strings.ToLower(strings.TrimSpace(cl.Email))}, nil
	case Microsoft:
		// Entra ID has no reliable email_verified: the account must belong to the school's tenant,
		// whose administrators own its addresses. xms_edov, when sent, must be true.
		if c.provider.Tenant == "" || subtle.ConstantTimeCompare([]byte(cl.Tenant), []byte(c.provider.Tenant)) != 1 {
			return Identity{}, fmt.Errorf("%w: tenant", ErrToken)
		}
		if len(cl.EmailDomainVerif) > 0 && !truthy(cl.EmailDomainVerif) {
			return Identity{}, fmt.Errorf("%w: email domain not verified", ErrToken)
		}
		email := cl.Email
		if email == "" {
			email = cl.PreferredUsername
		}
		if email == "" {
			return Identity{}, fmt.Errorf("%w: no address", ErrToken)
		}
		return Identity{Subject: cl.Subject, Email: strings.ToLower(strings.TrimSpace(email))}, nil
	}
	return Identity{}, fmt.Errorf("%w: unknown provider", ErrToken)
}

// truthy reads a boolean claim that may also come as the text "true".
func truthy(raw json.RawMessage) bool {
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	var s string
	return json.Unmarshal(raw, &s) == nil && strings.EqualFold(s, "true")
}

// audienceOf reads aud, a string or a list of strings.
func audienceOf(raw json.RawMessage) ([]string, bool) {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}, one != ""
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil && len(many) > 0 {
		return many, true
	}
	return nil, false
}

// instant reads a NumericDate (seconds since 1970).
func instant(n *json.Number) (time.Time, bool) {
	if n == nil {
		return time.Time{}, false
	}
	f, err := n.Float64()
	if err != nil || f <= 0 {
		return time.Time{}, false
	}
	return time.Unix(int64(f), 0), true
}

func decodePart(part string, v any) error {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	return dec.Decode(v)
}

// keySet caches the provider's signing keys by kid. An unknown kid fetches the set again (the
// provider rotated its keys), at most once per refetchGap, so tokens with made-up kids cannot make
// this installation hammer the provider.
type keySet struct {
	url       string
	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time
}

// refetchGap is the shortest time between two fetches of the key set; keysKept is how long a set
// is used before it is fetched again anyway.
const (
	refetchGap = time.Minute
	keysKept   = 24 * time.Hour
)

func (s *keySet) key(ctx context.Context, c *Client, kid string) (*rsa.PublicKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := c.clock.Now()
	if k, ok := s.keys[kid]; ok && now.Sub(s.fetchedAt) < keysKept {
		return k, nil
	}
	if s.keys != nil && now.Sub(s.fetchedAt) < refetchGap && now.Sub(s.fetchedAt) >= 0 {
		return nil, fmt.Errorf("%w: unknown key", ErrToken)
	}
	keys, err := c.fetchKeys(ctx)
	if err != nil {
		return nil, err
	}
	s.keys, s.fetchedAt = keys, now
	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("%w: unknown key", ErrToken)
}

// errKeys means the key set could not be fetched or read.
var errKeys = errors.New("oidc: the provider's keys are not available")

func (c *Client) fetchKeys(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.provider.JWKSURL, nil)
	if err != nil {
		return nil, errKeys
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errKeys
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil || res.StatusCode != http.StatusOK {
		return nil, errKeys
	}
	var set struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			Use string `json:"use"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, errKeys
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" || k.Kid == "" || (k.Use != "" && k.Use != "sig") {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if pub.N.BitLen() < 2048 {
			continue
		}
		keys[k.Kid] = pub
	}
	return keys, nil
}
