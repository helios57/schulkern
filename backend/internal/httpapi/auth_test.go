package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var tokenInMail = regexp.MustCompile(`/login/confirm#([A-Za-z0-9_-]{43})(\s|$)`)

// site is the whole surface on a database clone: the handler with the real session engine, the
// job runner and a mailbox in the shared Mailpit.
type site struct {
	t       *testing.T
	handler http.Handler
	pool    *pgxpool.Pool
	clock   *clocktest.FakeClock
	runner  *jobs.Runner
	box     *testfx.Mailbox
	// The NgGoRPC server on the handler; sign-out closes a session's sockets.
	rpc      *wsgrpc.Server
	sessions *auth.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &site{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart())}
	s.box = testfx.NewMailbox(t, s.clock)
	s.runner = jobs.NewRunner(s.pool, s.clock, log)
	sessions := auth.New(auth.Options{Pool: s.pool, Clock: s.clock, Log: log, Mailer: s.box, BaseURL: "https://schule.example.ch", FieldKeys: testKeys(t)})
	sessions.Register(s.runner)
	s.sessions = sessions
	base, _ := url.Parse("https://schule.example.ch")
	s.rpc = NewRPCServer(base, sessions.Tickets(), nil)
	sessions.OnSessionEnd(func(id string) { CloseSession(s.rpc, id) })
	s.handler = NewHandler(Options{
		Web: build, Auth: sessions, Clock: s.clock, Log: log, RPC: s.rpc,
		School: SchoolSource{
			School:    func(ctx context.Context) (settings.School, error) { return settings.ReadSchool(ctx, s.pool) },
			ThemeCSS:  func(ctx context.Context) (string, error) { return settings.ThemeCSS(ctx, s.pool) },
			Theme:     func(ctx context.Context) (*corev1.ThemeState, error) { return settings.ReadTheme(ctx, s.pool) },
			Logo:      func(ctx context.Context) ([]byte, error) { return settings.ReadLogo(ctx, s.pool) },
			Languages: func(ctx context.Context) (settings.Languages, error) { return settings.ReadLanguages(ctx, s.pool) },
		},
	})
	return s
}

// do sends a request; body "" sends none. Cookies are sent as given.
func (s *site) do(method, target, body string, cookies []*http.Cookie, headers ...string) *http.Response {
	s.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	// As a page of the person who holds the cookies; a test of another page sets the header itself.
	account, err := s.sessions.BrowserAccount(req.Context(), cookieValue(req, SessionCookie), cookieValue(req, RefreshCookie))
	if err != nil {
		account = "unknown" // a test without a database behind it
	}
	req.Header.Set(AccountHeader, account)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec.Result()
}

func text(t *testing.T, res *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func decode[T any](t *testing.T, res *http.Response) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil {
		t.Fatalf("the answer is not JSON: %v", err)
	}
	return v
}

func (s *site) requestLink(email string) linkAnswer {
	s.t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email})
	res := s.do("POST", "/auth/magic-link", string(body), nil)
	if res.StatusCode != http.StatusOK {
		s.t.Fatalf("POST /auth/magic-link: %d %s", res.StatusCode, text(s.t, res))
	}
	return decode[linkAnswer](s.t, res)
}

func (s *site) quiesce() {
	s.t.Helper()
	if _, err := s.runner.RunDue(context.Background()); err != nil {
		s.t.Fatal(err)
	}
}

// token asks for a link for an active person and returns the token of the newest mail.
func (s *site) token(p seed.Person) string {
	s.t.Helper()
	if answer := s.requestLink(p.Email); !answer.Sent {
		s.t.Fatalf("no link was sent: %+v", answer)
	}
	s.quiesce()
	mails := s.box.To(s.t, p.Email)
	if len(mails) == 0 {
		s.t.Fatal("no mail")
	}
	m := tokenInMail.FindStringSubmatch(mails[0].Text)
	if m == nil {
		s.t.Fatalf("no link in the mail:\n%s", mails[0].Text)
	}
	return m[1]
}

func (s *site) signIn(p seed.Person) []*http.Cookie {
	s.t.Helper()
	return s.signInWith(p, nil)
}

// signInWith signs a person in in a browser that holds the cookies already.
func (s *site) signInWith(p seed.Person, cookies []*http.Cookie) []*http.Cookie {
	s.t.Helper()
	res := s.do("POST", "/auth/magic-link/confirm", `{"token":"`+s.token(p)+`"}`, cookies)
	if res.StatusCode != http.StatusOK {
		s.t.Fatalf("confirm: %d %s", res.StatusCode, text(s.t, res))
	}
	return res.Cookies()
}

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func cookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func hm(t time.Time) string { return t.Format(time.RFC3339) }

