//go:build e2e

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

type harness struct {
	t     *testing.T
	ready ready
	done  chan error
	// held is the one connection of the test's own statements; mu serves them one after another.
	mu   sync.Mutex
	held *pgx.Conn
	// sockets are those of the RPC clients (rpcAs).
	sockets []*testfx.Socket
	// secrets are the authenticator apps of the people signed in by fullSession, by address.
	secrets map[string]string
}

// stop ends the server at the end of its test. A connection that a client opened and never used is closed first: net/http waits five seconds before it
// counts one as idle.
func (h *harness) stop() {
	http.DefaultClient.CloseIdleConnections()
	h.call("POST", "/shutdown", "")
	<-h.done
}

// save ends the server, which keeps its database as a template (SCHULKERN_E2E_SAVE_AS). Everything of the test's own is closed before: the server would
// wait for the sockets, and a database with a connection cannot become a template.
func (h *harness) save() {
	h.t.Helper()
	h.letGo()
	for _, s := range h.sockets {
		s.Close()
	}
	http.DefaultClient.CloseIdleConnections()
	if code, _ := h.call("POST", "/shutdown", ""); code != http.StatusAccepted {
		h.t.Fatalf("/shutdown: %d", code)
	}
	if err := <-h.done; err != nil {
		h.t.Fatal(err)
	}
}

// onClone runs a statement of the test on the server's clone.
func (h *harness) onClone(do func(ctx context.Context, conn *pgx.Conn) error) error {
	h.t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	ctx := context.Background()
	if h.held == nil {
		admin, err := testfx.AdminConfig()
		if err != nil {
			h.t.Fatal(err)
		}
		cfg := admin.Copy()
		cfg.Database = h.ready.Database
		if h.held, err = pgx.ConnectConfig(ctx, cfg); err != nil {
			h.t.Fatal(err)
		}
		h.t.Cleanup(h.letGo)
	}
	return do(ctx, h.held)
}

// letGo closes the connection: a clone that is saved as a template must have none.
func (h *harness) letGo() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held != nil {
		_ = h.held.Close(context.Background())
		h.held = nil
	}
}

func startHarness(t *testing.T, extra map[string]string) *harness {
	t.Helper()
	env := map[string]string{"SCHULKERN_ENV": "development", testfx.EnvMailpitURL: os.Getenv(testfx.EnvMailpitURL), "SCHULKERN_E2E_FIELD_KEYS": fieldKeys}
	for k, v := range extra {
		env[k] = v
	}

	out, in := io.Pipe()
	h := &harness{t: t, done: make(chan error, 1)}
	go func() {
		h.done <- run(context.Background(), func(k string) string { return env[k] }, in)
		in.Close()
	}()
	line, err := bufio.NewReader(out).ReadBytes('\n')
	if err != nil {
		t.Fatalf("no ready line: %v (run: %v)", err, <-h.done)
	}
	if err := json.Unmarshal(line, &h.ready); err != nil {
		t.Fatalf("ready line %q: %v", line, err)
	}
	return h
}

