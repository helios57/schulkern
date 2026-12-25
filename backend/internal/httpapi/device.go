package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
)

// The HTTP side of the paired devices (slice 3A.5; REQ-CUST-GOV-020, AUTH-AND-SECURITY §2; UJ-11.S6, E26, E27). A tablet holds one cookie
// more than a person: its own refresh token. Whoever signs in personally on the tablet uses the two cookies of a person; once they are
// gone, the tablet is its view again. A device's session answers GET /auth/session, POST /auth/refresh, POST /auth/device/state and
// POST /auth/ws-ticket and nothing else: every other endpoint knows people only.

// DeviceCookie holds the refresh token of a device, from the moment it shows its code.
const DeviceCookie = "__Host-device"

// signInAs hands the tokens of a sign-in to the browser, which has this one session from here on (auth.Service.OneSession); when that fails
// nobody is signed in, the answer is written and it says false.
func (a *authAPI) signInAs(w http.ResponseWriter, r *http.Request, id *auth.Identity, t auth.Tokens) bool {
	if err := a.auth.OneSession(r.Context(), id, cookieValue(r, SessionCookie), cookieValue(r, RefreshCookie), ""); err != nil {
		if err := a.auth.SignOut(r.Context(), t.Session, t.Refresh); err != nil {
			dbfail.Log(a.log, "auth", "ending the sign-in", err)
		}
		a.internalError(w, r, "other-session")
		return false
	}
	a.setPerson(w, r, id, t, true)
	return true
}

// setPerson hands a person's tokens to the browser. On a paired tablet the session is a short one: it ends after the school's minutes without
// use, and so do its cookies. When that cannot be decided the refresh token is not handed out, and the session ends with its first cookie.
// After a refresh (handOut false) the browser has the refresh token already; only on a paired tablet its cookie gets a new end. Elsewhere it is
// not set again: this answer can arrive after that of a sign-in in another tab, whose token must stay.
func (a *authAPI) setPerson(w http.ResponseWriter, r *http.Request, id *auth.Identity, t auth.Tokens, handOut bool) {
	now := a.clock.Now()
	if device := cookieValue(r, DeviceCookie); device != "" && id.IdleMinutes == 0 {
		minutes, ok, err := a.auth.ShortenOnDevice(r.Context(), id.SessionID, device)
		if err != nil {
			dbfail.Log(a.log, "auth", "shortening the session on a shared device", err)
			http.SetCookie(w, authCookie(SessionCookie, t.Session, seconds(t.SessionExpires.Sub(now))))
			http.SetCookie(w, authCookie(RefreshCookie, "", -1))
			return
		}
		if ok {
			id.IdleMinutes, t.RefreshExpires = minutes, now.Add(time.Duration(minutes)*time.Minute)
			if t.SessionExpires.After(t.RefreshExpires) {
				t.SessionExpires = t.RefreshExpires
			}
		}
	}
	if !handOut && id.IdleMinutes == 0 {
		http.SetCookie(w, authCookie(SessionCookie, t.Session, seconds(t.SessionExpires.Sub(now))))
		return
	}
	setAuthCookies(w, t, now)
}

// signedIn answers for the pairing page of a browser in which a person is signed in: {"signed_in": her name}. She signs out first, because the
// view would take the place of her session. It reports whether it has answered.
func (a *authAPI) signedIn(w http.ResponseWriter, r *http.Request) bool {
	name, ok, err := a.auth.SignedIn(r.Context(), cookieValue(r, SessionCookie), cookieValue(r, RefreshCookie))
	if err != nil {
		a.internalError(w, r, "device-person")
		return true
	}
	if ok {
		writeJSON(w, http.StatusOK, struct {
			SignedIn string `json:"signed_in"`
		}{name})
	}
	return ok
}

// deviceState is POST /auth/device/state: what the pairing page asks while it shows its code. It is the device's POST /auth/refresh and never uses
// the session of a person, whose cookies it leaves alone.
func (a *authAPI) deviceState(w http.ResponseWriter, r *http.Request) {
	if !a.signedIn(w, r) {
		a.refreshDevice(w, r)
	}
}