func TestAuth_signInWithALink_cookiesAndSession(t *testing.T) {
	s := newSite(t)
	start := testfx.FixtureStart()

	answer := s.requestLink(seed.Mirjam.Email)
	if want := (linkAnswer{Sent: true, At: hm(start), Remaining: 2}); answer != want {
		t.Fatalf("answer %+v, want %+v", answer, want)
	}
	s.quiesce()
	token := tokenInMail.FindStringSubmatch(s.box.To(t, seed.Mirjam.Email)[0].Text)[1]

	// Opening the link shows who signs in and sets no cookie.
	res := s.do("POST", "/auth/magic-link/check", `{"token":"`+token+`"}`, nil)
	if res.StatusCode != 200 || len(res.Cookies()) != 0 {
		t.Fatalf("check: %d with %d cookies", res.StatusCode, len(res.Cookies()))
	}
	if who := decode[person](t, res); !reflect.DeepEqual(who, person{Name: seed.Mirjam.Name(), Email: seed.Mirjam.Email, Locale: "de-CH"}) {
		t.Fatalf("check: %+v", who)
	}
	if n := s.count(`SELECT count(*) FROM auth_sessions`); n != 0 {
		t.Fatalf("%d sessions before the click", n)
	}

	// The click: the session, and its two cookies.
	res = s.do("POST", "/auth/magic-link/confirm", `{"token":"`+token+`"}`, nil)
	if res.StatusCode != 200 {
		t.Fatalf("confirm: %d %s", res.StatusCode, text(t, res))
	}
	if who := decode[person](t, res); who.Name != seed.Mirjam.Name() {
		t.Fatalf("confirm: %+v", who)
	}
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
	if got := res.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy %q under /auth/", got)
	}
	cookies := res.Cookies()
	if len(cookies) != 2 {
		t.Fatalf("%d cookies, want 2", len(cookies))
	}
	for name, maxAge := range map[string]int{SessionCookie: 15 * 60, RefreshCookie: 7 * 24 * 60 * 60} {
		c := cookieNamed(cookies, name)
		if c == nil {
			t.Fatalf("no cookie %s", name)
		}
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || c.MaxAge != maxAge || len(c.Value) != 43 {
			t.Errorf("%s: %+v; want HttpOnly, Secure, SameSite=Strict, Path=/, no Domain, Max-Age=%d", name, c, maxAge)
		}
	}
	// The names carry the __Host- prefix, and the header spells the attributes out.
	if SessionCookie != "__Host-session" || RefreshCookie != "__Host-refresh" {
		t.Fatal("the cookie names changed")
	}
	for _, header := range res.Header.Values("Set-Cookie") {
		for _, attribute := range []string{"; Path=/", "; HttpOnly", "; Secure", "; SameSite=Strict", "; Max-Age="} {
			if !strings.Contains(header, attribute) {
				t.Errorf("Set-Cookie %q lacks %q", strings.SplitN(header, "=", 2)[0], attribute)
			}
		}
		if strings.Contains(header, "Domain=") || strings.Contains(header, "Expires=") {
			t.Errorf("Set-Cookie %q has a Domain or an Expires", strings.SplitN(header, "=", 2)[0])
		}
	}

	// The session cookie is who she is; without it, or with the refresh cookie in its place, nobody.
	session := cookieNamed(cookies, SessionCookie)
	res = s.do("GET", "/auth/session", "", []*http.Cookie{session})
	if res.StatusCode != 200 || decode[person](t, res).Email != seed.Mirjam.Email {
		t.Fatalf("GET /auth/session: %d", res.StatusCode)
	}
	if res := s.do("GET", "/auth/session", "", nil); res.StatusCode != 401 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("without a cookie: %d", res.StatusCode)
	}
	asSession := *cookieNamed(cookies, RefreshCookie)
	asSession.Name = SessionCookie
	if res := s.do("GET", "/auth/session", "", []*http.Cookie{&asSession}); res.StatusCode != 401 {
		t.Fatalf("the refresh token as a session cookie: %d", res.StatusCode)
	}

	// The link worked once.
	if res := s.do("POST", "/auth/magic-link/confirm", `{"token":"`+token+`"}`, nil); res.StatusCode != http.StatusGone || len(res.Cookies()) != 0 {
		t.Fatalf("second confirm: %d with %d cookies", res.StatusCode, len(res.Cookies()))
	}
	if res := s.do("POST", "/auth/magic-link/check", `{"token":"`+token+`"}`, nil); res.StatusCode != http.StatusGone {
		t.Fatalf("check after use: %d", res.StatusCode)
	}
}

