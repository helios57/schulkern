//go:build e2e

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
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
}

func startHarness(t *testing.T, extra map[string]string) *harness {
	t.Helper()
	env := map[string]string{"SCHULKERN_ENV": "development"}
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

func TestControl_clock(t *testing.T) {
	h := startHarness(t, map[string]string{"SCHULKERN_E2E_NOW": "2026-08-17T06:00:00Z"})
	defer func() { h.call("POST", "/shutdown", ""); <-h.done }()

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
	defer func() { h.call("POST", "/shutdown", ""); <-h.done }()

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
