//go:build e2e

package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	httppprof "net/http/pprof"
	"os"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/app"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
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

func startControl(a *app.App, fake *clocktest.FakeClock, mailer taggedMailer, idp *oidctest.IdP, db *pgx.ConnConfig) (*control, error) {
	// Listening is the only step that can fail (rand.Text never does), so no path leaves the
	// listener open behind an error.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	c := &control{
		url:      "http://" + listener.Addr().String(),
		token:    rand.Text(),
		shutdown: make(chan struct{}),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, _ *http.Request) {
		// Without the listener's own goroutines (goroutines.go): the number does not depend on how
		// many control calls are under way. Without the background readers of pgx that wait on
		// an idle database connection either, at most one per such connection (serverGoroutines).
		goroutines := serverGoroutines(a.IdleDBConns())
		writeJSON(w, stats{Stats: a.Stats(), Goroutines: goroutines, RSSBytes: rssBytes()})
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
	mux.HandleFunc("GET /notice-kinds", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, a.NoticeKinds()) })
	mux.HandleFunc("GET /clock", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]string{"now": fake.Now().Format(time.RFC3339)})
	})
	mux.HandleFunc("POST /quiesce", func(w http.ResponseWriter, r *http.Request) {
		var err error
		asApp(r.Context(), func(ctx context.Context) { err = a.Quiesce(ctx) })
		if err != nil {
			http.Error(w, "quiesce failed", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /mail", func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			From    string   `json:"from"`
			To      []string `json:"to"`
			Subject string   `json:"subject"`
			Text    string   `json:"text"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&msg); err != nil {
			http.Error(w, "body must be JSON", http.StatusBadRequest)
			return
		}
		var err error
		if msg.From == "" {
			http.Error(w, "mail: a message needs a sender", http.StatusBadRequest)
			return
		}
		asApp(r.Context(), func(ctx context.Context) {
			err = mailer.Send(ctx, notify.Message{From: msg.From, To: msg.To, Subject: msg.Subject, Text: msg.Text})
		})
		if err != nil {
			http.Error(w, "mail: "+err.Error(), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /oauth/identity", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Provider string `json:"provider"`
			oidctest.Identity
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
			http.Error(w, "body must be JSON", http.StatusBadRequest)
			return
		}
		if req.Provider != oidc.Google && req.Provider != oidc.Microsoft {
			http.Error(w, "provider must be GOOGLE or MICROSOFT", http.StatusBadRequest)
			return
		}
		idp.SetIdentity(req.Provider, req.Identity)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /access-log/change", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Entry int64 `json:"entry"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil || req.Entry < 1 {
			http.Error(w, "entry must be the number of an entry", http.StatusBadRequest)
			return
		}
		if err := changeEntry(r.Context(), db, req.Entry); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /school-year/release", func(w http.ResponseWriter, r *http.Request) {
		if err := releaseYear(r.Context(), db); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// Profiling exists only here, in the test build (AGENTS.md §10): the standard pprof endpoints.
	mux.HandleFunc("GET /debug/pprof/", httppprof.Index)
	mux.HandleFunc("GET /debug/pprof/profile", httppprof.Profile)
	mux.HandleFunc("GET /debug/pprof/trace", httppprof.Trace)
	mux.HandleFunc("POST /shutdown", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		c.once.Do(func() { close(c.shutdown) })
	})

	// A page in a browser must not be able to drive the control listener: every call needs the token.
	ctx := controlContext()
	c.server = &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got := r.Header.Get("Authorization")
			if subtle.ConstantTimeCompare([]byte(got), []byte("Bearer "+c.token)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			mux.ServeHTTP(w, r)
		}),
	}
	// One connection per call: no idle connection, and with it no goroutine, stays behind a call.
	c.server.SetKeepAlivesEnabled(false)
	go func() {
		// The accept loop and every goroutine it starts belong to the listener (goroutines.go).
		pprof.SetGoroutineLabels(ctx)
		_ = c.server.Serve(listener)
	}()
	return c, nil
}

// close stops the listener and lets the calls under way finish, the POST /shutdown that started
// it included: a listener that is cut (Server.Close) drops an answer that has not left yet, and
// the test reads a failed request. Only when ctx ends first are the connections cut.
func (c *control) close(ctx context.Context) {
	if err := c.server.Shutdown(ctx); err != nil {
		_ = c.server.Close()
	}
}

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