func TestAuth_linkOlderThanTenMinutesIsGone(t *testing.T) {
	s := newSite(t)
	token := s.token(seed.Mirjam)
	s.clock.Advance(11 * time.Minute)
	for _, path := range []string{"/auth/magic-link/check", "/auth/magic-link/confirm"} {
		res := s.do("POST", path, `{"token":"`+token+`"}`, nil)
		if res.StatusCode != http.StatusGone || len(res.Cookies()) != 0 || strings.TrimSpace(text(t, res)) != `{"error":"link_invalid"}` {
			t.Errorf("%s after 11 minutes: %d", path, res.StatusCode)
		}
	}
	if n := s.count(`SELECT count(*) FROM auth_sessions`); n != 0 {
		t.Fatalf("%d sessions", n)
	}
	// An unknown token gets the very same answer.
	res := s.do("POST", "/auth/magic-link/confirm", `{"token":"`+strings.Repeat("A", 43)+`"}`, nil)
	if res.StatusCode != http.StatusGone || strings.TrimSpace(text(t, res)) != `{"error":"link_invalid"}` {
		t.Errorf("unknown token: %d", res.StatusCode)
	}
}

// At most 3 links per address and hour; the answer says how many are left and from when there are
// more, and it is the same for an address nobody has (UJ-01.E7).
func TestAuth_threeLinksPerAddressAndHour(t *testing.T) {
	s := newSite(t)
	start := testfx.FixtureStart()
	type step struct {
		after time.Duration
		want  linkAnswer
	}
	steps := []step{
		{0, linkAnswer{Sent: true, At: hm(start), Remaining: 2}},
		{3 * time.Minute, linkAnswer{Sent: true, At: hm(start.Add(3 * time.Minute)), Remaining: 1}},
		{5 * time.Minute, linkAnswer{Sent: true, At: hm(start.Add(5 * time.Minute)), Remaining: 0, NextAt: hm(start.Add(time.Hour))}},
		// The fourth within the hour: nothing is sent; more links from one hour after the first.
		{6 * time.Minute, linkAnswer{Sent: false, At: hm(start.Add(6 * time.Minute)), Remaining: 0, NextAt: hm(start.Add(time.Hour))}},
		{time.Hour - time.Second, linkAnswer{Sent: false, At: hm(start.Add(time.Hour - time.Second)), Remaining: 0, NextAt: hm(start.Add(time.Hour))}},
		// The first has left the window: one link again, the next when the second leaves.
		{time.Hour, linkAnswer{Sent: true, At: hm(start.Add(time.Hour)), Remaining: 0, NextAt: hm(start.Add(time.Hour + 3*time.Minute))}},
	}
	spellings := []string{seed.Mirjam.Email, strings.ToUpper(seed.Mirjam.Email), " " + seed.Mirjam.Email + " "}
	for i, st := range steps {
		s.clock.Set(start.Add(st.after))
		// The count belongs to the address, however it is spelled.
		known := s.requestLink(spellings[i%len(spellings)])
		unknown := s.requestLink(seed.UnknownEmail)
		if known != st.want {
			t.Fatalf("request %d: %+v, want %+v", i+1, known, st.want)
		}
		if unknown != known {
			t.Fatalf("request %d for an unknown address: %+v; the known one got %+v", i+1, unknown, known)
		}
	}
	s.quiesce()
	// Four links were sent to the account (three in the first hour, one after it), none to the unknown address.
	if got := len(s.box.To(t, seed.Mirjam.Email)); got != 4 {
		t.Errorf("%d mails, want 4", got)
	}
	if got := len(s.box.To(t, seed.UnknownEmail)); got != 0 {
		t.Errorf("%d mails to the unknown address", got)
	}
	// A refused request queues nothing: 4 jobs per address.
	if got := s.count(`SELECT count(*) FROM background_jobs`); got != 8 {
		t.Errorf("%d jobs, want 8", got)
	}
	// Another address has its own count.
	if got := s.requestLink(seed.Karin.Email); !got.Sent || got.Remaining != 2 {
		t.Errorf("another address: %+v", got)
	}
}

