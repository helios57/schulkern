//go:build e2e

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// The password sign-in of slice 1C.1 on the test build: real sessions, the lockout on the
// server's clock, the school's NAT as forged forwarding headers.

// setPassword sets the password of the cookies' session (POST /auth/password).
func (h *harness) setPassword(cookies []*http.Cookie, password string) {
	h.t.Helper()
	if res := h.post("/auth/password", `{"password":"`+password+`"}`, cookies); res.StatusCode != http.StatusNoContent {
		h.t.Fatalf("POST /auth/password: %d", res.StatusCode)
	}
}

// passwordSignIn tries a password from a client address of the school's network: the status, the
// error and the next_at of the answer, and the state of a session it opened.
func (h *harness) passwordSignIn(p seed.Person, password, from string) (code int, problem, nextAt, state string) {
	h.t.Helper()
	res := h.post("/auth/password/sign-in", `{"email":"`+p.Email+`","password":"`+password+`"}`, nil,
		"X-Forwarded-For", from, "X-Real-IP", from)
	var answer struct {
		Error  string `json:"error"`
		NextAt string `json:"next_at"`
		State  string `json:"state"`
	}
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		h.t.Fatalf("sign-in answer: %d %v", res.StatusCode, err)
	}
	return res.StatusCode, answer.Error, answer.NextAt, answer.State
}

// @UJ-11.E3
func TestPassword_wrongGuessesFromThreeAddressesLockOnlyThatAccount(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	const andrea, lukas = "Rosenweg-14-Fribourg", "Holzwerkstatt-2027"
	h.setPassword(h.fullSession(seed.Andrea), andrea)
	h.setPassword(h.fullSession(seed.Lukas), lukas)
	nat := []string{"192.0.2.10", "192.0.2.11", "192.0.2.12"}

	// Five wrong passwords for Andrea from three computers behind the school's NAT.
	start := h.now()
	for i := range 5 {
		code, problem, nextAt, _ := h.passwordSignIn(seed.Andrea, "falsch-"+andrea, nat[i%3])
		switch {
		case i < 4 && (code != http.StatusUnauthorized || problem != "invalid_credentials"):
			t.Fatalf("wrong password %d: %d %q, want 401 invalid_credentials", i+1, code, problem)
		case i == 4 && (code != http.StatusTooManyRequests || problem != "locked"):
			t.Fatalf("the fifth wrong password: %d %q, want 429 locked", code, problem)
		case i == 4:
			if at, err := time.Parse(time.RFC3339, nextAt); err != nil || !at.Equal(start.Add(time.Minute)) {
				t.Fatalf("next_at %q, want a minute after %s", nextAt, start)
			}
		}
	}
	// Her account is locked from every address, also with the right password.
	for _, from := range nat {
		if code, problem, _, _ := h.passwordSignIn(seed.Andrea, andrea, from); code != http.StatusTooManyRequests || problem != "locked" {
			t.Fatalf("Andrea's right password from %s during the lockout: %d %q", from, code, problem)
		}
	}
	// Lukas, on the same addresses, is unaffected: a wrong guess is only wrong, the right password
	// signs him in, and as staff he is asked for his second factor next.
	if code, problem, _, _ := h.passwordSignIn(seed.Lukas, "falsch-"+lukas, nat[0]); code != http.StatusUnauthorized || problem != "invalid_credentials" {
		t.Fatalf("Lukas' wrong guess: %d %q", code, problem)
	}
	if code, _, _, state := h.passwordSignIn(seed.Lukas, lukas, nat[0]); code != http.StatusOK || state != "MFA_REQUIRED" {
		t.Fatalf("Lukas from the same address: %d %q, want 200 MFA_REQUIRED", code, state)
	}

	// A minute later on the server's clock, Andrea signs in again.
	h.call("POST", "/clock", `{"advance":"1m"}`)
	if code, _, _, state := h.passwordSignIn(seed.Andrea, andrea, nat[2]); code != http.StatusOK || state != "MFA_REQUIRED" {
		t.Fatalf("Andrea after the lockout: %d %q, want 200 MFA_REQUIRED", code, state)
	}
}

// 24 sign-ins at once on the real binary: every answer is a sign-in, a refusal, a lockout or a 503
// with Retry-After when every Argon2id slot stayed taken for passwords.SlotWait; the server keeps
// answering afterwards.
func TestPassword_twentyFourConcurrentSignInsAllGetAnAnswer(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	const right = "Holzwerkstatt-2027"
	h.setPassword(h.fullSession(seed.Mirjam), right)
	var wg sync.WaitGroup
	type answer struct {
		code       int
		retryAfter string
	}
	answers := make([]answer, 24)
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := `{"email":"` + seed.Mirjam.Email + `","password":"` + right + `"}`
			if i%2 == 1 {
				body = `{"email":"fremd@example.ch","password":"falsch-` + right + `"}`
			}
			req, _ := http.NewRequest("POST", h.ready.URL+"/auth/password/sign-in", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			res.Body.Close()
			answers[i] = answer{res.StatusCode, res.Header.Get("Retry-After")}
		}()
	}
	wg.Wait()
	for i, a := range answers {
		switch {
		case a.code == http.StatusServiceUnavailable && a.retryAfter == "2":
		case i%2 == 0 && a.code == http.StatusOK:
		case i%2 == 1 && (a.code == http.StatusUnauthorized || a.code == http.StatusTooManyRequests):
		default:
			t.Errorf("request %d: %d (Retry-After %q)", i, a.code, a.retryAfter)
		}
	}
	if code, _, _, _ := h.passwordSignIn(seed.Mirjam, right, "192.0.2.10"); code != http.StatusOK {
		t.Fatalf("after the burst: %d", code)
	}
}
