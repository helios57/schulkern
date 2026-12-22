package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
)

const (
	// passkeyStartLimit is a backstop on the sign-ins started per minute in the whole installation: each writes a
	// row, and nobody is known yet to count for (as oauthStartLimit).
	passkeyStartLimit = 600
	// passkeySessionLimit is how many ceremonies one account starts per CodeWindow. A passkey cannot be guessed, so
	// they do not count against its second-factor attempts: a cancelled prompt never locks the code out.
	passkeySessionLimit = 60
)

// The passkey endpoints (slice 5C.1; AUTH-AND-SECURITY §1, §1a; UJ-11.S18, E5). Plain HTTP, not RPCs: the sign-in
// and the second factor have no socket yet, and neither has the set-up of a staff session. Each ceremony is two
// requests: begin answers the options for navigator.credentials and a token, finish takes the token with the
// browser's answer (PublicKeyCredential.toJSON()).
//
//	POST /auth/passkey/begin          {}: start adding a passkey to the session's account
//	POST /auth/passkey/finish         {"token", "label", "credential"}: store it
//	POST /auth/passkey/sign-in/begin  {}: start a sign-in
//	POST /auth/passkey/sign-in/finish {"token", "credential"}: opens a session
//	POST /auth/passkey/verify/begin   {}: start the second factor or a step-up
//	POST /auth/passkey/verify/finish  {"token", "credential"}: the session has passed it now
//
// Removing a passkey is the RPC AccountService.RemovePasskey.
func (a *authAPI) registerPasskeys(post func(string, http.HandlerFunc)) {
	post("/auth/passkey/begin", a.passkeyBegin)
	post("/auth/passkey/finish", a.passkeyFinish)
	post("/auth/passkey/sign-in/begin", a.passkeySignInBegin)
	post("/auth/passkey/sign-in/finish", a.passkeySignInFinish)
	post("/auth/passkey/verify/begin", a.passkeyVerifyBegin)
	post("/auth/passkey/verify/finish", a.passkeyVerifyFinish)
}

// maxPasskeyBody limits the body with a browser's answer: an attestation is larger than any other auth request.
const maxPasskeyBody = 32 << 10

// ceremonyAnswer is the answer of every begin.
type ceremonyAnswer struct {
	Options json.RawMessage `json:"options"`
	Token   string          `json:"token"`
}

// passkeyRequest is the body of every finish.
type passkeyRequest struct {
	Token      string          `json:"token"`
	Label      string          `json:"label"`
	Credential json.RawMessage `json:"credential"`
}

func readPasskey(w http.ResponseWriter, r *http.Request) (passkeyRequest, bool) {
	var req passkeyRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPasskeyBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || len(req.Credential) == 0 {
		writeJSON(w, http.StatusBadRequest, problem{Error: "bad_request"})
		return passkeyRequest{}, false
	}
	return req, true
}

// answerPasskey answers the error of a passkey step: 403 step_up_required, sign_in_again or demo; 404 where the
// installation offers none; 409 for a step that does not fit the session, a passkey the account has already or
// one too many; 422 for a name or a passkey that is refused, or expired for a ceremony that is
// over.
func (a *authAPI) answerPasskey(w http.ResponseWriter, r *http.Request, err error, what string) {
	refuse := func(status int, code string) { writeJSON(w, status, problem{Error: code}) }
	switch {
	case errors.Is(err, auth.ErrNoPasskeys):
		refuse(http.StatusNotFound, "no_passkeys")
	case errors.Is(err, auth.ErrStepUpRequired):
		refuse(http.StatusForbidden, "step_up_required")
	case errors.Is(err, auth.ErrSignInAgain):
		refuse(http.StatusForbidden, "sign_in_again")
	case errors.Is(err, auth.ErrDemoSession):
		refuse(http.StatusForbidden, "demo")
	case errors.Is(err, auth.ErrPasskeyKnown):
		refuse(http.StatusConflict, "known")
	case errors.Is(err, auth.ErrTooManyPasskeys):
		refuse(http.StatusConflict, "too_many")
	case errors.Is(err, auth.ErrPasskeyLabel):
		refuse(http.StatusUnprocessableEntity, "label")
	case errors.Is(err, auth.ErrCeremonyOver):
		refuse(http.StatusUnprocessableEntity, "expired")
	case errors.Is(err, auth.ErrPasskeyRefused), errors.Is(err, auth.ErrPasskeyInvalid):
		refuse(http.StatusUnprocessableEntity, "refused")
	default:
		a.answerSecondFactor(w, r, err, what)
	}
}

