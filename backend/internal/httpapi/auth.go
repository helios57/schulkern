package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

const (
	// LinkLimit and LinkWindow: at most 3 sign-in links per address and hour (REQ-CUST-GOV-001).
	LinkLimit  = 3
	LinkWindow = time.Hour

	// maxAuthBody limits the JSON body of an auth request.
	maxAuthBody = 4 << 10
)

// authAPI is the HTTP side of the session engine: the endpoints under /auth/.
// Ported from lernja-gateway/internal/restauth; changed: no upstream identity
// service (internal/core/auth runs in this process), one school.
type authAPI struct {
	auth    *auth.Service
	clock   clock.Clock
	log     *slog.Logger
	links   Limiter
	codes   Limiter  // second-factor attempts per account (secondfactor.go)
	tickets Limiter  // WebSocket tickets per session (rpc.go)
	sockets *sockets // the open sockets of the NgGoRPC server; nil without one
	refresh shardedMutex
	// changing are the POST routes, in the order of register: a test asks each of them whose page it takes (owner.go).
	changing []string
	// oauthRoutes are the providers whose routes are registered (oauth.go); nil for none.
	oauthRoutes map[string]bool
}

// register adds the endpoints to mux. Every one that changes something is a
// POST, and those are refused when they come from another origin
// (http.CrossOriginProtection: Sec-Fetch-Site, else Origin against Host), on
// top of the cookies' SameSite=Strict.
func (a *authAPI) register(mux *http.ServeMux, demo *Demo) {
	protect := http.NewCrossOriginProtection()
	post := func(pattern string, h http.HandlerFunc) {
		a.changing = append(a.changing, pattern)
		mux.Handle("POST "+pattern, protect.Handler(OwnPage(a.auth, a.log, "POST "+pattern, noStore(withDevice(h)))))
	}
	post("/auth/magic-link", a.requestLink)
	post("/auth/magic-link/check", a.checkLink)
	post("/auth/magic-link/confirm", a.confirmLink)
	post("/auth/refresh", a.refreshSession)
	post("/auth/logout", a.logout)
	post("/auth/device/code", a.deviceCode)
	post("/auth/device/state", a.deviceState)
	post("/auth/ws-ticket", a.wsTicket)
	post("/auth/invite/check", a.checkInvitation)
	post("/auth/invite/accept", a.acceptInvitation)
	a.registerSecondFactor(mux, post)
	a.registerPassword(post)
	a.registerPasskeys(post)
	// No provider on a demo instance: its personas are shared by every visitor (oauth.go).
	if demo == nil {
		a.registerOAuth(mux)
	}
	mux.Handle("GET /auth/session", noStore(a.session))
	if demo != nil {
		(&demoAPI{authAPI: a, personas: demo.Personas}).register(mux, post)
	}
}

// withDevice gives the request's context the device of its User-Agent: a session it opens records
// the device and browser family for the session list (UJ-11.S1). The header itself is not kept.
func withDevice(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h(w, r.WithContext(auth.WithUserAgent(r.Context(), r.UserAgent())))
	}
}

func noStore(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type problem struct {
	Error string `json:"error"`
}

// readJSON decodes the request's JSON body into v; it answers 400 itself when it cannot.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAuthBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, problem{Error: "bad_request"})
		return false
	}
	return true
}

// internalError answers 500 and logs the class, never the error's text: it may hold an address.
func (a *authAPI) internalError(w http.ResponseWriter, r *http.Request, what string) {
	if r.Context().Err() == nil {
		a.log.Error("auth request failed", "what", what, "class", "internal")
	}
	writeJSON(w, http.StatusInternalServerError, problem{Error: "internal"})
}

// linkAnswer is the answer of POST /auth/magic-link. It depends only on the
// address's own count, never on whether an account has the address.
type linkAnswer struct {
	// Sent is false when the address has used up its links of this hour: nothing was sent.
	Sent bool `json:"sent"`
	// At is the server's instant (RFC 3339, Europe/Zurich).
	At string `json:"at"`
	// Remaining is how many more links the address can ask for in this hour.
	Remaining int `json:"remaining"`
	// NextAt is when the address can ask again; empty while Remaining > 0.
	NextAt string `json:"next_at"`
}

// requestLink is POST /auth/magic-link {"email": "…"}.
func (a *authAPI) requestLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	email, err := auth.NormalizeEmail(req.Email)
	if err != nil {
		// Not enumeration: the text is no address at all.
		writeJSON(w, http.StatusBadRequest, problem{Error: "invalid_email"})
		return
	}
	now := a.clock.Now()
	decision := a.links.Take(email, LinkLimit, LinkWindow, now)
	if decision.Allowed {
		if err := a.auth.RequestLink(r.Context(), email); err != nil {
			a.internalError(w, r, "magic-link")
			return
		}
	}
	answer := linkAnswer{Sent: decision.Allowed, At: now.Format(time.RFC3339), Remaining: decision.Remaining}
	if !decision.FreeAt.IsZero() {
		answer.NextAt = decision.FreeAt.Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, answer)
}