func (h *harness) call(method, path, body string) (int, string) {
	h.t.Helper()
	req, _ := http.NewRequest(method, h.ready.Control+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.ready.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(bytes.TrimSpace(b))
}

func databaseExists(t *testing.T, name string) bool {
	t.Helper()
	admin, err := testfx.AdminConfig()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ConnectConfig(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	var exists bool
	if err := conn.QueryRow(context.Background(),
		"SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	return exists
}

func TestRun_servesOnItsOwnCloneAndCleansUp(t *testing.T) {
	atRest := testfx.GoroutineBaseline(t)
	h := startHarness(t, nil)

	res, err := http.Get(h.ready.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("/readyz: %d", res.StatusCode)
	}
	if !strings.HasPrefix(h.ready.Database, "schulkern_t_") || !databaseExists(t, h.ready.Database) {
		t.Fatalf("database %q does not exist", h.ready.Database)
	}

	code, body := h.call("GET", "/stats", "")
	var s stats
	if code != 200 || json.Unmarshal([]byte(body), &s) != nil {
		t.Fatalf("/stats: %d %q", code, body)
	}
	if s.Streams != 0 || s.Subscribers != 0 || s.Goroutines == 0 {
		t.Fatalf("stats: %+v", s)
	}
	if code, _ := h.call("POST", "/quiesce", ""); code != 204 {
		t.Fatalf("/quiesce: %d", code)
	}

	if code, _ := h.call("POST", "/shutdown", ""); code != 202 {
		t.Fatalf("/shutdown: %d", code)
	}
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("run did not return after /shutdown")
	}
	if databaseExists(t, h.ready.Database) {
		t.Fatalf("clone %q was not dropped", h.ready.Database)
	}
	if _, err := http.Get(h.ready.URL + "/healthz"); err == nil {
		t.Fatal("the server still answers after shutdown")
	}
	// Nothing of the process is left: app, control listener and their connections (AGENTS.md §6.6).
	http.DefaultClient.CloseIdleConnections()
	atRest()
}

// A Mailpit that does not answer fails no test: the clone is gone before anybody asks for the mail, and the server exits well within the
// 15 seconds that the journeys give it (EXIT_PATIENCE_MS in e2e/fixtures/harness.ts).
func TestRun_aMailServerThatDoesNotAnswer(t *testing.T) {
	asked := make(chan string, 1)
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		asked <- r.Method
		<-r.Context().Done()
	}))
	defer silent.Close()
	h := startHarness(t, map[string]string{testfx.EnvMailpitURL: silent.URL})
	http.DefaultClient.CloseIdleConnections()
	if code, _ := h.call("POST", "/shutdown", ""); code != http.StatusAccepted {
		t.Fatalf("/shutdown: %d", code)
	}
	patience := time.After(10 * time.Second)
	select {
	case method := <-asked:
		if method != http.MethodDelete || databaseExists(t, h.ready.Database) {
			t.Errorf("%s while the clone %q is still there", method, h.ready.Database)
		}
	case <-patience:
		t.Fatal("nobody asked for the mail of the test")
	}
	select {
	case err := <-h.done:
		if err != nil {
			t.Errorf("run: %v", err)
		}
	case <-patience:
		t.Error("the server still waits for the mail server")
	}
}

func TestControl_clock(t *testing.T) {
	h := startHarness(t, map[string]string{"SCHULKERN_E2E_NOW": "2026-08-17T06:00:00Z"})
	defer h.stop()

	if code, body := h.call("GET", "/clock", ""); code != 200 || body != `{"now":"2026-08-17T08:00:00+02:00"}` {
		t.Fatalf("start: %d %s", code, body)
	}
	if code, body := h.call("POST", "/clock", `{"advance":"36h"}`); code != 200 || body != `{"now":"2026-08-18T20:00:00+02:00"}` {
		t.Fatalf("advance: %d %s", code, body)
	}
	// Across the end of daylight saving time: the instant is kept, the wall clock is Zurich's.
	if code, body := h.call("POST", "/clock", `{"set":"2026-10-25T00:30:00Z"}`); code != 200 || body != `{"now":"2026-10-25T02:30:00+02:00"}` {
		t.Fatalf("set: %d %s", code, body)
	}
	if code, body := h.call("POST", "/clock", `{"advance":"1h"}`); code != 200 || body != `{"now":"2026-10-25T02:30:00+01:00"}` {
		t.Fatalf("advance over the DST end: %d %s", code, body)
	}
	for _, bad := range []string{`{}`, `{"set":"tomorrow"}`, `{"advance":"soon"}`, `{"set":"2026-10-25T00:30:00Z","advance":"1h"}`, `not json`} {
		if code, _ := h.call("POST", "/clock", bad); code != 400 {
			t.Errorf("POST /clock %s: %d; want 400", bad, code)
		}
	}
}

func TestControl_needsTheToken(t *testing.T) {
	h := startHarness(t, nil)
	defer h.stop()

	for _, auth := range []string{"", "Bearer wrong", h.ready.Token} {
		req, _ := http.NewRequest("POST", h.ready.Control+"/shutdown", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Fatalf("Authorization %q: %d; want 401", auth, res.StatusCode)
		}
	}
	// Still running: the refused calls shut nothing down.
	if code, _ := h.call("GET", "/stats", ""); code != 200 {
		t.Fatalf("/stats after refused calls: %d", code)
	}
}

func TestRun_refusesOtherEnvironments(t *testing.T) {
	for _, env := range []string{"production", "test", ""} {
		err := run(context.Background(), func(k string) string {
			if k == "SCHULKERN_ENV" {
				return env
			}
			return ""
		}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "must be development") {
			t.Errorf("SCHULKERN_ENV=%q: %v", env, err)
		}
	}
	err := run(context.Background(), func(k string) string {
		return map[string]string{"SCHULKERN_ENV": "development", "SCHULKERN_E2E_NOW": "yesterday"}[k]
	}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "RFC 3339") {
		t.Errorf("bad start time: %v", err)
	}
}

