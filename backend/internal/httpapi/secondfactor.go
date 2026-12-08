package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/passwords"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

const (
	// CodeLimit and CodeWindow: second-factor attempts per account (TOTP and recovery codes
	// together, right or wrong; AUTH-AND-SECURITY §1, UJ-01.E9). Per account, never per address:
	// a school is one NAT.
	CodeLimit  = 10
	CodeWindow = 15 * time.Minute
)

// The endpoints of the second factor (board Totp). They are plain HTTP, not RPCs: a session that
// still needs its second factor has no socket (UJ-01.S3).
//
//	POST /auth/totp/setup       the pending set-up: the secret to type, the account and the issuer
//	GET  /auth/totp/qr.svg      the set-up QR code, rendered by the server (UJ-01.S8)
//	POST /auth/totp/activate    {"code"}: the first code; answers the 10 recovery codes
//	POST /auth/totp/verify      {"code"}: the code at sign-in (UJ-01.S9)
//	POST /auth/recovery/verify  {"code"}: a recovery code in place of it (UJ-01.S10)
func (a *authAPI) registerSecondFactor(mux *http.ServeMux, post func(string, http.HandlerFunc)) {
	post("/auth/totp/setup", a.totpSetup)
	post("/auth/totp/activate", a.totpActivate)
	post("/auth/totp/verify", a.totpVerify)
	post("/auth/recovery/verify", a.recoveryVerify)
	mux.Handle("GET /auth/totp/qr.svg", noStore(a.totpQR))
}

// sessionFor returns the identity of the request's session, or answers 401 or 500 itself.
func (a *authAPI) sessionFor(w http.ResponseWriter, r *http.Request, what string) (auth.Identity, bool) {
	id, err := a.authenticate(r.Context(), r)
	switch {
	case errors.Is(err, auth.ErrNoSession):
		writeJSON(w, http.StatusUnauthorized, problem{Error: "no_session"})
	case err != nil:
		a.internalError(w, r, what)
	case !authz.Allow(id.Subject(), authz.ActionOwnSession):
		writeJSON(w, http.StatusForbidden, problem{Error: "forbidden"})
	default:
		return id, true
	}
	return auth.Identity{}, false
}

// answerSecondFactor answers the error of a second-factor step: 409 for a step that does not fit
// the session, 422 for a wrong or used code.
func (a *authAPI) answerSecondFactor(w http.ResponseWriter, r *http.Request, err error, what string) {
	switch {
	case errors.Is(err, auth.ErrWrongState):
		writeJSON(w, http.StatusConflict, problem{Error: "wrong_state"})
	case errors.Is(err, auth.ErrCodeInvalid):
		writeJSON(w, http.StatusUnprocessableEntity, problem{Error: "code_invalid"})
	case errors.Is(err, passwords.ErrBusy):
		answerBusy(w)
	default:
		a.internalError(w, r, what)
	}
}

type setupAnswer struct {
	Secret  string `json:"secret"`
	Issuer  string `json:"issuer"`
	Account string `json:"account"`
}

// totpSetup is POST /auth/totp/setup: begins the set-up (or returns the pending one).
func (a *authAPI) totpSetup(w http.ResponseWriter, r *http.Request) {
	id, ok := a.sessionFor(w, r, "totp-setup")
	if !ok {
		return
	}
	setup, err := a.auth.BeginTOTP(r.Context(), id)
	if err != nil {
		a.answerSecondFactor(w, r, err, "totp-setup")
		return
	}
	writeJSON(w, http.StatusOK, setupAnswer{Secret: setup.Secret, Issuer: setup.Issuer, Account: setup.Account})
}

// totpQR is GET /auth/totp/qr.svg: the QR code of the pending set-up as an image. 404 when there
// is none (the page asks POST /auth/totp/setup first).
func (a *authAPI) totpQR(w http.ResponseWriter, r *http.Request) {
	id, ok := a.sessionFor(w, r, "totp-qr")
	if !ok {
		return
	}
	setup, err := a.auth.PendingSetup(r.Context(), id)
	if errors.Is(err, auth.ErrWrongState) {
		writeJSON(w, http.StatusNotFound, problem{Error: "no_setup"})
		return
	}
	var svg string
	if err == nil {
		svg, err = setup.QRCode()
	}
	if err != nil {
		a.internalError(w, r, "totp-qr")
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(svg))
}

type codeRequest struct {
	Code string `json:"code"`
}

// attempt reads the code of a second-factor step and counts the attempt against the account's
// limit; it answers 400 or 429 itself.
func (a *authAPI) attempt(w http.ResponseWriter, r *http.Request, id auth.Identity) (string, bool) {
	var req codeRequest
	if !readJSON(w, r, &req) {
		return "", false
	}
	now := a.clock.Now()
	if d := a.codes.Take("second-factor:"+id.UserID, CodeLimit, CodeWindow, now); !d.Allowed {
		writeJSON(w, http.StatusTooManyRequests, struct {
			Error  string `json:"error"`
			NextAt string `json:"next_at"`
		}{"too_many", d.FreeAt.Format(time.RFC3339)})
		return "", false
	}
	return req.Code, true
}

// totpActivate is POST /auth/totp/activate {"code"}: the first code of the set-up. The answer
// holds the 10 recovery codes; this is the only time they leave the server.
func (a *authAPI) totpActivate(w http.ResponseWriter, r *http.Request) {
	id, ok := a.sessionFor(w, r, "totp-activate")
	if !ok {
		return
	}
	code, ok := a.attempt(w, r, id)
	if !ok {
		return
	}
	codes, err := a.auth.ActivateTOTP(r.Context(), id, code)
	if err != nil {
		a.answerSecondFactor(w, r, err, "totp-activate")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}{codes})
}

// totpVerify is POST /auth/totp/verify {"code"}: the code at sign-in; the session becomes full.
func (a *authAPI) totpVerify(w http.ResponseWriter, r *http.Request) {
	a.verify(w, r, "totp-verify", a.auth.VerifyTOTP)
}

// recoveryVerify is POST /auth/recovery/verify {"code"}: a recovery code in place of the TOTP code.
func (a *authAPI) recoveryVerify(w http.ResponseWriter, r *http.Request) {
	a.verify(w, r, "recovery-verify", a.auth.UseRecoveryCode)
}

func (a *authAPI) verify(w http.ResponseWriter, r *http.Request, what string, check func(ctx context.Context, id auth.Identity, code string) error) {
	id, ok := a.sessionFor(w, r, what)
	if !ok {
		return
	}
	code, ok := a.attempt(w, r, id)
	if !ok {
		return
	}
	if err := check(r.Context(), id, code); err != nil {
		a.answerSecondFactor(w, r, err, what)
		return
	}
	id.State = auth.StateFull
	writeJSON(w, http.StatusOK, personOf(id))
}
