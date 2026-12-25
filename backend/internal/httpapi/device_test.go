package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The paired devices over HTTP (slice 3A.5; REQ-CUST-GOV-020; UJ-11.S6, E6, E27).

const tabletAgent = "Mozilla/5.0 (iPad; CPU OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/604.1"

// keep returns the cookies a browser holds after an answer.
func keep(before []*http.Cookie, res *http.Response) []*http.Cookie {
	out := slices.Clone(before)
	for _, c := range res.Cookies() {
		out = slices.DeleteFunc(out, func(o *http.Cookie) bool { return o.Name == c.Name })
		if c.MaxAge > 0 {
			out = append(out, c)
		}
	}
	return out
}

// tablet pairs a tablet and returns its cookies: its session's and its refresh token.
func (s *site) tablet() []*http.Cookie {
	s.t.Helper()
	res := s.do("POST", "/auth/device/code", "{}", nil, "User-Agent", tabletAgent)
	cookies := keep(nil, res)
	code := decode[struct{ Code string }](s.t, res).Code
	err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		var by string
		if err := tx.QueryRow(context.Background(), `SELECT user_id::text FROM users ORDER BY user_id LIMIT 1`).Scan(&by); err != nil {
			return err
		}
		_, err := auth.PairDevice(context.Background(), tx, s.clock.Now(), code, "Küchentablet", "kitchen", by)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return keep(cookies, s.do("POST", "/auth/refresh", "", cookies))
}

func (s *site) who(cookies []*http.Cookie) (person, *http.Response) {
	s.t.Helper()
	res := s.do("GET", "/auth/session", "", cookies)
	if res.StatusCode != http.StatusOK {
		return person{}, res
	}
	return decode[person](s.t, res), res
}

// Opening /device on a paired tablet (Back, a bookmark) unpairs nothing.
func TestDevice_thePageOfAPairedTabletKeepsItPaired(t *testing.T) {
	s := newSite(t)
	cookies := s.tablet()
	res := s.do("POST", "/auth/device/code", "{}", cookies)
	if res.StatusCode != http.StatusOK || len(res.Cookies()) != 0 || !decode[struct{ Paired bool }](t, res).Paired {
		t.Errorf("a code for a paired tablet: %d, cookies %v", res.StatusCode, res.Cookies())
	}
	if p, _ := s.who(cookies); p.Device != "kitchen" {
		t.Errorf("the tablet afterwards: %+v", p)
	}
	if n := s.count(`SELECT count(*) FROM device_codes`); n != 0 {
		t.Errorf("%d codes are open", n)
	}
	// One whose pairing has ended gets its code.
	s.clock.Advance(91 * 24 * time.Hour)
	if res := s.do("POST", "/auth/device/code", "{}", cookies); decode[struct{ Code string }](t, res).Code == "" || cookieNamed(res.Cookies(), DeviceCookie) == nil {
		t.Error("no code after the pairing ended")
	}
}

