package httpapi

import (
	"net/http"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
)

// The two cookies of a session. Ported from lernja-gateway/internal/cookies:
// the __Host- prefix (no Domain, Path=/, Secure: the browser sends them to this
// origin only), HttpOnly, SameSite=Strict, 15 minutes and 7 days. Changed: the
// lifetimes are the session's own expiries, counted from the injected clock.
const (
	SessionCookie = "__Host-session"
	RefreshCookie = "__Host-refresh"
)

func authCookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/", // required by the __Host- prefix
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true, // required by the __Host- prefix
		SameSite: http.SameSiteStrictMode,
	}
}

// setAuthCookies hands the session's two tokens to the browser. now is the
// instant of the injected clock, the same one the expiries were counted from.
func setAuthCookies(w http.ResponseWriter, t auth.Tokens, now time.Time) {
	http.SetCookie(w, authCookie(SessionCookie, t.Session, seconds(t.SessionExpires.Sub(now))))
	http.SetCookie(w, authCookie(RefreshCookie, t.Refresh, seconds(t.RefreshExpires.Sub(now))))
}

// seconds is a lifetime as Max-Age: at least one second (zero would make a session cookie of it).
func seconds(d time.Duration) int {
	if d < time.Second {
		return 1
	}
	return int(d / time.Second)
}

// clearAuthCookies makes the browser drop both cookies.
func clearAuthCookies(w http.ResponseWriter) {
	http.SetCookie(w, authCookie(SessionCookie, "", -1))
	http.SetCookie(w, authCookie(RefreshCookie, "", -1))
}

// cookieValue returns the value of a cookie, or "" when the request has none.
func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}