// Byte for byte the same answer for an address with an account and one without (UJ-01.E1).
func TestAuth_sameAnswerForKnownAndUnknownAddresses(t *testing.T) {
	s := newSite(t)
	raw := func(email string) (int, http.Header, string) {
		body, _ := json.Marshal(map[string]string{"email": email})
		res := s.do("POST", "/auth/magic-link", string(body), nil)
		return res.StatusCode, res.Header, text(t, res)
	}
	// An active account, an invited one, and two addresses nobody has: request by request, up to
	// the limit and beyond it.
	for _, pair := range [][2]string{{seed.Karin.Email, seed.UnknownEmail}, {seed.Nora.Email, "x." + seed.UnknownEmail}} {
		for i := range 5 {
			knownStatus, knownHeader, knownBody := raw(pair[0])
			unknownStatus, unknownHeader, unknownBody := raw(pair[1])
			if knownStatus != 200 || knownStatus != unknownStatus || knownBody != unknownBody {
				t.Fatalf("request %d: with an account %d %s, without %d %s", i+1, knownStatus, knownBody, unknownStatus, unknownBody)
			}
			if len(knownHeader) != len(unknownHeader) {
				t.Fatalf("request %d: headers differ: %v / %v", i+1, knownHeader, unknownHeader)
			}
			for name, values := range knownHeader {
				if strings.Join(values, "\n") != strings.Join(unknownHeader.Values(name), "\n") {
					t.Errorf("request %d: header %s differs: %v / %v", i+1, name, values, unknownHeader.Values(name))
				}
			}
		}
	}
}

