package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func start(t *testing.T) (*App, string) {
	t.Helper()
	pool := testfx.NewPool(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Env: EnvDevelopment, ListenAddr: ln.Addr().String()}
	a, err := Start(context.Background(), cfg, Options{
		Clock:    clock.NewFakeClock(time.Date(2026, 8, 17, 8, 0, 0, 0, clock.Zurich)),
		Listener: ln,
		DB:       pool.Config().ConnConfig,
		Log:      quiet(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return a, "http://" + a.Addr().String()
}

func status(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func TestStart_servesProbesAndShutsDown(t *testing.T) {
	a, base := start(t)

	if code, body := status(t, base+"/healthz"); code != 200 || body != "ok\n" {
		t.Fatalf("/healthz: %d %q", code, body)
	}
	if code, body := status(t, base+"/readyz"); code != 200 || body != "ready\n" {
		t.Fatalf("/readyz: %d %q", code, body)
	}
	if err := a.Quiesce(context.Background()); err != nil {
		t.Fatalf("Quiesce: %v", err)
	}
	http.DefaultClient.CloseIdleConnections()
	if s := a.Stats(); s.Connections != 0 || s.Streams != 0 || s.Subscribers != 0 {
		t.Fatalf("stats at rest: %+v", s)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if _, err := http.Get(base + "/healthz"); err == nil {
		t.Fatal("the server still answers after Shutdown")
	}
}

// /readyz turns red when the schema is behind the binary and when the database is gone.
func TestReady_followsTheDatabase(t *testing.T) {
	a, base := start(t)
	defer a.Shutdown(context.Background())

	if _, err := a.pool.Exec(context.Background(), "DELETE FROM schema_migrations"); err != nil {
		t.Fatal(err)
	}
	if code, body := status(t, base+"/readyz"); code != 503 || body != "not ready\n" {
		t.Fatalf("/readyz with pending migrations: %d %q", code, body)
	}

	a.pool.Close()
	if code, _ := status(t, base+"/readyz"); code != 503 {
		t.Fatalf("/readyz without a database: %d", code)
	}
	if code, _ := status(t, base+"/healthz"); code != 200 {
		t.Fatalf("/healthz without a database: %d", code)
	}
}

func TestStart_failsWithoutLeakingTheDSN(t *testing.T) {
	_, err := Start(context.Background(), Config{DBURL: "postgres://app:hunter2@%zz/db"}, Options{Log: quiet()})
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("err = %v", err)
	}

	_, err = Start(context.Background(),
		Config{DBURL: "postgres://app:hunter2@127.0.0.1:1/db?connect_timeout=2"}, Options{Log: quiet()})
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("err = %v", err)
	}
}

// A connection counts while a request is in flight, however it ends.
func TestStats_countsRequestsInFlight(t *testing.T) {
	a := &App{busy: map[net.Conn]struct{}{}}
	c1, c2 := &net.TCPConn{}, &net.TCPConn{}

	a.trackConn(c1, http.StateNew)
	if got := a.Stats().Connections; got != 0 {
		t.Fatalf("a new connection without a request counts as %d", got)
	}
	a.trackConn(c1, http.StateActive)
	a.trackConn(c2, http.StateActive)
	if got := a.Stats().Connections; got != 2 {
		t.Fatalf("two requests in flight count as %d", got)
	}
	a.trackConn(c1, http.StateIdle)   // finished, kept alive
	a.trackConn(c2, http.StateClosed) // aborted without becoming idle
	a.trackConn(c1, http.StateClosed)
	if got := a.Stats().Connections; got != 0 {
		t.Fatalf("at rest: %d", got)
	}
}

// The connection set is written by net/http's connection goroutines and read by Stats: many
// connections change state while a reader polls (the race detector judges the interleaving).
func TestStats_concurrentConnections(t *testing.T) {
	a := &App{busy: map[net.Conn]struct{}{}}
	stop := make(chan struct{})
	var reader sync.WaitGroup
	reader.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				if got := a.Stats().Connections; got < 0 || got > 16 {
					t.Errorf("connections = %d", got)
				}
			}
		}
	})
	var conns sync.WaitGroup
	for range 16 {
		conns.Go(func() {
			c := &net.TCPConn{}
			for range 500 {
				a.trackConn(c, http.StateActive)
				a.trackConn(c, http.StateIdle)
			}
			a.trackConn(c, http.StateActive)
			a.trackConn(c, http.StateClosed)
		})
	}
	conns.Wait()
	close(stop)
	reader.Wait()
	if got := a.Stats().Connections; got != 0 {
		t.Fatalf("at rest: %d", got)
	}
}

// Requests from many clients at once against the real server: probes, the frontend and Stats.
func TestStart_concurrentRequests(t *testing.T) {
	a, base := start(t)
	defer a.Shutdown(context.Background())

	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			path := []string{"/healthz", "/readyz", "/"}[i%3]
			res, err := http.Get(base + path)
			if err != nil {
				t.Error(err)
				return
			}
			res.Body.Close()
			_ = a.Stats()
			if path != "/" && res.StatusCode != 200 {
				t.Errorf("%s: %d", path, res.StatusCode)
			}
		})
	}
	wg.Wait()
}
