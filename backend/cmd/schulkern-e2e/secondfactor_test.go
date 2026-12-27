//go:build e2e

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The second factor of staff on the test build (slice K5): a person signs in for real and enters
// codes computed from the server's clock, as the authenticator app on a phone would show them.

// now is the instant of the server's clock.
func (h *harness) now() time.Time {
	h.t.Helper()
	code, body := h.call("GET", "/clock", "")
	var answer struct{ Now time.Time }
	if code != http.StatusOK || json.Unmarshal([]byte(body), &answer) != nil {
		h.t.Fatalf("/clock: %d %s", code, body)
	}
	return answer.Now
}

// totp is the code an authenticator app shows now for secret.
func (h *harness) totp(secret string) string {
	h.t.Helper()
	code, err := auth.TOTPCode(secret, h.now())
	if err != nil {
		h.t.Fatal(err)
	}
	return code
}

// sessionState is what GET /auth/session says about the session of the cookies.
func (h *harness) sessionState(cookies []*http.Cookie) string {
	h.t.Helper()
	req, _ := http.NewRequest("GET", h.ready.URL+"/auth/session", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	var who struct{ State string }
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&who) != nil {
		h.t.Fatalf("GET /auth/session: %d", res.StatusCode)
	}
	return who.State
}

// activating holds the tests back that set up a second factor at the same moment.
var activating = make(chan struct{}, 2)

// setUpSecondFactor sets up the second factor of a session in MFA_SETUP_REQUIRED, as the set-up
// page does (UJ-01.S8), and returns the secret.
func (h *harness) setUpSecondFactor(cookies []*http.Cookie) string {
	h.t.Helper()
	res := h.post("/auth/totp/setup", "", cookies)
	var setup struct{ Secret string }
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&setup) != nil {
		h.t.Fatalf("POST /auth/totp/setup: %d", res.StatusCode)
	}
	// The activation hashes the recovery codes, of which the process does only a few at a time and refuses who waits too long: the tests take turns.
	activating <- struct{}{}
	defer func() { <-activating }()
	if res := h.post("/auth/totp/activate", `{"code":"`+h.totp(setup.Secret)+`"}`, cookies); res.StatusCode != http.StatusOK {
		h.t.Fatalf("POST /auth/totp/activate: %d", res.StatusCode)
	}
	return setup.Secret
}

// fieldKeys are the field keys of every server of this run, so the secret of an app that one of them sealed opens in the others.
var fieldKeys = crypto.NewKeySpec()

// phoneApp is the authenticator app of an account, as its set-up on one server left it: the secret, the sealed one and the hashes of the recovery codes.
type phoneApp struct {
	mu     sync.Mutex // held while it is set up: whoever needs the same app waits for it
	secret string
	sealed []byte
	codes  []string
}

// apps are those of this run, by account. Every person sets hers up for real once, and has it on the other servers too: a set-up hashes ten recovery
// codes, which is most of what a sign-in costs, and the servers are clones of one school.
var apps sync.Map

// bringApp gives a person on this server the app she set up on another one; without one on this server she would have to set it up again. The account
// under a recovery gets none: it must set up a new one.
func (h *harness) bringApp(p seed.Person, a *phoneApp) {
	h.t.Helper()
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error {
		tag, err := conn.Exec(ctx, `
			INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) SELECT user_id, $2, $3, $3 FROM users WHERE email = $1 AND recovering_since IS NULL
			ON CONFLICT DO NOTHING`, p.Email, a.sealed, h.now())
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if _, err := conn.Exec(ctx, `DELETE FROM auth_recovery_codes WHERE user_id = (SELECT user_id FROM users WHERE email = $1)`, p.Email); err != nil {
			return err
		}
		_, err = conn.Exec(ctx, `INSERT INTO auth_recovery_codes (user_id, code_hash, created_at) SELECT user_id, unnest($2::text[]), $3 FROM users WHERE email = $1`, p.Email, a.codes, h.now())
		h.secrets[p.Email] = a.secret
		return err
	}); err != nil {
		h.t.Fatal(err)
	}
}