// A name in SCHULKERN_FEATURES that the build does not know refuses the start (the clone of the
// refused start is dropped; the gate's leftover check would find it). The build knows epochs (2A.1) and meals (3A.1) and schedules (5B.1).
func TestRun_refusesAnUnknownFeature(t *testing.T) {
	err := run(context.Background(), func(k string) string {
		return map[string]string{"SCHULKERN_ENV": "development", "SCHULKERN_FEATURES": "buses"}[k]
	}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), `SCHULKERN_FEATURES names the unknown feature "buses" (known: epochs, schedules, comm, meals, learning, health, logins, absences, bus, care, safety, weekplans)`) {
		t.Fatalf("SCHULKERN_FEATURES=buses: %v", err)
	}
}

func TestProfiles_areWrittenAndServedOnlyWithTheToken(t *testing.T) {
	dir := t.TempDir()
	h := startHarness(t, map[string]string{"SCHULKERN_E2E_PROFILE_DIR": dir})

	if code, body := h.call("GET", "/debug/pprof/heap?debug=1", ""); code != 200 || !strings.Contains(body, "heap profile") {
		t.Fatalf("/debug/pprof/heap: %d", code)
	}
	res, err := http.Get(h.ready.Control + "/debug/pprof/heap")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("pprof without the token: %d", res.StatusCode)
	}
	// The app's own port has no profiling at all (it answers with the frontend fallback or 503).
	res, err = http.Get(h.ready.URL + "/debug/pprof/heap")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(body), "heap profile") {
		t.Fatal("the app port serves pprof")
	}

	var s stats
	_, raw := h.call("GET", "/stats", "")
	if json.Unmarshal([]byte(raw), &s) != nil || s.RSSBytes <= 0 {
		t.Fatalf("rss: %s", raw)
	}

	h.call("POST", "/shutdown", "")
	if err := <-h.done; err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"cpu", "heap", "allocs"} {
		matches, _ := filepath.Glob(filepath.Join(dir, "*."+kind+".pprof"))
		if len(matches) != 1 {
			t.Fatalf("%s profile: %v", kind, matches)
		}
		if info, err := os.Stat(matches[0]); err != nil || info.Size() == 0 {
			t.Fatalf("%s profile is empty", kind)
		}
	}
}

// The control listener's shared state (clock, shutdown signal) under concurrent callers.
func TestControl_concurrentCalls(t *testing.T) {
	h := startHarness(t, map[string]string{"SCHULKERN_E2E_NOW": "2026-08-17T06:00:00Z"})

	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			switch i % 4 {
			case 0:
				h.call("POST", "/clock", `{"advance":"1m"}`)
			case 1:
				h.call("GET", "/clock", "")
			case 2:
				h.call("GET", "/stats", "")
			case 3:
				res, err := http.Get(h.ready.URL + "/readyz")
				if err == nil {
					res.Body.Close()
				}
			}
		})
	}
	wg.Wait()
	if _, body := h.call("GET", "/clock", ""); body != `{"now":"2026-08-17T08:10:00+02:00"}` {
		t.Fatalf("after ten concurrent advances of one minute: %s", body)
	}

	// Several shutdown calls at once: one shutdown, no panic on a closed channel.
	for range 5 {
		wg.Go(func() {
			req, _ := http.NewRequest("POST", h.ready.Control+"/shutdown", nil)
			req.Header.Set("Authorization", "Bearer "+h.ready.Token)
			if res, err := http.DefaultClient.Do(req); err == nil {
				res.Body.Close()
			}
		})
	}
	wg.Wait()
	if err := <-h.done; err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestTagRecipient(t *testing.T) {
	const db = "schulkern_t_0123456789abcdef01234567"
	got, err := tagRecipient("nora.keller@demo.schulkern.test", db)
	if err != nil || got != "nora.keller+schulkern_t_0123456789abcdef01234567@demo.schulkern.test" {
		t.Fatalf("tagRecipient = %q, %v", got, err)
	}
	for _, bad := range []string{"", "nora", "@demo.schulkern.test", "nora@", "nora+x@demo.schulkern.test", "a@b@c",
		"Nora <nora@demo.schulkern.test>", "a@demo.schulkern.test, b@demo.schulkern.test", "a@demo.schulkern.test\r\nBcc: x@example.ch"} {
		if got, err := tagRecipient(bad, db); err == nil {
			t.Errorf("tagRecipient(%q) = %q; want an error", bad, got)
		}
	}
}

