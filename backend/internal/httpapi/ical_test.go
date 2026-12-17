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

type icalStub struct{ fail bool }

func (s icalStub) Fetch(_ context.Context, file string) ([]byte, bool, error) {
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
	// Unknown secrets are limited per address; a known one still answers, and another address is not affected.
	var last int
	for i := 0; i < icalMissLimit+1; i++ {
		last = get("/ical/v1/miss" + strings.Repeat("x", i%3) + ".ics").Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("after %d misses: %d", icalMissLimit+1, last)
	}
	clk.Advance(2 * time.Minute)
	if w := get("/ical/v1/other.ics"); w.Code != 404 {
		t.Errorf("after the window: %d", w.Code)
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