func TestAuth_refusesWhatIsNoRequest(t *testing.T) {
	s := newSite(t)
	for name, tc := range map[string]struct {
		path, body, want string
	}{
		"no address":          {"/auth/magic-link", `{"email":"mirjam"}`, "invalid_email"},
		"an empty address":    {"/auth/magic-link", `{"email":""}`, "invalid_email"},
		"no JSON":             {"/auth/magic-link", `email=mirjam@example.ch`, "bad_request"},
		"an unknown field":    {"/auth/magic-link", `{"email":"mirjam@example.ch","admin":true}`, "bad_request"},
		"a body of 5 KiB":     {"/auth/magic-link", `{"email":"` + strings.Repeat("a", 5<<10) + `@example.ch"}`, "bad_request"},
		"no token":            {"/auth/magic-link/check", `[]`, "bad_request"},
		"a token as a number": {"/auth/magic-link/confirm", `{"token":7}`, "bad_request"},
	} {
		res := s.do("POST", tc.path, tc.body, nil)
		if res.StatusCode != 400 || strings.TrimSpace(text(t, res)) != `{"error":"`+tc.want+`"}` {
			t.Errorf("%s: %d, want 400 %s", name, res.StatusCode, tc.want)
		}
	}
	// None of them counted against an address or queued anything.
	if got := s.requestLink(seed.Mirjam.Email); got.Remaining != 2 {
		t.Errorf("after the refused requests: %+v", got)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs`); n != 1 {
		t.Errorf("%d jobs, want 1", n)
	}
	// Only POST asks for a link, and no path under /auth/ falls back to the app.
	if res := s.do("GET", "/auth/magic-link", "", nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("GET /auth/magic-link: %d", res.StatusCode)
	}
}

// A page of another origin cannot make the browser post to /auth/ (http.CrossOriginProtection).
func TestAuth_refusesPostsFromOtherOrigins(t *testing.T) {
	s := newSite(t)
	cookies := s.signIn(seed.Mirjam)
	jobsBefore := s.count(`SELECT count(*) FROM background_jobs`)
	body := `{"email":"` + seed.Karin.Email + `"}`
	for name, headers := range map[string][]string{
		"Sec-Fetch-Site: cross-site": {"Sec-Fetch-Site", "cross-site"},
		"Sec-Fetch-Site: same-site":  {"Sec-Fetch-Site", "same-site"},
		"another Origin":             {"Origin", "https://evil.example"},
	} {
		if res := s.do("POST", "/auth/magic-link", body, nil, headers...); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: POST /auth/magic-link answered %d, want 403", name, res.StatusCode)
		}
		if res := s.do("POST", "/auth/logout", "", cookies, headers...); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: POST /auth/logout answered %d, want 403", name, res.StatusCode)
		}
		if res := s.do("POST", "/auth/refresh", "", cookies, headers...); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: POST /auth/refresh answered %d, want 403", name, res.StatusCode)
		}
	}
	if n := s.count(`SELECT count(*) FROM background_jobs`); n != jobsBefore {
		t.Errorf("a refused request queued a job")
	}
	if n := s.count(`SELECT count(*) FROM auth_sessions`); n != 1 {
		t.Errorf("a refused request ended the session")
	}
	// The app's own requests pass.
	for name, headers := range map[string][]string{
		"Sec-Fetch-Site: same-origin": {"Sec-Fetch-Site", "same-origin"},
		"the own Origin":              {"Origin", "http://example.com"}, // httptest's Host
	} {
		if res := s.do("POST", "/auth/magic-link", body, nil, headers...); res.StatusCode != 200 {
			t.Errorf("%s: %d, want 200", name, res.StatusCode)
		}
	}
}

func TestAuth_refreshRenewsTheSessionCookie(t *testing.T) {
	s := newSite(t)
	cookies := s.signIn(seed.Mirjam)
	session, refresh := cookieNamed(cookies, SessionCookie), cookieNamed(cookies, RefreshCookie)

	s.clock.Advance(15 * time.Minute)
	if res := s.do("GET", "/auth/session", "", []*http.Cookie{session}); res.StatusCode != 401 {
		t.Fatalf("after 15 minutes: %d", res.StatusCode)
	}
	// The browser has dropped the session cookie by now; it sends the refresh cookie alone.
	res := s.do("POST", "/auth/refresh", "", []*http.Cookie{refresh})
	if res.StatusCode != 200 || decode[person](t, res).Email != seed.Mirjam.Email {
		t.Fatalf("refresh: %d", res.StatusCode)
	}
	renewed := res.Cookies()
	newSession, sameRefresh := cookieNamed(renewed, SessionCookie), cookieNamed(renewed, RefreshCookie)
	if newSession == nil || sameRefresh == nil || newSession.Value == session.Value || sameRefresh.Value != refresh.Value {
		t.Fatalf("refreshed cookies: %+v", renewed)
	}
	// 15 minutes again; the refresh cookie keeps the end it had (7 days after the sign-in).
	if newSession.MaxAge != 15*60 || sameRefresh.MaxAge != 7*24*60*60-15*60 || !newSession.HttpOnly || !newSession.Secure || newSession.SameSite != http.SameSiteStrictMode {
		t.Fatalf("Max-Age %d and %d", newSession.MaxAge, sameRefresh.MaxAge)
	}
	if res := s.do("GET", "/auth/session", "", []*http.Cookie{newSession}); res.StatusCode != 200 {
		t.Fatalf("with the new cookie: %d", res.StatusCode)
	}

	// Without a session to refresh: 401, and the browser is told to drop both cookies.
	for name, sent := range map[string][]*http.Cookie{
		"no cookie":         nil,
		"an unknown cookie": {{Name: RefreshCookie, Value: strings.Repeat("A", 43)}},
		"a session cookie":  {newSession},
	} {
		res := s.do("POST", "/auth/refresh", "", sent)
		cleared := res.Cookies()
		if res.StatusCode != 401 || len(cleared) != 2 || cleared[0].MaxAge != -1 || cleared[1].MaxAge != -1 || cleared[0].Value != "" {
			t.Errorf("%s: %d, cookies %+v; want 401 and both cookies cleared", name, res.StatusCode, cleared)
		}
	}
}

// Sixteen refreshes of one session at once, over real connections: every one gets the same
// session cookie, and it is the one the server knows. Runs under -race.
func TestAuth_refreshesAtOnceGetTheSameCookie(t *testing.T) {
	s := newSite(t)
	refresh := cookieNamed(s.signIn(seed.Mirjam), RefreshCookie)
	s.clock.Advance(20 * time.Minute)
	server := httptest.NewServer(s.handler)
	defer server.Close()

	const tabs = 16
	values := make([]string, tabs)
	var wg sync.WaitGroup
	for i := range tabs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest("POST", server.URL+"/auth/refresh", nil)
			req.AddCookie(refresh)
			res, err := server.Client().Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			if c := cookieNamed(res.Cookies(), SessionCookie); res.StatusCode == 200 && c != nil {
				values[i] = c.Value
			}
		}()
	}
	wg.Wait()
	for i, value := range values {
		if value == "" || value != values[0] {
			t.Fatalf("refresh %d got %q, refresh 0 got %q; every tab must hold the same token", i, value, values[0])
		}
	}
	if res := s.do("GET", "/auth/session", "", []*http.Cookie{{Name: SessionCookie, Value: values[0]}}); res.StatusCode != 200 {
		t.Fatalf("the cookie every tab holds: %d", res.StatusCode)
	}
}

func TestAuth_logoutEndsTheSessionAndClearsTheCookies(t *testing.T) {
	s := newSite(t)
	cookies := s.signIn(seed.Mirjam)
	second := s.signIn(seed.Mirjam) // another device

	res := s.do("POST", "/auth/logout", "", cookies)
	cleared := res.Cookies()
	if res.StatusCode != http.StatusNoContent || len(cleared) != 2 {
		t.Fatalf("logout: %d with %d cookies", res.StatusCode, len(cleared))
	}
	for _, c := range cleared {
		if c.Value != "" || c.MaxAge != -1 || !c.HttpOnly || !c.Secure || c.Path != "/" || c.SameSite != http.SameSiteStrictMode {
			t.Errorf("cleared cookie %+v", c)
		}
	}
	if res := s.do("GET", "/auth/session", "", cookies); res.StatusCode != 401 {
		t.Fatalf("after logout: %d", res.StatusCode)
	}
	if res := s.do("POST", "/auth/refresh", "", cookies); res.StatusCode != 401 {
		t.Fatalf("refresh after logout: %d", res.StatusCode)
	}
	// The other device stays signed in; it signs out with its refresh cookie alone.
	if res := s.do("GET", "/auth/session", "", second); res.StatusCode != 200 {
		t.Fatalf("the other device: %d", res.StatusCode)
	}
	if res := s.do("POST", "/auth/logout", "", []*http.Cookie{cookieNamed(second, RefreshCookie)}); res.StatusCode != http.StatusNoContent {
		t.Fatalf("logout by the refresh cookie: %d", res.StatusCode)
	}
	if n := s.count(`SELECT count(*) FROM auth_sessions`); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
	// Signing out without a session is fine too.
	if res := s.do("POST", "/auth/logout", "", nil); res.StatusCode != http.StatusNoContent {
		t.Fatalf("logout without a session: %d", res.StatusCode)
	}
}

// A broken database is a 500 without a detail, never "no session" or "invalid link".
func TestAuth_databaseErrorsAnswer500(t *testing.T) {
	s := newSite(t)
	cookies := s.signIn(seed.Mirjam)
	token := s.token(seed.Mirjam)
	if _, err := s.pool.Exec(context.Background(), `ALTER TABLE auth_sessions RENAME TO gone_1; ALTER TABLE auth_email_tokens RENAME TO gone_2; ALTER TABLE background_jobs RENAME TO gone_3`); err != nil {
		t.Fatal(err)
	}
	for name, res := range map[string]*http.Response{
		"session":    s.do("GET", "/auth/session", "", cookies),
		"refresh":    s.do("POST", "/auth/refresh", "", cookies),
		"logout":     s.do("POST", "/auth/logout", "", cookies),
		"check":      s.do("POST", "/auth/magic-link/check", `{"token":"`+token+`"}`, nil),
		"confirm":    s.do("POST", "/auth/magic-link/confirm", `{"token":"`+token+`"}`, nil),
		"magic-link": s.do("POST", "/auth/magic-link", `{"email":"`+seed.Karin.Email+`"}`, nil),
	} {
		if body := strings.TrimSpace(text(t, res)); res.StatusCode != 500 || body != `{"error":"internal"}` || len(res.Cookies()) != 0 {
			t.Errorf("%s: %d %s", name, res.StatusCode, body)
		}
	}
}

func TestSchool_themeAndNameArePublicAndRevalidated(t *testing.T) {
	s := newSite(t)
	res := s.do("GET", "/theme.css", "", nil)
	css := text(t, res)
	etag := res.Header.Get("ETag")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/css; charset=utf-8" || res.Header.Get("Cache-Control") != "no-cache" ||
		css != settings.CSSOf(settings.DefaultTheme()) || !regexp.MustCompile(`^"[0-9a-f]{24}"$`).MatchString(etag) {
		t.Fatalf("GET /theme.css: %d %q %q", res.StatusCode, res.Header, css)
	}
	if res.Header.Get("Content-Security-Policy") == "" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("the security headers are missing on /theme.css")
	}
	if res := s.do("GET", "/theme.css", "", nil, "If-None-Match", etag); res.StatusCode != http.StatusNotModified || text(t, res) != "" {
		t.Fatalf("revalidation: %d", res.StatusCode)
	}

	res = s.do("GET", "/school.json", "", nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("GET /school.json: %d", res.StatusCode)
	}
	nameTag := res.Header.Get("ETag")
	// No sign-in provider without a configured one (slice 1C.4): an empty list.
	if got := decode[map[string]any](t, res); got["name"] != seed.SchoolName || got["short_name"] != seed.SchoolShortName ||
		got["providers"] == nil || len(got["providers"].([]any)) != 0 || got["theme_version"] != 0.0 || got["logo"] != false || got["default_scheme"] != "device" || got["default_language"] != "de-CH" || len(got["languages"].([]any)) != 4 || len(got) != 8 {
		t.Fatalf("school: %v", got)
	}
	// A renamed school shows at the next load: the ETag follows the content.
	if err := settings.SetSchool(context.Background(), s.pool, s.clock.Now(), settings.School{Name: "Schule am See", ShortName: "See"}); err != nil {
		t.Fatal(err)
	}
	res = s.do("GET", "/school.json", "", nil, "If-None-Match", nameTag)
	if res.StatusCode != 200 || decode[map[string]any](t, res)["name"] != "Schule am See" {
		t.Fatalf("after the rename: %d", res.StatusCode)
	}
	// The privacy notice the login page links (slice 1B.1), once the school has one.
	if err := settings.SaveSchool(context.Background(), s.pool, s.clock.Now(), settings.School{Name: "Schule am See", ShortName: "See", PrivacyURL: "https://www.example.ch/datenschutz"}); err != nil {
		t.Fatal(err)
	}
	res = s.do("GET", "/school.json", "", nil)
	if got := decode[map[string]any](t, res); got["privacy_url"] != "https://www.example.ch/datenschutz" || got["short_name"] != "See" {
		t.Fatalf("with a privacy notice: %v", got)
	}

	// Without the database: 503, no detail.
	if _, err := s.pool.Exec(context.Background(), `ALTER TABLE school_settings RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/theme.css", "/logo.png", "/school.json"} {
		if res := s.do("GET", path, "", nil); res.StatusCode != http.StatusServiceUnavailable || text(t, res) != "not ready\n" {
			t.Errorf("%s without the table: %d", path, res.StatusCode)
		}
	}
	// A handler without a school source and without the session engine has none of the routes.
	bare := NewHandler(Options{Web: build})
	for _, target := range []string{"/theme.css", "/logo.png", "/school.json"} {
		if res, _ := get(t, bare, "GET", target); res.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s without a school source: %d", target, res.StatusCode)
		}
	}
	rec := httptest.NewRecorder()
	bare.ServeHTTP(rec, httptest.NewRequest("POST", "/auth/magic-link", strings.NewReader(`{}`)))
	// Every path under /auth/ belongs to the server: without the route it is not found (slice K10;
	// the demo routes of an installation without the demo mode, UJ-13.E7).
	if rec.Code != http.StatusNotFound {
		t.Errorf("POST /auth/magic-link without the session engine: %d", rec.Code)
	}
}