// A person who signs in on a paired tablet is signed out after the school's minutes without use; on her own device nothing changes.
func TestDevice_aPersonOnTheTabletHasAShortSession(t *testing.T) {
	s := newSite(t)
	tablet := s.tablet()
	if _, err := s.pool.Exec(context.Background(), `UPDATE school_settings SET device_person_minutes = 20`); err != nil {
		t.Fatal(err)
	}
	link := s.token(seed.Mirjam)
	res := s.do("POST", "/auth/magic-link/confirm", `{"token":"`+link+`"}`, tablet)
	cookies := keep(tablet, res)
	if c := cookieNamed(res.Cookies(), RefreshCookie); c == nil || c.MaxAge != 20*60 {
		t.Errorf("the refresh cookie on the tablet: %+v", c)
	}
	if p := decode[person](t, res); p.IdleMinutes != 20 || p.Device != "" {
		t.Errorf("who signed in: %+v", p)
	}
	// Every use moves the end.
	for range 4 {
		s.clock.Advance(19 * time.Minute)
		res := s.do("POST", "/auth/refresh", "", cookies)
		if p := decode[person](t, res); p.IdleMinutes != 20 {
			t.Fatalf("after 19 minutes: %+v", p)
		}
		cookies = keep(cookies, res)
	}
	var session string
	if err := s.pool.QueryRow(context.Background(), `SELECT session_id::text FROM auth_sessions WHERE idle_minutes = 20`).Scan(&session); err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(19 * time.Minute)
	if err := s.sessions.EndIdle(context.Background(), session); err != nil || s.count(`SELECT count(*) FROM auth_sessions WHERE idle_minutes = 20`) != 1 {
		t.Errorf("a session in use was ended: %v", err)
	}
	s.clock.Advance(time.Minute)
	if err := s.sessions.EndIdle(context.Background(), session); err != nil || s.count(`SELECT count(*) FROM auth_sessions WHERE idle_minutes = 20`) != 0 {
		t.Errorf("a session that nobody uses goes on: %v", err)
	}
	// The tablet is its view again.
	if p := decode[person](t, s.do("POST", "/auth/refresh", "", cookies)); p.Device != "kitchen" {
		t.Errorf("the tablet afterwards: %+v", p)
	}

	own := s.signIn(seed.Mirjam)
	if c := cookieNamed(own, RefreshCookie); c.MaxAge != int(auth.RefreshTTL/time.Second) {
		t.Errorf("the refresh cookie on her own device: %+v", c)
	}
	if p, _ := s.who(own); p.IdleMinutes != 0 {
		t.Errorf("her own device: %+v", p)
	}
	// A device cookie that is no pairing shortens nothing and leaves her cookies alone.
	if p, res := s.who(append(slices.Clone(own), &http.Cookie{Name: DeviceCookie, Value: strings.Repeat("x", 43)})); p.IdleMinutes != 0 || len(res.Cookies()) != 0 {
		t.Errorf("a cookie of no pairing: %+v, %v", p, res.Cookies())
	}
	// Signed in with Google or Microsoft: the provider's way back brings no cookie of the tablet, the first request of the page does.
	device := cookieNamed(tablet, DeviceCookie)
	p, res := s.who(append(slices.Clone(own), device))
	if c := cookieNamed(res.Cookies(), RefreshCookie); p.IdleMinutes != 20 || c == nil || c.MaxAge != 20*60 {
		t.Errorf("after a provider's sign-in on the tablet: %+v, %+v", p, c)
	}
}

