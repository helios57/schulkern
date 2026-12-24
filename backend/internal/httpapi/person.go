package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// PersonOf returns who a request of a feature's HTTP route belongs to (slice 8A.1): the person of the session cookie, with the
// same bar as a WebSocket ticket. A staff session without its second factor is nobody, and an API key is never looked at.
func PersonOf(sessions *auth.Service, log *slog.Logger) func(r *http.Request) (session.Principal, bool) {
	return func(r *http.Request) (session.Principal, bool) {
		id, err := sessions.Authenticate(r.Context(), cookieValue(r, SessionCookie))
		if err != nil {
			if !errors.Is(err, auth.ErrNoSession) {
				dbfail.Log(log, "route", "reading the session", err)
			}
			return session.Principal{}, false
		}
		if id.State != auth.StateFull {
			return session.Principal{}, false
		}
		return session.Principal{UserID: id.UserID, SessionID: id.SessionID, Roles: id.Roles}, true
	}
}