func TestLimiter_slidingWindow(t *testing.T) {
	var l Limiter
	t0 := testfx.FixtureStart()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	take := func(d time.Duration) Decision { return l.Take("a", 3, time.Hour, at(d)) }

	if got := take(0); got != (Decision{Allowed: true, Remaining: 2}) {
		t.Fatalf("1st: %+v", got)
	}
	if got := take(10 * time.Minute); got != (Decision{Allowed: true, Remaining: 1}) {
		t.Fatalf("2nd: %+v", got)
	}
	if got := take(20 * time.Minute); got != (Decision{Allowed: true, Remaining: 0, FreeAt: at(time.Hour)}) {
		t.Fatalf("3rd: %+v", got)
	}
	if got := take(30 * time.Minute); got != (Decision{Allowed: false, Remaining: 0, FreeAt: at(time.Hour)}) {
		t.Fatalf("4th: %+v", got)
	}
	// A refused hit is not recorded: it does not push the free time back.
	if got := take(time.Hour - time.Nanosecond); got != (Decision{Allowed: false, Remaining: 0, FreeAt: at(time.Hour)}) {
		t.Fatalf("just before the hour: %+v", got)
	}
	if got := take(time.Hour); got != (Decision{Allowed: true, Remaining: 0, FreeAt: at(70 * time.Minute)}) {
		t.Fatalf("at the hour: %+v", got)
	}
	// Other keys are untouched; a key whose hits have all left the window starts over.
	if got := l.Take("b", 3, time.Hour, at(time.Hour)); got != (Decision{Allowed: true, Remaining: 2}) {
		t.Fatalf("another key: %+v", got)
	}
	if got := take(3 * time.Hour); got != (Decision{Allowed: true, Remaining: 2}) {
		t.Fatalf("after a quiet time: %+v", got)
	}
	// The sweep dropped the idle key.
	if l.size() != 1 {
		t.Fatalf("%d keys remembered, want 1", l.size())
	}
	// A limit of zero allows nothing and remembers nothing.
	if got := l.Take("c", 0, time.Hour, at(3*time.Hour)); got.Allowed || got.Remaining != 0 || l.size() != 1 {
		t.Fatalf("limit 0: %+v, %d keys", got, l.size())
	}
}