// The mail of the test build reaches the shared Mailpit with every recipient tagged by the
// server's database, in the envelope and in the To header, so two servers that write to the same
// seeded address never see each other's mail.
func TestMail_everyRecipientCarriesTheDatabase(t *testing.T) {
	smtpAddr, mailpit := os.Getenv("SCHULKERN_TEST_SMTP_ADDR"), os.Getenv("SCHULKERN_TEST_MAILPIT_URL")
	if smtpAddr == "" || mailpit == "" {
		t.Fatal("SCHULKERN_TEST_SMTP_ADDR and SCHULKERN_TEST_MAILPIT_URL are not set; run the tests through ci/gates.sh or ci/dev.sh")
	}
	env := map[string]string{"SCHULKERN_TEST_SMTP_ADDR": smtpAddr, "SCHULKERN_E2E_NOW": "2026-08-17T06:00:00Z"}
	first, second := startHarness(t, env), startHarness(t, env)
	defer func() { first.call("POST", "/shutdown", ""); <-first.done }()
	defer func() { second.call("POST", "/shutdown", ""); <-second.done }()

	const seed = "nora.keller@demo.schulkern.test"
	send := func(h *harness, subject string) {
		t.Helper()
		body := fmt.Sprintf(`{"from":"schule@demo.schulkern.test","to":[%q,"jonas.keller@demo.schulkern.test"],"subject":%q,"text":"Grüezi\nIhr Link"}`, seed, subject)
		if code, answer := h.call("POST", "/mail", body); code != 204 {
			t.Fatalf("POST /mail: %d %s", code, answer)
		}
	}
	send(first, "Für die erste Schule")
	send(second, "Für die zweite Schule")

	type detail struct {
		To      []struct{ Address string }
		Subject string
		Text    string
		Date    time.Time
	}
	received := func(h *harness) []detail {
		t.Helper()
		tagged := "nora.keller+" + h.ready.Database + "@demo.schulkern.test"
		var found struct{ Messages []struct{ ID string } }
		getJSON(t, mailpit+"/api/v1/search?query="+url.QueryEscape(`to:"`+tagged+`"`), &found)
		var out []detail
		for _, m := range found.Messages {
			var d detail
			getJSON(t, mailpit+"/api/v1/message/"+m.ID, &d)
			out = append(out, d)
		}
		return out
	}
	for h, subject := range map[*harness]string{first: "Für die erste Schule", second: "Für die zweite Schule"} {
		var got []detail
		testfx.Eventually(t, "the mail has arrived", func() bool { got = received(h); return len(got) > 0 })
		if len(got) != 1 || got[0].Subject != subject || !strings.Contains(got[0].Text, "Grüezi") {
			t.Fatalf("mail of %s: %+v; want only %q", h.ready.Database, got, subject)
		}
		var to []string
		for _, address := range got[0].To {
			to = append(to, address.Address)
		}
		want := []string{"nora.keller+" + h.ready.Database + "@demo.schulkern.test", "jonas.keller+" + h.ready.Database + "@demo.schulkern.test"}
		if !slices.Equal(to, want) {
			t.Errorf("To = %v, want %v", to, want)
		}
		// The Date header is the instant of the server's clock, not of the machine.
		if !got[0].Date.Equal(time.Date(2026, 8, 17, 6, 0, 0, 0, time.UTC)) {
			t.Errorf("Date = %s, want the server's clock", got[0].Date)
		}
	}

	for _, bad := range []string{`not json`, `{"from":"schule@demo.schulkern.test","to":[],"subject":"x","text":"y"}`,
		`{"from":"schule@demo.schulkern.test","to":["nora+tag@demo.schulkern.test"],"subject":"x","text":"y"}`,
		`{"from":"","to":["nora@demo.schulkern.test"],"subject":"x","text":"y"}`} {
		if code, _ := first.call("POST", "/mail", bad); code != 400 && code != 502 {
			t.Errorf("POST /mail %s: %d; want a refusal", bad, code)
		}
	}
}

