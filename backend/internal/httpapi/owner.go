package httpapi

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
)

// AccountHeader names the account a page belongs to. The cookies of a browser are the same in every tab, and they can change to another
// person's while a page is open: what that page sends would then be done to the other account. So a page says whose it is with every
// request, and one that does not fit the cookies is refused before anything runs (AUTH-AND-SECURITY §2).
const AccountHeader = "X-Schulkern-Account"

// ownerRule is why a changing route does not demand the header.
type ownerRule struct {
	// compare: a header that is there must fit all the same.
	compare bool
	reason  string
}

// withoutOwner are the changing routes under /auth/ that need no header. Every other one is refused without it, a new one too
// (TestOwner_everyChangingRoute).
var withoutOwner = map[string]ownerRule{
	"/auth/magic-link":             {false, "public: asks for a link"},
	"/auth/magic-link/check":       {false, "public: looks at a link"},
	"/auth/magic-link/confirm":     {false, "signs in, whoever was there before"},
	"/auth/invite/check":           {false, "public: looks at an invitation"},
	"/auth/invite/accept":          {false, "signs in, whoever was there before"},
	"/auth/demo/sign-in":           {false, "signs in, whoever was there before"},
	"/auth/password/sign-in":       {false, "signs in, whoever was there before"},
	"/auth/passkey/sign-in/begin":  {false, "signs in, whoever was there before"},
	"/auth/passkey/sign-in/finish": {false, "signs in, whoever was there before"},
	"/auth/device/code":            {false, "a tablet that shows its code has no person"},
	"/auth/device/state":           {false, "a tablet that shows its code has no person"},
	"/auth/refresh":                {true, "a page that starts asks who is there, a tablet has no person, and a page from before the header stays signed in"},
	"/auth/ws-ticket":              {true, "a tablet has no person, and a page from before the header connects again; the answer names the account"},
	"/auth/logout":                 {true, "the pairing page of a tablet signs out whoever is there, and a page from before the header can sign out"},
}

// OwnPage wraps the handler of a route that takes the session's cookies: pattern as http.ServeMux takes it ("POST /auth/password"). A
// changing request with a session and without the header is refused (400 "account_required") unless withoutOwner names its route, and one
// of a page that belongs to another account than the cookies always is (409 "other_account"). A reading request may leave the header out: a
// picture or a link carries none. A page from before the header stays signed in and can sign out; what it changes over HTTP gets the 400,
// which it shows as "Das hat nicht geklappt" until it is loaded again.
func OwnPage(sessions *auth.Service, log *slog.Logger, pattern string, next http.Handler) http.Handler {
	method, path, _ := strings.Cut(pattern, " ")
	rule, named := withoutOwner[path]
	if named && !rule.compare {
		return next
	}
	demanded := method != http.MethodGet && !named
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		account := r.Header.Get(AccountHeader)
		if account == "" && !demanded {
			next.ServeHTTP(w, r)
			return
		}
		holder, err := sessions.BrowserAccount(r.Context(), cookieValue(r, SessionCookie), cookieValue(r, RefreshCookie))
		if err != nil {
			dbfail.Log(log, "auth", "asking whose page it is", err)
			writeJSON(w, http.StatusInternalServerError, problem{Error: "internal"})
			return
		}
		if holder == "" || holder == account { // without a session the handler says so itself
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if account == "" {
			writeJSON(w, http.StatusBadRequest, problem{Error: "account_required"})
			return
		}
		writeJSON(w, http.StatusConflict, problem{Error: "other_account"})
	})
}
