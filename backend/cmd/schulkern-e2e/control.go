//go:build e2e

package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/helios57/schulkern/backend/internal/app"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
)

// control is the loopback listener a test drives its server with.
type control struct {
	url      string
	token    string
	shutdown chan struct{}
	once     sync.Once
	server   *http.Server
}

// stats is the answer of GET /stats.
type stats struct {
	app.Stats
	Goroutines int   `json:"goroutines"`
	RSSBytes   int64 `json:"rss_bytes"` // resident memory of this process (0 where /proc is missing)
}

func startControl(a *app.App, fake *clocktest.FakeClock, mailer taggedMailer) (*control, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	c := &control{
		url:      "http://" + listener.Addr().String(),
		token:    hex.EncodeToString(raw[:]),
		shutdown: make(chan struct{}),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, stats{Stats: a.Stats(), Goroutines: runtime.NumGoroutine(), RSSBytes: rssBytes()})
	})
	mux.HandleFunc("POST /clock", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Set     string `json:"set"`
			Advance string `json:"advance"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
			http.Error(w, "body must be JSON", http.StatusBadRequest)
			return
		}
		switch {
		case req.Set != "" && req.Advance == "":
			t, err := time.Parse(time.RFC3339, req.Set)
			if err != nil {
				http.Error(w, "set must be RFC 3339", http.StatusBadRequest)
				return
			}
			fake.Set(t)
		case req.Advance != "" && req.Set == "":
			d, err := time.ParseDuration(req.Advance)
			if err != nil {
				http.Error(w, "advance must be a duration like 90m", http.StatusBadRequest)
				return
			}
			fake.Advance(d)
		default:
			http.Error(w, "give exactly one of set and advance", http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]string{"now": fake.Now().Format(time.RFC3339)})
	})
	mux.HandleFunc("GET /clock", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]string{"now": fake.Now().Format(time.RFC3339)})
	})
	mux.HandleFunc("POST /quiesce", func(w http.ResponseWriter, r *http.Request) {
		if err := a.Quiesce(r.Context()); err != nil {
			http.Error(w, "quiesce failed", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /mail", func(w http.ResponseWriter, r *http.Request) {
		var msg message
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&msg); err != nil {
			http.Error(w, "body must be JSON", http.StatusBadRequest)
			return
		}
		if err := mailer.send(msg, fake.Now()); err != nil {
			http.Error(w, "mail: "+err.Error(), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// Profiling exists only here, in the test build (AGENTS.md §10): the standard pprof endpoints.
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	mux.HandleFunc("POST /shutdown", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		c.once.Do(func() { close(c.shutdown) })
	})

	// A page in a browser must not be able to drive the control listener: every call needs the token.
	c.server = &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got := r.Header.Get("Authorization")
			if subtle.ConstantTimeCompare([]byte(got), []byte("Bearer "+c.token)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			mux.ServeHTTP(w, r)
		}),
	}
	go func() { _ = c.server.Serve(listener) }()
	return c, nil
}

func (c *control) close() { _ = c.server.Close() }

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// rssBytes reads the resident set size from /proc/self/statm (Linux; 0 elsewhere).
func rssBytes() int64 {
	raw, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 2 {
		return 0
	}
	pages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return pages * int64(os.Getpagesize())
}