// The pairing page asks twice a second. Beside a person it asks her to sign out first, and its questions never count as a use of her session: on
// a tablet of the school it ends after the minutes without use.
func TestDevice_thePairingPageNeverUsesAPersonsSession(t *testing.T) {
	s := newSite(t)
	tablet := s.tablet()
	cookies := keep(tablet, s.do("POST", "/auth/magic-link/confirm", `{"token":"`+s.token(seed.Mirjam)+`"}`, tablet))
	// The pairing ends while she is signed in: the page has no view to go back to.
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM device_pairings`); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		SignedIn string `json:"signed_in"`
		Code     string
		Error    string
	}
	ask := func(path string) answer {
		t.Helper()
		res := s.do("POST", path, "{}", cookies)
		if len(res.Cookies()) != 0 && path != "/auth/device/code" {
			t.Fatalf("%s changes the cookies %v", path, res.Cookies())
		}
		cookies = keep(cookies, res)
		return decode[answer](t, res)
	}
	if got := ask("/auth/device/code"); got.SignedIn != "Mirjam Keller" || got.Code != "" {
		t.Errorf("a code beside Mirjam: %+v", got)
	}
	for range 14 {
		s.clock.Advance(time.Minute)
		if got := ask("/auth/device/state"); got.SignedIn != "Mirjam Keller" {
			t.Fatalf("while she is signed in: %+v", got)
		}
	}
	s.clock.Advance(time.Minute)
	if got := ask("/auth/device/state"); got.SignedIn != "" || got.Error != "device_ended" {
		t.Errorf("after 15 minutes without use: %+v", got)
	}
	if res := s.do("POST", "/auth/refresh", "", cookies); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("her session goes on: %d", res.StatusCode)
	}
	if got := ask("/auth/device/code"); got.Code == "" {
		t.Errorf("no code once she is gone: %+v", got)
	}
	// Who signs in in another tab while the code is shown stays signed in.
	own := append(s.signIn(seed.Mirjam), cookieNamed(cookies, DeviceCookie))
	if res := s.do("POST", "/auth/device/state", "", own); len(res.Cookies()) != 0 || decode[answer](t, res).SignedIn == "" {
		t.Errorf("beside a new sign-in: %d, %v", res.StatusCode, res.Cookies())
	}
}

// Every HTTP route with the cookies of a paired tablet: it is the tablet's own answer or that of nobody, never a person's. A new route
// needs a row here. key: the route takes an API key and no cookie; the real binary is asked in TestTablet_onlyItsView.
func TestDevice_everyRouteWithTheTabletsCookies(t *testing.T) {
	type row struct {
		request, body string
		want          int
	}
	const key = -1
	rows := map[string]row{
		// Its own: who it is, its session, its ticket, its page.
		`"GET /auth/session"`:  {"GET /auth/session", "", 200},
		`"/auth/refresh"`:      {"POST /auth/refresh", "", 200},
		`"/auth/device/code"`:  {"POST /auth/device/code", "{}", 200},
		`"/auth/device/state"`: {"POST /auth/device/state", "", 200},
		`"/auth/ws-ticket"`:    {"POST /auth/ws-ticket", "", 200},
		`"GET "+RPCPath`:       {want: key}, // a ticket and no cookie
		// A person's.
		`"/auth/totp/setup"`:                {"POST /auth/totp/setup", "{}", 401},
		`"/auth/totp/activate"`:             {"POST /auth/totp/activate", `{"code":"123456"}`, 401},
		`"/auth/totp/verify"`:               {"POST /auth/totp/verify", `{"code":"123456"}`, 401},
		`"/auth/recovery/verify"`:           {"POST /auth/recovery/verify", `{"code":"x"}`, 401},
		`"GET /auth/totp/qr.svg"`:           {"GET /auth/totp/qr.svg", "", 401},
		`"/auth/passkey/begin"`:             {"POST /auth/passkey/begin", "{}", 401},
		`"/auth/passkey/finish"`:            {"POST /auth/passkey/finish", "{}", 401},
		`"/auth/passkey/verify/begin"`:      {"POST /auth/passkey/verify/begin", "{}", 401},
		`"/auth/passkey/verify/finish"`:     {"POST /auth/passkey/verify/finish", "{}", 401},
		`"/auth/password"`:                  {"POST /auth/password", `{"password":"ein langes Passwort"}`, 401},
		`"GET /auth/oauth/{provider}/link"`: {"GET /auth/oauth/google/link", "", 303},
		`"GET "+f.path`:                     {"GET " + DocsOpenAPIPath, "", 401},
		// Open to everybody: signing in, and what the school shows everyone.
		`"/auth/magic-link"`:                     {"POST /auth/magic-link", `{"email":"x"}`, 400},
		`"/auth/magic-link/check"`:               {"POST /auth/magic-link/check", `{"token":"x"}`, 410},
		`"/auth/magic-link/confirm"`:             {"POST /auth/magic-link/confirm", `{"token":"x"}`, 410},
		`"/auth/invite/check"`:                   {"POST /auth/invite/check", `{"token":"x"}`, 410},
		`"/auth/invite/accept"`:                  {"POST /auth/invite/accept", `{"token":"x","locale":"de-CH"}`, 410},
		`"/auth/passkey/sign-in/begin"`:          {"POST /auth/passkey/sign-in/begin", "{}", 200},
		`"/auth/passkey/sign-in/finish"`:         {"POST /auth/passkey/sign-in/finish", "{}", 400},
		`"/auth/password/sign-in"`:               {"POST /auth/password/sign-in", `{"email":"x@example.ch","password":"x"}`, 401},
		`"GET /auth/oauth/{provider}/start"`:     {"GET /auth/oauth/google/start", "", 303},
		`"GET /auth/oauth/{provider}/callback"`:  {"GET /auth/oauth/google/callback", "", 303},
		`"GET /auth/demo/profiles"`:              {"GET /auth/demo/profiles", "", 404},
		`"/auth/demo/sign-in"`:                   {"POST /auth/demo/sign-in", "{}", 404},
		`"/auth/logout"`:                         {"POST /auth/logout", "", 204},
		`"GET /healthz"`:                         {"GET /healthz", "", 200},
		`"GET /readyz"`:                          {"GET /readyz", "", 200},
		`"GET /theme.css"`:                       {"GET /theme.css", "", 200},
		`"GET /logo.png"`:                        {"GET /logo.png", "", 404}, // no logo yet
		`"GET /school.json"`:                     {"GET /school.json", "", 200},
		`"GET "+DocsPagePath`:                    {"GET " + DocsPagePath, "", 200},
		`"GET /"`:                                {"GET /", "", 200},
		`"GET /auth/"`:                           {"GET /auth/x", "", 404},
		`"POST /auth/"`:                          {"POST /auth/x", "", 404},
		`"GET /gallery/"`:                        {"GET /gallery/", "", 404},
		`"GET /gallery/{sha}/{$}"`:               {"GET /gallery/x/", "", 404},
		`"GET /gallery/{sha}/{name}"`:            {"GET /gallery/x/y", "", 404},
		`method+" /api/"`:                        {"GET /api/x", "", 404},
		`"GET /ical/"`:                           {"GET /ical/", "", 404},
		`"GET /ical/v1/{file}"`:                  {"GET /ical/v1/x.ics", "", 404},
		`"POST "+APIPrefix+"{service}/{method}"`: {want: key},
		`"POST "+MCPPath`:                        {want: key},
		`m+" "+MCPPath`:                          {want: key},
		`"GET /feedback/export"`:                 {want: key},
		`"POST /feedback/{number}/close"`:        {want: key},
		`"GET /feedback/{number}/image"`:         {want: key},
		`"GET /feedback/"`:                       {want: key},
		`"POST /feedback/"`:                      {want: key},
		`pattern`:                                {want: key}, // a feature's own routes (app.go): they take the session of a person
		`"POST "+pattern`:                        {want: key}, // the helper every POST above goes through
	}
	s, _ := newOAuthSite(t, nil)
	if _, err := s.pool.Exec(context.Background(), `UPDATE school_settings SET sign_in_google = true`); err != nil {
		t.Fatal(err)
	}
	cookies := s.tablet()
	if to := s.do("GET", "/auth/oauth/google/link", "", cookies).Header.Get("Location"); to != "/login?oauth=failed" {
		t.Errorf("the tablet links an account with a provider: %s", to)
	}
	for name, r := range rows {
		if r.want == key {
			continue
		}
		method, target, _ := strings.Cut(r.request, " ")
		if res := s.do(method, target, r.body, cookies); res.StatusCode != r.want {
			t.Errorf("%s with the tablet's cookies: %d, want %d", name, res.StatusCode, r.want)
		}
	}

	found := map[string]bool{}
	route := regexp.MustCompile(`(?:mux\.Handle(?:Func)?|\bpost)\(([^,]+), `)
	err := filepath.WalkDir("..", func(path string, _ os.DirEntry, err error) error {
		if strings.Contains(filepath.ToSlash(path), "/testfx/") || err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range route.FindAllStringSubmatch(string(raw), -1) {
			found[m[1]] = true
			if _, ok := rows[m[1]]; !ok {
				t.Errorf("the route %s (%s) has no row: what does a paired tablet get there?", m[1], path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range rows {
		if !found[name] {
			t.Errorf("the row %s has no route any more", name)
		}
	}
}

// A sign-in that its person leaves while it is finished causes no error in the log (#105); one whose database is gone does.
func TestDevice_aSignInThatIsLeftCausesNoError(t *testing.T) {
	s := newSite(t)
	var logs bytes.Buffer
	a := &authAPI{auth: s.sessions, clock: s.clock, log: slog.New(slog.NewTextHandler(&logs, nil))}
	signIn := func(ctx context.Context) string {
		logs.Reset()
		r := httptest.NewRequest(http.MethodPost, "/auth/x", nil).WithContext(ctx)
		r.AddCookie(&http.Cookie{Name: DeviceCookie, Value: strings.Repeat("x", 43)})
		a.signInAs(httptest.NewRecorder(), r, &auth.Identity{}, auth.Tokens{})
		a.setPerson(httptest.NewRecorder(), r, &auth.Identity{}, auth.Tokens{}, true)
		return logs.String()
	}
	left, leave := context.WithCancel(context.Background())
	leave()
	if got := signIn(left); got != "" {
		t.Errorf("she left: %s", got)
	}
	s.pool.Close()
	got := signIn(context.Background())
	for _, want := range []string{"auth: ending the sign-in failed", "auth: shortening the session on a shared device failed"} {
		if !strings.Contains(got, want) {
			t.Errorf("without a database: no %q in %s", want, got)
		}
	}
}