// startPasskey counts one started ceremony of an account; over the limit it answers 429 itself.
func (a *authAPI) startPasskey(w http.ResponseWriter, id auth.Identity) bool {
	if d := a.codes.Take("passkey:"+id.UserID, passkeySessionLimit, CodeWindow, a.clock.Now()); !d.Allowed {
		writeJSON(w, http.StatusTooManyRequests, lockedAnswer{Error: "too_many", NextAt: d.FreeAt.Format(time.RFC3339)})
		return false
	}
	return true
}

func (a *authAPI) passkeyBegin(w http.ResponseWriter, r *http.Request) {
	id, ok := a.sessionFor(w, r, "passkey-begin")
	if !ok {
		return
	}
	var req struct{}
	if !readJSON(w, r, &req) || !a.startPasskey(w, id) {
		return
	}
	c, err := a.auth.BeginPasskey(r.Context(), id)
	if err != nil {
		a.answerPasskey(w, r, err, "passkey-begin")
		return
	}
	writeJSON(w, http.StatusOK, ceremonyAnswer(c))
}

// passkeyFinish answers the recovery codes of a staff member who set up her second factor with it, the only
// time they leave the server; an empty list for everyone else.
func (a *authAPI) passkeyFinish(w http.ResponseWriter, r *http.Request) {
	id, ok := a.sessionFor(w, r, "passkey-finish")
	if !ok {
		return
	}
	req, ok := readPasskey(w, r)
	if !ok {
		return
	}
	codes, err := a.auth.FinishPasskey(r.Context(), id, req.Token, req.Label, req.Credential)
	if err != nil {
		a.answerPasskey(w, r, err, "passkey-finish")
		return
	}
	if codes == nil {
		codes = []string{}
	}
	writeJSON(w, http.StatusOK, struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}{codes})
}

func (a *authAPI) passkeySignInBegin(w http.ResponseWriter, r *http.Request) {
	if !a.links.Take("passkey-start", passkeyStartLimit, time.Minute, a.clock.Now()).Allowed {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, problem{Error: "too_many"})
		return
	}
	c, err := a.auth.BeginPasskeySignIn(r.Context())
	if err != nil {
		a.answerPasskey(w, r, err, "passkey-sign-in")
		return
	}
	writeJSON(w, http.StatusOK, ceremonyAnswer(c))
}

// passkeySignInFinish opens a session: 200 with the person and the session's cookies, 401 invalid_credentials for
// every answer that does not sign in (which reason is not told), 401 expired for a ceremony that is over.
func (a *authAPI) passkeySignInFinish(w http.ResponseWriter, r *http.Request) {
	req, ok := readPasskey(w, r)
	if !ok {
		return
	}
	id, tokens, err := a.auth.SignInWithPasskey(r.Context(), req.Token, req.Credential)
	switch {
	case errors.Is(err, auth.ErrCeremonyOver):
		writeJSON(w, http.StatusUnauthorized, problem{Error: "expired"})
	case errors.Is(err, auth.ErrPasskeyInvalid):
		writeJSON(w, http.StatusUnauthorized, problem{Error: "invalid_credentials"})
	case err != nil:
		a.answerPasskey(w, r, err, "passkey-sign-in")
	default:
		setAuthCookies(w, tokens, a.clock.Now())
		writeJSON(w, http.StatusOK, personOf(id))
	}
}

func (a *authAPI) passkeyVerifyBegin(w http.ResponseWriter, r *http.Request) {
	id, ok := a.sessionFor(w, r, "passkey-verify")
	if !ok || !a.startPasskey(w, id) {
		return
	}
	c, err := a.auth.BeginPasskeyCheck(r.Context(), id)
	if err != nil {
		a.answerPasskey(w, r, err, "passkey-verify")
		return
	}
	writeJSON(w, http.StatusOK, ceremonyAnswer(c))
}

func (a *authAPI) passkeyVerifyFinish(w http.ResponseWriter, r *http.Request) {
	id, ok := a.sessionFor(w, r, "passkey-verify")
	if !ok {
		return
	}
	req, ok := readPasskey(w, r)
	if !ok {
		return
	}
	if err := a.auth.VerifyPasskey(r.Context(), id, req.Token, req.Credential); err != nil {
		a.answerPasskey(w, r, err, "passkey-verify")
		return
	}
	id.State = auth.StateFull
	writeJSON(w, http.StatusOK, personOf(id))
}
