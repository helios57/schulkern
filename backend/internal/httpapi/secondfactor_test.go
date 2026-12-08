package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// testKeys are the field keys of one test: generated, never from the repository.
func testKeys(t *testing.T) *crypto.Keys {
	t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

type staffSession struct {
	cookies []*http.Cookie
	secret  string
	codes   []string
}

// code is the code the app shows now (the site's clock).
func (s *site) code(secret string) string {
	s.t.Helper()
	code, err := auth.TOTPCode(secret, s.clock.Now())
	if err != nil {
		s.t.Fatal(err)
	}
	return code
}

// state is what GET /auth/session says about the session.
func (s *site) state(cookies []*http.Cookie) string {
	s.t.Helper()
	res := s.do("GET", "/auth/session", "", cookies)
	if res.StatusCode != http.StatusOK {
		s.t.Fatalf("GET /auth/session: %d", res.StatusCode)
	}
	return decode[person](s.t, res).State
}

// fullStaff signs a staff member in and sets up the second factor over HTTP, as the set-up page
// does (UJ-01.S8).
func (s *site) fullStaff(p seed.Person) staffSession {
	s.t.Helper()
	cookies := s.signIn(p)
	res := s.do("POST", "/auth/totp/setup", "", cookies)
	if res.StatusCode != http.StatusOK {
		s.t.Fatalf("setup: %d %s", res.StatusCode, text(s.t, res))
	}
	setup := decode[setupAnswer](s.t, res)
	res = s.do("POST", "/auth/totp/activate", `{"code":"`+s.code(setup.Secret)+`"}`, cookies)
	if res.StatusCode != http.StatusOK {
		s.t.Fatalf("activate: %d %s", res.StatusCode, text(s.t, res))
	}
	codes := decode[struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}](s.t, res).RecoveryCodes
	return staffSession{cookies: cookies, secret: setup.Secret, codes: codes}
}

func TestSecondFactor_setUpOverHTTP(t *testing.T) {
	s := newSite(t)
	for _, path := range []string{"/auth/totp/setup", "/auth/totp/activate", "/auth/totp/verify", "/auth/recovery/verify"} {
		if res := s.do("POST", path, `{"code":"123456"}`, nil); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", path, res.StatusCode)
		}
	}
	if res := s.do("GET", "/auth/totp/qr.svg", "", nil); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("qr.svg without a session: %d", res.StatusCode)
	}

	// UJ-01.S3: the sign-in link leaves Karin in MFA_SETUP_REQUIRED, without a socket.
	cookies := s.signIn(seed.Karin)
	if got := s.state(cookies); got != "MFA_SETUP_REQUIRED" {
		t.Fatalf("state %q", got)
	}
	if code, _ := s.ticket(cookies); code != http.StatusForbidden {
		t.Fatalf("ws-ticket before the set-up: %d, want 403", code)
	}
	if res := s.do("GET", "/auth/totp/qr.svg", "", cookies); res.StatusCode != http.StatusNotFound {
		t.Fatalf("qr.svg before the set-up began: %d", res.StatusCode)
	}

	res := s.do("POST", "/auth/totp/setup", "", cookies)
	setup := decode[setupAnswer](t, res)
	if res.StatusCode != http.StatusOK || setup.Issuer != seed.SchoolName || setup.Account != seed.Karin.Email || len(setup.Secret) != 39 {
		t.Fatalf("setup: %d %+v", res.StatusCode, setup)
	}
	res = s.do("GET", "/auth/totp/qr.svg", "", cookies)
	if svg := text(t, res); res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/svg+xml" ||
		res.Header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(svg, "<svg ") {
		t.Fatalf("qr.svg: %d %s %.40s", res.StatusCode, res.Header, svg)
	}

	if res := s.do("POST", "/auth/totp/activate", `{"code":"000000"}`, cookies); res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("a wrong code: %d", res.StatusCode)
	}
	if res := s.do("POST", "/auth/totp/activate", `{"code":`, cookies); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("a broken body: %d", res.StatusCode)
	}
	if res := s.do("POST", "/auth/totp/verify", `{"code":"000000"}`, cookies); res.StatusCode != http.StatusConflict {
		t.Fatalf("verify during the set-up: %d, want 409", res.StatusCode)
	}
	res = s.do("POST", "/auth/totp/activate", `{"code":"`+s.code(setup.Secret)+`"}`, cookies)
	codes := decode[struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}](t, res).RecoveryCodes
	if res.StatusCode != http.StatusOK || len(codes) != 10 {
		t.Fatalf("activate: %d, %d codes", res.StatusCode, len(codes))
	}
	if got := s.state(cookies); got != "FULL" {
		t.Fatalf("after the set-up: %q", got)
	}
	if code, _ := s.ticket(cookies); code != http.StatusOK {
		t.Fatalf("ws-ticket after the set-up: %d", code)
	}
	if res := s.do("POST", "/auth/totp/setup", "", cookies); res.StatusCode != http.StatusConflict {
		t.Fatalf("a second set-up: %d", res.StatusCode)
	}
	if res := s.do("GET", "/auth/totp/qr.svg", "", cookies); res.StatusCode != http.StatusNotFound {
		t.Fatalf("qr.svg after the set-up: %d", res.StatusCode)
	}
}