// Without an SMTP server the transport fails; it never drops mail silently.
func TestMail_failsWithoutAServer(t *testing.T) {
	h := startHarness(t, nil)
	defer h.stop()
	code, answer := h.call("POST", "/mail", `{"from":"schule@demo.schulkern.test","to":["nora@demo.schulkern.test"],"subject":"x","text":"y"}`)
	if code != 502 || !strings.Contains(answer, "SCHULKERN_TEST_SMTP_ADDR") {
		t.Fatalf("POST /mail without SMTP: %d %s", code, answer)
	}
}

func getJSON(t *testing.T, target string, into any) {
	t.Helper()
	res, err := http.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET %s: %d", target, res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(into); err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
}

// Without SCHULKERN_E2E_NOW the clock starts at the fixtures' instant, never at the real time: a
// test that forgets to set the clock sees the same day on every run.
func TestRun_startsAtTheFixtureInstant(t *testing.T) {
	h := startHarness(t, nil)
	defer h.stop()

	const want = "2027-01-11T08:00:00+01:00"
	if got := testfx.FixtureStart().Format(time.RFC3339); got != want {
		t.Fatalf("testfx.FixtureStart = %s, want %s", got, want)
	}
	if h.ready.Start != want {
		t.Fatalf("ready line: start = %q, want %q", h.ready.Start, want)
	}
	if code, body := h.call("GET", "/clock", ""); code != 200 || body != `{"now":"`+want+`"}` {
		t.Fatalf("GET /clock: %d %s", code, body)
	}
	// It stands still.
	if code, body := h.call("GET", "/clock", ""); code != 200 || body != `{"now":"`+want+`"}` {
		t.Fatalf("GET /clock again: %d %s", code, body)
	}
}

// GET /stats leaves out the control listener's own goroutines: they carry a label, which a
// goroutine hands on to the ones it starts. What a handler calls in the server under test runs
// as the server's work again, so a goroutine leaked there is counted.
func TestCountGoroutines_leavesOutTheControlListener(t *testing.T) {
	_, before := countGoroutines()
	stop := make(chan struct{})
	defer close(stop)
	var started sync.WaitGroup
	block := func() { started.Done(); <-stop }

	ctx := controlContext()
	started.Add(6)
	for range 3 { // the listener: an accept loop, a connection, a handler
		go func() {
			pprof.SetGoroutineLabels(ctx)
			go block() // started by the listener: its own as well
			started.Done()
			<-stop
		}()
	}
	started.Wait()
	if _, control := countGoroutines(); control != before+6 {
		t.Fatalf("6 goroutines of the listener run, counted as its own: %d", control-before)
	}

	// A handler calls into the server under test, which starts a goroutine: not the listener's.
	started.Add(3)
	go func() {
		pprof.SetGoroutineLabels(ctx)
		asApp(ctx, func(context.Context) { go block() })
		go block() // after the call the handler is the listener's again
		started.Done()
		<-stop
	}()
	started.Wait()
	if _, control := countGoroutines(); control != before+8 {
		t.Fatalf("8 goroutines of the listener and 1 of the server run, counted as the listener's: %d", control-before)
	}
}

// One connection per control call: none stays open behind it, whatever the client asks for, so
// no goroutine of the listener outlives a call.
func TestControl_keepsNoConnectionOpen(t *testing.T) {
	h := startHarness(t, nil)
	defer h.stop()

	for _, path := range []string{"/stats", "/clock"} {
		req, _ := http.NewRequest("GET", h.ready.Control+path, nil)
		req.Header.Set("Authorization", "Bearer "+h.ready.Token)
		req.Header.Set("Connection", "keep-alive")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 || !res.Close {
			t.Fatalf("GET %s: status %d, the server closes the connection: %v", path, res.StatusCode, res.Close)
		}
	}
}

