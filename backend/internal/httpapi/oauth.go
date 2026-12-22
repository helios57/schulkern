package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Sign-in with Google and Microsoft (AUTH-AND-SECURITY §1; UJ-01.S2, S7, E1, E10). Three top-level
// navigations, not RPCs: the browser leaves the app for the provider and comes back.
//
//	GET /auth/oauth/{provider}/start     the login page's button: a sign-in
//	GET /auth/oauth/{provider}/link      the invitation's method step: connect the provider to the
//	                                     signed-in account
//	GET /auth/oauth/{provider}/callback  the provider's way back: 303 to / with the session, or to
//	                                     /login?oauth=not_invited or /login?oauth=failed
//
// {provider} is google or microsoft. A provider that is not configured or that the school switched
// off answers 404 on every route. The routes exist only when at least one provider is configured,
// and never on a demo instance, whose personas every visitor shares.

// BrowserCookie binds an attempt to the browser that started it: SameSite=Lax, because the
// provider's redirect back is a cross-site navigation, on which the Strict session cookies are not
// sent; 10 minutes, like the state.
const BrowserCookie = "__Host-oauth"

// oauthStartLimit is a backstop on the starts of the whole installation per minute (each writes a
// row): the sign-in itself needs no per-account limit, since the provider does the checking.
const oauthStartLimit = 600

// The answers the login page shows after a failed attempt (?oauth=…).
const (
	oauthNotInvited = "not_invited"
	oauthFailed     = "failed"
)

func (a *authAPI) registerOAuth(mux *http.ServeMux) {
	if len(a.auth.OAuthProviders()) == 0 {
		return
	}
	a.oauthRoutes = map[string]bool{}
	for _, name := range a.auth.OAuthProviders() {
		a.oauthRoutes[name] = true
	}
	mux.Handle("GET /auth/oauth/{provider}/start", noStore(func(w http.ResponseWriter, r *http.Request) { a.oauthStart(w, r, false) }))
	mux.Handle("GET /auth/oauth/{provider}/link", noStore(func(w http.ResponseWriter, r *http.Request) { a.oauthStart(w, r, true) }))
	mux.Handle("GET /auth/oauth/{provider}/callback", noStore(a.oauthCallback))
}

// providerOf reads {provider}: "GOOGLE" or "MICROSOFT", "" for anything else.
func providerOf(r *http.Request) string {
	switch name := strings.ToUpper(r.PathValue("provider")); name {
	case oidc.Google, oidc.Microsoft:
		if r.PathValue("provider") == strings.ToLower(name) {
			return name
		}
	}
	return ""
}

// oauthStart sends the browser to the provider. A connection needs the session of this browser,
// asked for by the app itself (Sec-Fetch-Site same-origin when the browser sends it).
func (a *authAPI) oauthStart(w http.ResponseWriter, r *http.Request, link bool) {
	name := providerOf(r)
	if name == "" {
		writeText(w, http.StatusNotFound, "not found")
		return
	}
	// Not available: not found, before anything else is looked at.
	on, err := a.auth.ProvidersOn(r.Context())
	if err != nil {
		a.internalError(w, r, "oauth")
		return
	}
	if !slices.Contains(on, name) {
		writeText(w, http.StatusNotFound, "not found")
		return
	}
	var session *auth.Identity
	if link {
		site := r.Header.Get("Sec-Fetch-Site")
		if site != "" && site != "same-origin" && site != "none" {
			a.oauthBack(w, r, oauthFailed)
			return
		}
		id, err := a.authenticate(r.Context(), r)
		switch {
		case errors.Is(err, auth.ErrNoSession):
			a.oauthBack(w, r, oauthFailed)
			return
		case err != nil:
			a.internalError(w, r, "oauth")
			return
		case !authz.Allow(id.Subject(), authz.ActionOwnSession):
			a.oauthBack(w, r, oauthFailed)
			return
		}
		session = &id
	}
	now := a.clock.Now()
	if !a.links.Take("oauth-start", oauthStartLimit, time.Minute, now).Allowed {
		w.Header().Set("Retry-After", "60")
		writeText(w, http.StatusTooManyRequests, "too many requests")
		return
	}
	start, err := a.auth.StartOAuth(r.Context(), name, session, cookieValue(r, SessionCookie), cookieValue(r, RefreshCookie))
	switch {
	case errors.Is(err, auth.ErrProviderOff):
		writeText(w, http.StatusNotFound, "not found")
		return
	case errors.Is(err, auth.ErrWrongState), errors.Is(err, auth.ErrDemoSession), errors.Is(err, auth.ErrNoSession):
		a.oauthBack(w, r, oauthFailed)
		return
	case err != nil:
		a.internalError(w, r, "oauth")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: BrowserCookie, Value: start.Browser, Path: "/", MaxAge: int(auth.OAuthStateTTL / time.Second),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, start.URL, http.StatusSeeOther)
}

// oauthCallback finishes the attempt and sends the browser into the app.
func (a *authAPI) oauthCallback(w http.ResponseWriter, r *http.Request) {
	name := providerOf(r)
	if name == "" {
		writeText(w, http.StatusNotFound, "not found")
		return
	}
	// The binding is used once, whatever comes of the attempt.
	http.SetCookie(w, &http.Cookie{Name: BrowserCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	q := r.URL.Query()
	result, err := a.auth.CompleteOAuth(r.Context(), name, q.Get("state"), q.Get("code"), cookieValue(r, BrowserCookie), q.Get("error"))
	switch {
	case errors.Is(err, auth.ErrProviderOff):
		writeText(w, http.StatusNotFound, "not found")
	case errors.Is(err, auth.ErrNotInvited):
		a.oauthBack(w, r, oauthNotInvited)
	case errors.Is(err, auth.ErrOAuthFailed), errors.Is(err, auth.ErrNoSession):
		a.oauthBack(w, r, oauthFailed)
	case err != nil:
		if r.Context().Err() == nil {
			a.log.Error("auth request failed", "what", "oauth", "class", "internal")
		}
		a.oauthBack(w, r, oauthFailed)
	default:
		if result.Tokens != nil {
			setAuthCookies(w, *result.Tokens, a.clock.Now())
		}
		// The app's guard sends a staff session on to its second factor.
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

// oauthBack sends the browser to the login page with the generic answer.
func (a *authAPI) oauthBack(w http.ResponseWriter, r *http.Request, answer string) {
	http.Redirect(w, r, "/login?oauth="+answer, http.StatusSeeOther)
}
