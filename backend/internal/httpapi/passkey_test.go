package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/passkeytest"
)

// begin starts a ceremony and returns its options and token.
func (s *site) begin(path, body string, cookies []*http.Cookie) ceremonyAnswer {
	s.t.Helper()
	res := s.do("POST", path, body, cookies)
	if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" {
		s.t.Fatalf("%s: %d %s", path, res.StatusCode, text(s.t, res))
	}
	return decode[ceremonyAnswer](s.t, res)
}

func finish(token, label string, credential []byte) string {
	body := map[string]any{"token": token, "credential": json.RawMessage(credential)}
	if label != "" {
		body["label"] = label
	}
	raw, _ := json.Marshal(body)
	return string(raw)
}

// refused checks a refusal: its status and its code.
func (s *site) refused(res *http.Response, status int, code string) {
	s.t.Helper()
	if got := decode[problem](s.t, res); res.StatusCode != status || got.Error != code {
		s.t.Errorf("%d %q, want %d %q", res.StatusCode, got.Error, status, code)
	}
}

// UJ-11.S18, E5 over HTTP: a staff member sets up her second factor with a passkey, signs in with it, confirms a
// later sign-in and is refused where the engine refuses.
func TestPasskey_overHTTP(t *testing.T) {
	s := newSite(t)
	device := passkeytest.New(t, "https://schule.example.ch", "schule.example.ch")
	paths := []string{"/auth/passkey/begin", "/auth/passkey/finish", "/auth/passkey/verify/begin", "/auth/passkey/verify/finish"}
	for _, path := range paths {
		s.refused(s.do("POST", path, "{}", nil), http.StatusUnauthorized, "no_session")
	}
	karin := s.signIn(seed.Karin)
	s.refused(s.do("POST", "/auth/passkey/verify/begin", "{}", karin), http.StatusConflict, "wrong_state")
	s.refused(s.do("POST", "/auth/passkey/begin", "{", karin), http.StatusBadRequest, "bad_request")
	c := s.begin("/auth/passkey/begin", "{}", karin)
	s.refused(s.do("POST", "/auth/passkey/finish", `{"token":"x"}`, karin), http.StatusBadRequest, "bad_request")
	made := device.Create(c.Options)
	s.refused(s.do("POST", "/auth/passkey/finish", finish(c.Token, "", made), karin), http.StatusUnprocessableEntity, "label")
	res := s.do("POST", "/auth/passkey/finish", finish(c.Token, "Laptop", made), karin)
	codes := decode[struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}](t, res).RecoveryCodes
	if res.StatusCode != http.StatusOK || len(codes) != auth.RecoveryCodes || s.state(karin) != "FULL" {
		t.Fatalf("the set-up with a passkey: %d, %d codes, %s", res.StatusCode, len(codes), s.state(karin))
	}
	who := decode[person](t, s.do("GET", "/auth/session", "", karin))
	if len(who.Factors) != 1 || who.Factors[0] != "PASSKEY" {
		t.Fatalf("factors %v", who.Factors)
	}

	c = s.begin("/auth/passkey/sign-in/begin", "{}", nil)
	res = s.do("POST", "/auth/passkey/sign-in/finish", finish(c.Token, "", device.Get(c.Options)), nil)
	if res.StatusCode != http.StatusOK || len(res.Cookies()) != 2 || decode[person](t, res).State != "FULL" {
		t.Fatalf("the sign-in: %d with %d cookies", res.StatusCode, len(res.Cookies()))
	}
	// On a shared tablet she has a short session from the start, as with every other way to sign in (UJ-11.S6).
	tablet := s.tablet()
	shared := s.begin("/auth/passkey/sign-in/begin", "{}", tablet)
	if p := decode[person](t, s.do("POST", "/auth/passkey/sign-in/finish", finish(shared.Token, "", device.Get(shared.Options)), tablet)); p.IdleMinutes == 0 {
		t.Errorf("a long session on a shared tablet: %+v", p)
	}
	res = s.do("POST", "/auth/passkey/sign-in/finish", finish(c.Token, "", device.Get(c.Options)), nil)
	if len(res.Cookies()) != 0 {
		t.Error("a refused sign-in sets cookies")
	}
	s.refused(res, http.StatusUnauthorized, "expired")
	c = s.begin("/auth/passkey/sign-in/begin", "{}", nil)
	stranger := passkeytest.New(t, "https://schule.example.ch", "schule.example.ch")
	stranger.Create(c.Options)
	s.refused(s.do("POST", "/auth/passkey/sign-in/finish", finish(c.Token, "", stranger.Get(c.Options)), nil), http.StatusUnauthorized, "invalid_credentials")
	s.refused(s.do("POST", "/auth/passkey/sign-in/finish", `{"token":""}`, nil), http.StatusBadRequest, "bad_request")

	next := s.signIn(seed.Karin)
	if got := s.state(next); got != "MFA_REQUIRED" {
		t.Fatalf("the next sign-in link: %s", got)
	}
	s.refused(s.do("POST", "/auth/passkey/begin", "{}", next), http.StatusConflict, "wrong_state")
	c = s.begin("/auth/passkey/verify/begin", "{}", next)
	s.refused(s.do("POST", "/auth/passkey/verify/finish", `{}`, next), http.StatusBadRequest, "bad_request")
	s.refused(s.do("POST", "/auth/passkey/verify/finish", finish("", "", device.Get(c.Options)), next), http.StatusUnprocessableEntity, "expired")
	res = s.do("POST", "/auth/passkey/verify/finish", finish(c.Token, "", device.Get(c.Options)), next)
	if res.StatusCode != http.StatusOK || decode[person](t, res).State != "FULL" || s.state(next) != "FULL" {
		t.Fatalf("the second factor: %d, %s", res.StatusCode, s.state(next))
	}

	// Eleven minutes later both set-ups ask for the factor, and the QR code of the app shows nothing.
	s.clock.Advance(11 * time.Minute)
	s.refused(s.do("POST", "/auth/passkey/begin", "{}", next), http.StatusForbidden, "step_up_required")
	s.refused(s.do("POST", "/auth/totp/setup", "{}", next), http.StatusForbidden, "step_up_required")
	s.refused(s.do("GET", "/auth/totp/qr.svg", "", next), http.StatusNotFound, "no_setup")
}