// A shutdown lets the control calls that are under way finish, its own answer included: the
// listener is closed gracefully, not cut. (Cut, the harness read "fetch failed" for POST /shutdown
// on a busy machine, whenever the server was faster to stop than the answer was to leave.)
func TestControl_shutdownAnswersTheCallsUnderWay(t *testing.T) {
	h := startHarness(t, nil)
	_, idle := countGoroutines()

	type answer struct {
		code int
		err  error
	}
	slow := make(chan answer, 1)
	go func() {
		req, _ := http.NewRequest("GET", h.ready.Control+"/debug/pprof/trace?seconds=0.3", nil)
		req.Header.Set("Authorization", "Bearer "+h.ready.Token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			slow <- answer{err: err}
			return
		}
		defer res.Body.Close()
		_, err = io.Copy(io.Discard, res.Body)
		slow <- answer{code: res.StatusCode, err: err}
	}()
	testfx.Eventually(t, "the slow control call is under way", func() bool {
		_, busy := countGoroutines()
		return busy > idle
	})

	if code, body := h.call("POST", "/shutdown", ""); code != http.StatusAccepted {
		t.Fatalf("POST /shutdown: %d %s", code, body)
	}
	if got := <-slow; got.err != nil || got.code != http.StatusOK {
		t.Fatalf("the control call under way at the shutdown: status %d, error %v; want its whole answer", got.code, got.err)
	}
	if err := <-h.done; err != nil {
		t.Fatalf("run: %v", err)
	}
}

// GET /stats leaves out the background readers of pgx that wait on an idle database connection,
// at most one per idle connection: a goroutine left behind by a slow write to the database, not
// by the test (goroutines.go). A reader more than idle connections counts, and so does every
// other goroutine of the server; the control listener's never do. The profile is the text form
// of a server at rest after such a write (cut to the frames that matter).
func TestCountServer_leavesOutTheReadersOfIdleConnections(t *testing.T) {
	const profile = `goroutine profile: total 6
1 @ 0x4c990a 0x486557 0xe99bd9 0x4d0e21
#	0x748c0c	net.(*conn).Read+0xac								/usr/local/go/src/net/net.go:196
#	0xe99bd8	github.com/jackc/pgx/v5/pgconn/internal/bgreader.(*BGReader).bgRead+0x118	/go/pkg/mod/github.com/jackc/pgx/v5@v5.13.0/pgconn/internal/bgreader/bgreader.go:77

2 @ 0x4c990a 0x486557 0xe9a24f 0x4d0e21
#	0x748c0c	net.(*conn).Read+0xac								/usr/local/go/src/net/net.go:196
#	0xe9a24e	github.com/jackc/pgx/v5/pgconn/internal/bgreader.(*BGReader).Read+0x2ce		/go/pkg/mod/github.com/jackc/pgx/v5@v5.13.0/pgconn/internal/bgreader/bgreader.go:117
#	0x11d6871	github.com/helios57/schulkern/backend/internal/core/events.(*Relay).lead+0xc71	/work/backend/internal/core/events/relay.go:158

2 @ 0x4c990a 0x486557 0xe99bd9 0x4d0e21
# labels: {"schulkern-e2e":"control"}
#	0xe99bd8	github.com/jackc/pgx/v5/pgconn/internal/bgreader.(*BGReader).bgRead+0x118	/go/pkg/mod/github.com/jackc/pgx/v5@v5.13.0/pgconn/internal/bgreader/bgreader.go:77

1 @ 0x4c990a 0x4a0e37 0x10c508c 0x10cab28 0x4d0e21
#	0x10c508b	github.com/jackc/pgx/v5/pgxpool.(*Pool).backgroundHealthCheck+0x1cb	/go/pkg/mod/github.com/jackc/pgx/v5@v5.13.0/pgxpool/pool.go:523
`
	if app, control, parked := countProfile(strings.NewReader(profile)); app != 4 || control != 2 || parked != 1 {
		t.Fatalf("countProfile = %d of the server, %d of the listener, %d parked readers; want 4, 2, 1", app, control, parked)
	}
	for _, c := range []struct{ idle, want int }{{0, 4}, {1, 3}, {5, 3}} {
		if got := countServer(strings.NewReader(profile), c.idle); got != c.want {
			t.Errorf("countServer with %d idle connections = %d, want %d", c.idle, got, c.want)
		}
	}
}

// demo-templates reads every argument before it starts to build: a wrong one is refused first, also as the last of several and
// without a database to build in.
func TestDemoTemplates_readsEveryArgumentFirst(t *testing.T) {
	t.Setenv("SCHULKERN_TEST_DB_URL", "")
	none := func(string) string { return "" }
	if err := demoTemplates(context.Background(), none, []string{"", "demo.schulkern.test", "keine Domain"}); err == nil || !strings.Contains(err.Error(), "is not a mail domain") {
		t.Fatalf("a wrong last argument: %v", err)
	}
	if err := demoTemplates(context.Background(), none, nil); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("no argument: %v", err)
	}
}