// fullSession signs a person in for real; a staff member sets up the second factor the first time in this run, as
// every staff member must (UJ-01.S3, S8), and gives its code from then on.
func (h *harness) fullSession(p seed.Person) []*http.Cookie {
	h.t.Helper()
	if h.secrets == nil {
		h.secrets = map[string]string{}
	}
	if p.Roles&authz.StaffRoles != 0 {
		known, _ := apps.LoadOrStore(h.userID(p), &phoneApp{})
		a := known.(*phoneApp)
		a.mu.Lock()
		if a.secret != "" {
			a.mu.Unlock()
			h.bringApp(p, a)
		} else {
			defer a.mu.Unlock()
			defer h.keepApp(p, a)
		}
	}
	cookies := h.signIn(p)
	switch state := h.sessionState(cookies); state {
	case "FULL":
	case "MFA_SETUP_REQUIRED":
		h.secrets[p.Email] = h.setUpSecondFactor(cookies)
	case "MFA_REQUIRED":
		if res := h.post("/auth/totp/verify", `{"code":"`+h.totp(h.secrets[p.Email])+`"}`, cookies); res.StatusCode != http.StatusOK {
			h.t.Fatalf("POST /auth/totp/verify: %d", res.StatusCode)
		}
	default:
		h.t.Fatalf("%s signs in to the state %q", p.Persona, state)
	}
	return cookies
}

// keepApp remembers the app a person has just set up on this server.
func (h *harness) keepApp(p seed.Person, a *phoneApp) {
	secret := h.secrets[p.Email]
	if secret == "" {
		return
	}
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error {
		return conn.QueryRow(ctx, `SELECT t.secret, ARRAY(SELECT code_hash FROM auth_recovery_codes c WHERE c.user_id = t.user_id) FROM auth_totp t JOIN users u USING (user_id)
			WHERE u.email = $1 AND t.confirmed_at IS NOT NULL`, p.Email).Scan(&a.sealed, &a.codes)
	}); err != nil {
		h.t.Error(err)
		return
	}
	a.secret = secret
}

// lastUsedStep reads auth_totp.last_used_totp_step of a person from the server's clone.
func (h *harness) lastUsedStep(p seed.Person) int64 {
	h.t.Helper()
	var step int64
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error {
		return conn.QueryRow(ctx, `SELECT t.last_used_totp_step FROM auth_totp t JOIN users u USING (user_id) WHERE u.email = $1`, p.Email).Scan(&step)
	}); err != nil {
		h.t.Fatal(err)
	}
	return step
}

// @UJ-01.E5
func TestSecondFactor_theSameCodeReplayedWithinItsStepIsRefused(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	secret := h.setUpSecondFactor(h.signIn(seed.Lukas))

	// Half a minute later Lukas signs in on his laptop with the code of the phone.
	h.call("POST", "/clock", `{"advance":"30s"}`)
	laptop := h.signIn(seed.Lukas)
	if state := h.sessionState(laptop); state != "MFA_REQUIRED" {
		t.Fatalf("state after the sign-in link: %q", state)
	}
	code := h.totp(secret)
	if res := h.post("/auth/totp/verify", `{"code":"`+code+`"}`, laptop); res.StatusCode != http.StatusOK {
		t.Fatalf("the code: %d", res.StatusCode)
	}
	step := h.now().Unix() / 30
	if got := h.lastUsedStep(seed.Lukas); got != step {
		t.Fatalf("last_used_totp_step = %d, want the step of the code %d", got, step)
	}

	// Someone who saw the code replays it within the same 30 s on another device.
	h.call("POST", "/clock", `{"advance":"20s"}`)
	if h.now().Unix()/30 != step {
		t.Fatal("the clock left the code's step; the replay must happen within it")
	}
	other := h.signIn(seed.Lukas)
	res := h.post("/auth/totp/verify", `{"code":"`+code+`"}`, other)
	var answer struct{ Error string }
	if res.StatusCode != http.StatusUnprocessableEntity || json.NewDecoder(res.Body).Decode(&answer) != nil || answer.Error != "code_invalid" {
		t.Fatalf("the replayed code: %d %q, want 422 code_invalid", res.StatusCode, answer.Error)
	}
	if state := h.sessionState(other); state != "MFA_REQUIRED" {
		t.Fatalf("the replaying session became %q", state)
	}
	if status, _ := h.ticket(other); status != http.StatusForbidden {
		t.Fatalf("ws-ticket of the replaying session: %d, want 403", status)
	}
	if got := h.lastUsedStep(seed.Lukas); got != step {
		t.Fatalf("last_used_totp_step moved to %d", got)
	}
}