func TestSecondFactor_signInWithTheCodeOrARecoveryCode(t *testing.T) {
	s := newSite(t)
	karin := s.fullStaff(seed.Karin)

	s.clock.Advance(30 * time.Second)
	cookies := s.signIn(seed.Karin)
	if got := s.state(cookies); got != "MFA_REQUIRED" {
		t.Fatalf("state %q", got)
	}
	if code, _ := s.ticket(cookies); code != http.StatusForbidden {
		t.Fatalf("ws-ticket without the code: %d", code)
	}
	code := s.code(karin.secret)
	res := s.do("POST", "/auth/totp/verify", `{"code":"`+code+`"}`, cookies)
	if who := decode[person](t, res); res.StatusCode != http.StatusOK || who.State != "FULL" || who.Email != seed.Karin.Email {
		t.Fatalf("verify: %d %+v", res.StatusCode, who)
	}
	if c, _ := s.ticket(cookies); c != http.StatusOK {
		t.Fatalf("ws-ticket after the code: %d", c)
	}
	// The same code on another device in the same step: refused (UJ-01.E5).
	other := s.signIn(seed.Karin)
	if res := s.do("POST", "/auth/totp/verify", `{"code":"`+code+`"}`, other); res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("a replayed code: %d", res.StatusCode)
	}
	if res := s.do("POST", "/auth/recovery/verify", `{"code":"`+karin.codes[0]+`"}`, other); res.StatusCode != http.StatusOK {
		t.Fatalf("a recovery code: %d", res.StatusCode)
	}
	if got := s.state(other); got != "FULL" {
		t.Fatalf("after the recovery code: %q", got)
	}
}

// UJ-01.E9: every attempt counts against the account; after CodeLimit in the window, also a right
// code is refused until the window has moved on.
func TestSecondFactor_attemptsAreLimitedPerAccount(t *testing.T) {
	s := newSite(t)
	karin := s.fullStaff(seed.Karin) // the activation is attempt 1
	s.clock.Advance(30 * time.Second)
	cookies := s.signIn(seed.Karin)
	for i := 2; i <= CodeLimit; i++ {
		if res := s.do("POST", "/auth/totp/verify", `{"code":"000000"}`, cookies); res.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("attempt %d: %d", i, res.StatusCode)
		}
	}
	res := s.do("POST", "/auth/totp/verify", `{"code":"`+s.code(karin.secret)+`"}`, cookies)
	answer := decode[struct {
		Error  string `json:"error"`
		NextAt string `json:"next_at"`
	}](t, res)
	if res.StatusCode != http.StatusTooManyRequests || answer.Error != "too_many" || answer.NextAt != hm(testfx.FixtureStart().Add(CodeWindow)) {
		t.Fatalf("attempt %d: %d %+v", CodeLimit+1, res.StatusCode, answer)
	}
	// Another account is not affected.
	mirjamFree := s.do("POST", "/auth/totp/verify", `{"code":"000000"}`, s.signIn(seed.Mirjam))
	if mirjamFree.StatusCode != http.StatusConflict {
		t.Fatalf("Mirjam's session (no second factor) is judged by its state, not Karin's limit: %d", mirjamFree.StatusCode)
	}
	// After the window (the session has run out meanwhile: a new sign-in) the code works again.
	s.clock.Advance(CodeWindow)
	if res := s.do("POST", "/auth/totp/verify", `{"code":"`+s.code(karin.secret)+`"}`, s.signIn(seed.Karin)); res.StatusCode != http.StatusOK {
		t.Fatalf("after the window: %d", res.StatusCode)
	}
}

// UJ-11.S12: a password typed to set up a second factor from an older session is a guess like a
// code: it counts against the account's attempts, and after CodeLimit the set-up is refused
// before the password is checked. A set-up without a password counts nothing.
func TestSecondFactor_aTypedPasswordCountsAsAnAttempt(t *testing.T) {
	s := newSite(t)
	cookies := s.signIn(seed.Mirjam)
	for range CodeLimit + 2 {
		if res := s.do("POST", "/auth/totp/setup", `{}`, cookies); res.StatusCode != http.StatusOK {
			t.Fatalf("a fresh set-up: %d", res.StatusCode)
		}
	}
	s.clock.Advance(auth.RecentSignIn + time.Minute)
	for i := 1; i <= CodeLimit; i++ {
		if res := s.do("POST", "/auth/totp/setup", `{"current":"Waldweg-Acht-15"}`, cookies); res.StatusCode != http.StatusConflict {
			t.Fatalf("guess %d: %d", i, res.StatusCode)
		}
	}
	if res := s.do("POST", "/auth/totp/setup", `{"current":"Waldweg-Acht-15"}`, cookies); res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("guess %d: %d", CodeLimit+1, res.StatusCode)
	}
}