// A guardian: a passkey that was not verified is refused, an older session signs in again, and the ceremonies of an account and of the installation have a limit.
func TestPasskey_refusalsAndLimits(t *testing.T) {
	s := newSite(t)
	mirjam := s.signIn(seed.Mirjam)
	c := s.begin("/auth/passkey/begin", "{}", mirjam)
	unverified := passkeytest.New(t, "https://schule.example.ch", "schule.example.ch")
	unverified.Verified = false
	s.refused(s.do("POST", "/auth/passkey/finish", finish(c.Token, "iPad", unverified.Create(c.Options)), mirjam), http.StatusUnprocessableEntity, "refused")

	s.clock.Advance(11 * time.Minute)
	s.refused(s.do("POST", "/auth/passkey/begin", "{}", mirjam), http.StatusForbidden, "sign_in_again")

	fresh := s.signIn(seed.Mirjam)
	limited := false
	for range passkeySessionLimit {
		if res := s.do("POST", "/auth/passkey/begin", "{}", fresh); res.StatusCode == http.StatusTooManyRequests {
			limited = strings.Contains(text(t, res), "next_at")
			break
		}
	}
	if !limited {
		t.Error("an account starts ceremonies without a limit")
	}
	last := 0
	for range passkeyStartLimit + 1 {
		last = s.do("POST", "/auth/passkey/sign-in/begin", "{}", nil).StatusCode
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("sign-in %d of a minute: %d", passkeyStartLimit+1, last)
	}
	s.pool.Close()
	s.clock.Advance(time.Minute)
	s.refused(s.do("POST", "/auth/passkey/sign-in/begin", "{}", nil), http.StatusInternalServerError, "internal")
	s.refused(s.do("POST", "/auth/passkey/sign-in/finish", finish(strings.Repeat("a", 43), "", []byte("{}")), nil), http.StatusInternalServerError, "internal")
}

// Every refusal of the engine has a status and a code of its own.
func TestAnswerPasskey(t *testing.T) {
	s := newSite(t)
	a := &authAPI{auth: s.sessions, clock: s.clock}
	for err, want := range map[error]struct {
		status int
		code   string
	}{
		auth.ErrNoPasskeys:      {http.StatusNotFound, "no_passkeys"},
		auth.ErrDemoSession:     {http.StatusForbidden, "demo"},
		auth.ErrPasskeyKnown:    {http.StatusConflict, "known"},
		auth.ErrTooManyPasskeys: {http.StatusConflict, "too_many"},
		auth.ErrNoSession:       {http.StatusUnauthorized, "no_session"},
	} {
		rec := httptest.NewRecorder()
		a.answerPasskey(rec, nil, err, "test")
		s.refused(rec.Result(), want.status, want.code)
	}
}