func TestLimiter_isCappedAndEvictsTheOldestKey(t *testing.T) {
	var l Limiter
	t0 := testfx.FixtureStart()
	for i := range limiterMaxKeys {
		if !l.Take("address-"+strconv.Itoa(i), 3, time.Hour, t0).Allowed {
			t.Fatalf("key %d was refused below the cap", i)
		}
	}
	// Full: a new key is still served and evicts the oldest key; nobody is refused for a full
	// limiter, so a flood of made-up addresses cannot lock everybody out.
	if got := l.Take("one-more", 3, time.Hour, t0.Add(time.Minute)); !got.Allowed || got.Remaining != 2 {
		t.Fatalf("a new key when full: %+v", got)
	}
	if l.size() != limiterMaxKeys {
		t.Fatalf("%d keys, want the cap %d", l.size(), limiterMaxKeys)
	}
	l.mu.Lock()
	_, oldest := l.hits["address-0"]
	_, second := l.hits["address-1"]
	l.mu.Unlock()
	if oldest || !second {
		t.Fatalf("address-0 kept: %v, address-1 kept: %v; want only the oldest evicted", oldest, second)
	}
	// A known key still counts as usual.
	if got := l.Take("address-7", 3, time.Hour, t0.Add(time.Minute)); !got.Allowed || got.Remaining != 1 {
		t.Fatalf("a known key when full: %+v", got)
	}
	// An hour later the idle keys are swept.
	if got := l.Take("later", 3, time.Hour, t0.Add(time.Hour)); !got.Allowed {
		t.Fatalf("after the window: %+v", got)
	}
	if l.size() != 3 { // one-more and address-7 (hit a minute later) and the new key
		t.Fatalf("%d keys after the sweep, want 3", l.size())
	}
}