// person is who a link or a session belongs to, as the pages show it.
type person struct {
	// ID is the account of a session: a page that belongs to another one is loaded anew ("device:<id>" for a paired device, empty for a link that is only
	// looked at).
	ID     string `json:"id,omitempty"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Locale string `json:"locale"`
	// State is how far the session has come: FULL, MFA_SETUP_REQUIRED or MFA_REQUIRED (empty for
	// a sign-in link that is only looked at). The pages go to the set-up or the code prompt.
	State string `json:"state,omitempty"`
	// Device is the view of a paired device, which has no person: Name is the device's then.
	Device string `json:"device,omitempty"`
	// IdleMinutes: this session is on a shared tablet and ends after so many minutes without use.
	IdleMinutes int `json:"idle_minutes,omitempty"`
	// Factors are the ways the account can confirm its second factor: TOTP, PASSKEY (left out without one, and
	// for a sign-in link that is only looked at).
	Factors []string `json:"factors,omitempty"`
	// Recovered is whether the session was opened with a recovery link (the set-up page says so).
	Recovered bool `json:"recovered,omitempty"`
}

func personOf(id auth.Identity) person {
	p := person{Name: id.DisplayName(), Email: id.Email, Locale: id.Locale, State: string(id.State), IdleMinutes: id.IdleMinutes, Recovered: id.Recovered}
	if id.State != "" {
		p.ID = id.UserID
	}
	if id.HasTOTP {
		p.Factors = append(p.Factors, "TOTP")
	}
	if id.HasPasskey {
		p.Factors = append(p.Factors, "PASSKEY")
	}
	return p
}

type tokenRequest struct {
	Token string `json:"token"`
}

// checkLink is POST /auth/magic-link/check {"token": "…"}: whose link it is,
// without using it up. The confirm page shows it; 410 means the link is
// unknown, used or too old (which one is not told).
func (a *authAPI) checkLink(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if !readJSON(w, r, &req) {
		return
	}
	id, err := a.auth.PeekLink(r.Context(), req.Token)
	a.answerLink(w, r, id, err)
}

// confirmLink is POST /auth/magic-link/confirm {"token": "…"}: the click that
// signs in. It redeems the link and sets the session's cookies on the browser
// that made the request.
func (a *authAPI) confirmLink(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if !readJSON(w, r, &req) {
		return
	}
	id, tokens, err := a.auth.ConfirmLink(r.Context(), req.Token)
	if err == nil && !a.signInAs(w, r, &id, tokens) {
		return
	}
	a.answerLink(w, r, id, err)
}

func (a *authAPI) answerLink(w http.ResponseWriter, r *http.Request, id auth.Identity, err error) {
	switch {
	case errors.Is(err, auth.ErrLinkInvalid):
		writeJSON(w, http.StatusGone, problem{Error: "link_invalid"})
	case err != nil:
		a.internalError(w, r, "magic-link")
	default:
		writeJSON(w, http.StatusOK, personOf(id))
	}
}

// authenticate returns who the request's session cookie belongs to.
func (a *authAPI) authenticate(ctx context.Context, r *http.Request) (auth.Identity, error) {
	return a.auth.Authenticate(ctx, cookieValue(r, SessionCookie))
}

// session is GET /auth/session: the signed-in person, or 401.
func (a *authAPI) session(w http.ResponseWriter, r *http.Request) {
	id, err := a.authenticate(r.Context(), r)
	switch {
	case errors.Is(err, auth.ErrNoSession):
		a.deviceSession(w, r)
	case err != nil:
		a.internalError(w, r, "session")
	case !authz.Allow(id.Subject(), authz.ActionOwnSession):
		writeJSON(w, http.StatusForbidden, problem{Error: "forbidden"})
	default:
		// Signed in with Google or Microsoft: the provider's way back carries no cookie of the tablet, so the session is shortened here, with
		// the first request of the page it leads to.
		if refresh := cookieValue(r, RefreshCookie); refresh != "" && cookieValue(r, DeviceCookie) != "" && id.IdleMinutes == 0 {
			now := a.clock.Now()
			a.setPerson(w, r, &id, auth.Tokens{Session: cookieValue(r, SessionCookie), SessionExpires: now.Add(auth.SessionTTL), Refresh: refresh, RefreshExpires: now.Add(auth.RefreshTTL)}, true)
			if id.IdleMinutes == 0 {
				w.Header().Del("Set-Cookie") // no paired tablet: the cookies stay as they are
			}
		}
		writeJSON(w, http.StatusOK, personOf(id))
	}
}

// refreshSession is POST /auth/refresh: a new session cookie for the session
// of the refresh cookie. The refreshes of one session run one after the other
// (shardedMutex) and get the same token.
func (a *authAPI) refreshSession(w http.ResponseWriter, r *http.Request) {
	refresh := cookieValue(r, RefreshCookie)
	unlock := a.refresh.lock(refresh)
	id, tokens, err := a.auth.Refresh(r.Context(), refresh)
	unlock()
	switch {
	case errors.Is(err, auth.ErrNoSession):
		// The cookies stay: a dead token opens nothing, and the browser may hold those of a sign-in that renewed the session meanwhile.
		a.refreshDevice(w, r)
	case err != nil:
		a.internalError(w, r, "refresh")
	default:
		a.setPerson(w, r, &id, tokens, false)
		writeJSON(w, http.StatusOK, personOf(id))
	}
}

// logout is POST /auth/logout: ends the session of either cookie and clears
// both, whatever state the session was in.
func (a *authAPI) logout(w http.ResponseWriter, r *http.Request) {
	if err := a.auth.SignOut(r.Context(), cookieValue(r, SessionCookie), cookieValue(r, RefreshCookie)); err != nil {
		a.internalError(w, r, "logout")
		return
	}
	clearAuthCookies(w)
	// A tablet of the school goes back to its view.
	if cookieValue(r, DeviceCookie) != "" {
		w.Header().Set("X-Device", "true")
	}
	w.WriteHeader(http.StatusNoContent)
}
