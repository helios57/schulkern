package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type icalStub struct {
	fail  bool
	calls *int
}

func (s icalStub) Fetch(_ context.Context, file string) ([]byte, bool, error) {
	if s.calls != nil {
		*s.calls++
	}
	if s.fail {
		return nil, false, errors.New("down")
	}
	if file == "good.ics" {
		return []byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"), true, nil
	}
	return nil, false, nil
}

// UJ-15.S19, UJ-15.E9: the route answers private, no-store, 404 for everything else under /ical/, limits unknown secrets, and logs only the redacted path.
func TestICal_route(t *testing.T) {
	var logs bytes.Buffer
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	h := NewHandler(Options{Web: build, Clock: clk, Log: slog.New(slog.NewTextHandler(&logs, nil)), ICal: icalStub{}})
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "192.0.2.7:4711"
		h.ServeHTTP(w, r)
		return w
	}
	ok := get("/ical/v1/good.ics")
	if ok.Code != 200 || ok.Header().Get("Cache-Control") != "private, no-store" || !strings.HasPrefix(ok.Header().Get("Content-Type"), "text/calendar") ||
		!strings.HasPrefix(ok.Body.String(), "BEGIN:VCALENDAR") {
		t.Fatalf("%d %v %q", ok.Code, ok.Header(), ok.Body.String())
	}
	again := httptest.NewRequest(http.MethodGet, "/ical/v1/good.ics", nil)
	again.Header.Set("If-None-Match", ok.Header().Get("ETag"))
	same := httptest.NewRecorder()
	h.ServeHTTP(same, again)
	if ok.Header().Get("ETag") == "" || same.Code != http.StatusNotModified || same.Body.Len() != 0 {
		t.Errorf("the same calendar again: %d %q", same.Code, same.Header().Get("ETag"))
	}
	entry := func(at, title string) string {
		return icalTag([]byte("BEGIN:VEVENT\r\nDTSTAMP:" + at + "\r\nSUMMARY:" + title + "\r\n"))
	}
	if entry("20261006T080000Z", "a") != entry("20261006T090000Z", "a") || entry("20261006T080000Z", "a") == entry("20261006T080000Z", "b") {
		t.Error("the tag follows what stands in the calendar, not when it was written")
	}
	head := httptest.NewRecorder()
	h.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/ical/v1/good.ics", nil))
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", head.Code, head.Body.String())
	}
	for _, p := range []string{"/ical/v1/other.ics", "/ical/", "/ical/v2/good.ics", "/ical/v1/a/b"} {
		if w := get(p); w.Code != 404 || strings.Contains(w.Body.String(), "<html") {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if !strings.Contains(logs.String(), "/ical/v1/[REDACTED].ics") || strings.Contains(logs.String(), "good.ics") || strings.Contains(logs.String(), "other.ics") {
		t.Errorf("the log:\n%s", logs.String())
	}
}

// REQ-TECH-SEC-012: unknown secrets share one budget taken before the database is asked; a flood of them never refuses a real secret
// (known or not yet known), which has a budget of its own; the window frees the misses again.
func TestICal_missBudgetNeverRefusesAValidSecret(t *testing.T) {
	var calls int
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	h := NewHandler(Options{Web: build, Clock: clk, Log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), ICal: icalStub{calls: &calls}})
	get := func(path string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Code
	}
	if c := get("/ical/v1/good.ics"); c != 200 { // found: the miss token is given back
		t.Fatalf("first fetch: %d", c)
	}
	for i := 0; i < icalMissLimit; i++ {
		if c := get("/ical/v1/miss.ics"); c != 404 {
			t.Fatalf("miss %d: %d", i, c)
		}
	}
	if calls != icalMissLimit+1 {
		t.Fatalf("lookups before the budget ended: %d", calls)
	}
	if c := get("/ical/v1/miss.ics"); c != http.StatusTooManyRequests {
		t.Errorf("a miss after the budget: %d", c)
	}
	if calls != icalMissLimit+1 {
		t.Errorf("the database was asked %d times, want %d", calls, icalMissLimit+1)
	}
	if c := get("/ical/v1/good.ics"); c != 200 {
		t.Errorf("a valid secret after the flood: %d", c)
	}
	// its own budget: 60 a minute (one used above and one at the start)
	for i := 0; i < icalValidLimit-2; i++ {
		if c := get("/ical/v1/good.ics"); c != 200 {
			t.Fatalf("valid %d: %d", i, c)
		}
	}
	if c := get("/ical/v1/good.ics"); c != http.StatusTooManyRequests {
		t.Errorf("a valid secret over its own budget: %d", c)
	}
	clk.Advance(2 * time.Minute)
	if c := get("/ical/v1/miss.ics"); c != 404 {
		t.Errorf("a miss after the window: %d", c)
	}
	if c := get("/ical/v1/good.ics"); c != 200 {
		t.Errorf("a valid secret after the window: %d", c)
	}
}

func TestICal_failureAndMissingSource(t *testing.T) {
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	down := NewHandler(Options{Web: build, Clock: clk, Log: log, ICal: icalStub{fail: true}})
	w := httptest.NewRecorder()
	down.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ical/v1/good.ics", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("a failing source: %d", w.Code)
	}
	none := NewHandler(Options{Web: build, Clock: clk, Log: log})
	w = httptest.NewRecorder()
	none.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ical/v1/good.ics", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("without a calendar: %d", w.Code)
	}
}
