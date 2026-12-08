package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/passwords"
)

// The password endpoints (AUTH-AND-SECURITY §1; UJ-11.S14, E3, E11). Plain HTTP, not RPCs: the
// sign-in has no session yet, and the invitation's method step sets a password for a staff session
// that has no second factor and so no socket.
//
//	POST /auth/password          {"password", "current"}: sets the password of the session's account
//	POST /auth/password/sign-in  {"email", "password"}: opens a session
//
// Neither the password nor the body is ever logged.
func (a *authAPI) registerPassword(post func(string, http.HandlerFunc)) {
	post("/auth/password", a.setPassword)
	post("/auth/password/sign-in", a.passwordSignIn)
}

// passwordProblem is the answer of a refused password: its rule, with the minimum to name.
type passwordProblem struct {
	Error string `json:"error"`
	Min   int    `json:"min"`
	Max   int    `json:"max"`
}

// answerBusy is the answer when every Argon2id slot stayed taken (passwords.ErrBusy): 503 with the
// seconds after which to try again.
func answerBusy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(int(passwords.SlotWait/time.Second)))
	writeJSON(w, http.StatusServiceUnavailable, problem{Error: "busy"})
}

// answerLocked is the answer of a locked-out address: when it can try again.
func answerLocked(w http.ResponseWriter, locked *auth.LockedError) {
	writeJSON(w, http.StatusTooManyRequests, lockedAnswer{Error: "locked", NextAt: locked.Until.In(clock.Zurich).Format(time.RFC3339)})
}

// setPassword is POST /auth/password: 204 when it is set; 422 too_short or too_long (nothing is
// saved); 403 sign_in_again for a first password from a full session older than auth.RecentSignIn;
// 403 current_required when an existing password is replaced from a session older than
// auth.RecentSignIn without the current one, 401 invalid_credentials for a wrong current one and
// 429 while the address is locked out; 409 for a session that has to enter its second factor
// first; 403 demo for a demo session; 503 busy.
func (a *authAPI) setPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := a.sessionFor(w, r, "password")
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
		Current  string `json:"current"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	err := a.auth.SetPassword(r.Context(), id, req.Password, req.Current)
	var locked *auth.LockedError
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, auth.ErrPasswordTooShort):
		writeJSON(w, http.StatusUnprocessableEntity, passwordProblem{Error: "too_short", Min: auth.PasswordMinLength, Max: auth.PasswordMaxLength})
	case errors.Is(err, auth.ErrPasswordTooLong):
		writeJSON(w, http.StatusUnprocessableEntity, passwordProblem{Error: "too_long", Min: auth.PasswordMinLength, Max: auth.PasswordMaxLength})
	case errors.Is(err, auth.ErrCurrentPasswordRequired):
		writeJSON(w, http.StatusForbidden, problem{Error: "current_required"})
	case errors.Is(err, auth.ErrSignInAgain):
		writeJSON(w, http.StatusForbidden, problem{Error: "sign_in_again"})
	case errors.Is(err, auth.ErrPasswordInvalid):
		writeJSON(w, http.StatusUnauthorized, problem{Error: "invalid_credentials"})
	case errors.As(err, &locked):
		answerLocked(w, locked)
	case errors.Is(err, auth.ErrWrongState):
		writeJSON(w, http.StatusConflict, problem{Error: "wrong_state"})
	case errors.Is(err, auth.ErrDemoSession):
		writeJSON(w, http.StatusForbidden, problem{Error: "demo"})
	case errors.Is(err, auth.ErrNoSession):
		writeJSON(w, http.StatusUnauthorized, problem{Error: "no_session"})
	case errors.Is(err, passwords.ErrBusy):
		answerBusy(w)
	default:
		a.internalError(w, r, "password")
	}
}

// lockedAnswer is the answer of a locked-out address: when it can try again.
type lockedAnswer struct {
	Error  string `json:"error"`
	NextAt string `json:"next_at"`
}

// passwordSignIn is POST /auth/password/sign-in: 200 with the person (and the session's cookies);
// 401 invalid_credentials for every wrong combination, known address or not; 429 with next_at while
// the address is locked out; 400 for a text that is no address; 503 busy with Retry-After.
func (a *authAPI) passwordSignIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	id, tokens, err := a.auth.SignInWithPassword(r.Context(), req.Email, req.Password)
	var locked *auth.LockedError
	switch {
	case err == nil:
		setAuthCookies(w, tokens, a.clock.Now())
		writeJSON(w, http.StatusOK, personOf(id))
	case errors.Is(err, auth.ErrInvalidEmail):
		writeJSON(w, http.StatusBadRequest, problem{Error: "invalid_email"})
	case errors.Is(err, auth.ErrPasswordInvalid):
		writeJSON(w, http.StatusUnauthorized, problem{Error: "invalid_credentials"})
	case errors.As(err, &locked):
		answerLocked(w, locked)
	case errors.Is(err, passwords.ErrBusy):
		answerBusy(w)
	default:
		a.internalError(w, r, "password-sign-in")
	}
}