// deviceCode is POST /auth/device/code: a new code for this device to show. 429 while too many codes are open in the installation.
func (a *authAPI) deviceCode(w http.ResponseWriter, r *http.Request) {
	// The page of a tablet that is paired (a bookmark, Back) unpairs nothing: it goes back to its view.
	paired, err := a.auth.DevicePaired(r.Context(), cookieValue(r, DeviceCookie))
	if err != nil {
		a.internalError(w, r, "device-code")
		return
	}
	if paired {
		writeJSON(w, http.StatusOK, struct {
			Paired bool `json:"paired"`
		}{true})
		return
	}
	if a.signedIn(w, r) {
		return
	}
	code, token, expires, err := a.auth.NewDeviceCode(r.Context(), cookieValue(r, DeviceCookie))
	if errors.Is(err, auth.ErrDeviceBusy) {
		writeJSON(w, http.StatusTooManyRequests, problem{Error: "limited"})
		return
	}
	if err != nil {
		a.internalError(w, r, "device-code")
		return
	}
	now := a.clock.Now()
	// The cookie outlives the code a little: a code confirmed in its last second still opens the view.
	http.SetCookie(w, authCookie(DeviceCookie, token, seconds(expires.Sub(now)+time.Minute)))
	writeJSON(w, http.StatusOK, struct {
		Code      string `json:"code"`
		ExpiresAt string `json:"expires_at"`
		Seconds   int    `json:"seconds"`
	}{code, expires.In(clock.Zurich).Format(time.RFC3339), seconds(expires.Sub(now))})
}

// deviceAccount is the account of a paired device: a page belongs to it like to a person, so what one keeps never reaches the other.
func deviceAccount(d auth.DeviceSession) string { return "device:" + d.DeviceID }

func devicePerson(d auth.DeviceSession) person {
	return person{ID: deviceAccount(d), Name: d.Name, Locale: d.Locale, State: string(auth.StateFull), Device: d.Scope}
}

// deviceSession answers GET /auth/session for a device; 401 when the session cookie is nobody's.
func (a *authAPI) deviceSession(w http.ResponseWriter, r *http.Request) {
	d, err := a.auth.AuthenticateDevice(r.Context(), cookieValue(r, SessionCookie))
	switch {
	case errors.Is(err, auth.ErrNoSession):
		writeJSON(w, http.StatusUnauthorized, problem{Error: "no_session"})
	case err != nil:
		a.internalError(w, r, "device-session")
	default:
		writeJSON(w, http.StatusOK, devicePerson(d))
	}
}

// refreshDevice answers POST /auth/refresh without a person's session: the device's session, or 401 with what the page shows:
// "device_waiting" while the code is open, "device_ended" for a device that is not paired any more, "no_session" for no device at all.
func (a *authAPI) refreshDevice(w http.ResponseWriter, r *http.Request) {
	refresh := cookieValue(r, DeviceCookie)
	if refresh == "" {
		writeJSON(w, http.StatusUnauthorized, problem{Error: "no_session"})
		return
	}
	unlock := a.refresh.lock(refresh)
	d, tokens, waiting, err := a.auth.RefreshDevice(r.Context(), refresh)
	unlock()
	switch {
	case errors.Is(err, auth.ErrNoSession) && waiting:
		writeJSON(w, http.StatusUnauthorized, problem{Error: "device_waiting"})
	case errors.Is(err, auth.ErrNoSession):
		writeJSON(w, http.StatusUnauthorized, problem{Error: "device_ended"})
	case err != nil:
		a.internalError(w, r, "device-refresh")
	default:
		now := a.clock.Now()
		// The cookies of a person who was signed in here are gone, whatever token they hold by now: the page shows the tablet's view, and a
		// refresh cookie beside it would open her session for whoever uses the tablet next.
		w.Header().Del("Set-Cookie")
		http.SetCookie(w, authCookie(RefreshCookie, "", -1))
		http.SetCookie(w, authCookie(SessionCookie, tokens.Session, seconds(tokens.SessionExpires.Sub(now))))
		http.SetCookie(w, authCookie(DeviceCookie, tokens.Refresh, seconds(tokens.RefreshExpires.Sub(now))))
		writeJSON(w, http.StatusOK, devicePerson(d))
	}
}

// deviceTicket answers POST /auth/ws-ticket for a device, within the caps of every session.
func (a *authAPI) deviceTicket(w http.ResponseWriter, r *http.Request) {
	d, err := a.auth.AuthenticateDevice(r.Context(), cookieValue(r, SessionCookie))
	if err == nil {
		if limit := a.tickets.Take(d.DeviceID, TicketLimit, TicketWindow, a.clock.Now()); !limit.Allowed || a.sockets.full(d.DeviceID) {
			writeJSON(w, http.StatusTooManyRequests, problem{Error: "limited"})
			return
		}
		var ticket string
		if ticket, err = a.auth.IssueDeviceTicket(r.Context(), d); err == nil {
			// The page holds either a person's data or the tablet's view: the ticket says whose it is.
			writeJSON(w, http.StatusOK, struct {
				Ticket string `json:"ticket"`
				Device string `json:"device"`
			}{ticket, d.Scope})
			return
		}
	}
	if errors.Is(err, auth.ErrNoSession) {
		writeJSON(w, http.StatusUnauthorized, problem{Error: "no_session"})
		return
	}
	a.internalError(w, r, "device-ticket")
}