// Many goroutines on one key: exactly `limit` hits are allowed. Runs under -race.
func TestLimiter_concurrentTakes(t *testing.T) {
	var l Limiter
	t0 := testfx.FixtureStart()
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.Take("mirjam@example.ch", 3, time.Hour, t0).Allowed {
				allowed.Add(1)
			}
			l.Take("other", 3, time.Hour, t0)
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 3 {
		t.Fatalf("%d hits allowed, want 3", got)
	}
}

// The lock of one key admits one holder at a time; another key (another shard) is not held up.
func TestShardedMutex(t *testing.T) {
	var m shardedMutex
	var inside, most atomic.Int32
	var wg sync.WaitGroup
	shared := 0 // guarded by the lock of "session-a": the race detector reports a lock that does not lock
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := m.lock("session-a")
			defer unlock()
			if now := inside.Add(1); now > most.Load() {
				most.Store(now)
			}
			shared++
			inside.Add(-1)
		}()
	}
	wg.Wait()
	if most.Load() != 1 || shared != 32 {
		t.Fatalf("up to %d holders at once, %d of 32 entries", most.Load(), shared)
	}

	// While "session-a" is held, a key of another shard is free. Find one: 256 shards, so a few tries.
	held := m.lock("session-a")
	defer held()
	free := make(chan struct{})
	go func() {
		for i := range 64 {
			key := "session-" + strconv.Itoa(i)
			if shardOf(key) != shardOf("session-a") {
				m.lock(key)()
				close(free)
				return
			}
		}
	}()
	select {
	case <-free:
	case <-time.After(5 * time.Second):
		t.Fatal("a key of another shard waited for the lock of session-a")
	}
}
