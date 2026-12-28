//go:build e2e

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// The second factor of staff on the test build (slice K5): a person signs in for real and enters
// codes computed from the server's clock, as the authenticator app on a phone would show them.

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
