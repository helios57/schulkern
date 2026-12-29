package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func start(t *testing.T) (*App, string) {
	t.Helper()
	return startOn(t, testfx.NewPool(t))
}

func startOn(t *testing.T, pool *pgxpool.Pool) (*App, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Env: EnvDevelopment, ListenAddr: ln.Addr().String(), BlobDir: t.TempDir()}
	a, err := Start(context.Background(), cfg, Options{
		Clock:    clocktest.NewFakeClock(time.Date(2026, 8, 17, 8, 0, 0, 0, clock.Zurich)),
		Listener: ln,
		DB:       pool.Config().ConnConfig,
		Log:      quiet(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return a, "http://" + a.listener.Addr().String()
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
	pool := testfx.NewPool(t) // before the baseline: its goroutines outlive the app
	atRest := testfx.GoroutineBaseline(t)
	a, base := startOn(t, pool)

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
	// The server marks a connection idle just after it has written the answer the client already holds.
	testfx.Eventually(t, "the stats are back at rest", func() bool { return a.Stats() == Stats{} })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if _, err := http.Get(base + "/healthz"); err == nil {
		t.Fatal("the server still answers after Shutdown")
	}
	select {
	case <-a.Done():
	default:
		t.Fatal("Done is not closed after Shutdown")
	}
	// A second call returns at once (it used to wait forever for a second serve result).
	if err := returns(t, func() error { return a.Shutdown(context.Background()) }); err != nil {
		t.Fatalf("second Shutdown: %v", err)
	}
	http.DefaultClient.CloseIdleConnections()
	atRest()
}

// returns runs f and fails the test if it does not come back.
func returns(t *testing.T, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the call did not return")
		return nil
	}
}

// The server ends by itself when its listener fails. Done reports it, and Shutdown says why: it
// still returns (it used to block on a result that had been read already) and releases the pool.
func TestShutdown_afterTheServerEndedByItself(t *testing.T) {
	pool := testfx.NewPool(t)
	atRest := testfx.GoroutineBaseline(t)
	a, _ := startOn(t, pool)

	select {
	case <-a.Done():
		t.Fatal("Done is closed while the server serves")
	default:
	}
	a.listener.Close() // what a failing socket looks like to http.Server.Serve
	select {
	case <-a.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Done was not closed after the listener failed")
	}
	for range 2 {
		err := returns(t, func() error { return a.Shutdown(context.Background()) })
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("Shutdown = %v; want the error that ended the server", err)
		}
	}
	if _, err := a.pool.Exec(context.Background(), "SELECT 1"); err == nil {
		t.Fatal("the pool is still open after Shutdown")
	}
	atRest()
}

// A request that outlives the grace period is cut: Shutdown returns the context's error instead of
// waiting for the client, and nothing of the server stays behind.
func TestShutdown_cutsConnectionsWhenTheContextExpires(t *testing.T) {
	pool := testfx.NewPool(t)
	atRest := testfx.GoroutineBaseline(t)
	a, base := startOn(t, pool)

	// A request in flight: /readyz reads schema_migrations, which this transaction keeps locked.
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "LOCK TABLE schema_migrations IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	answered := make(chan error, 1)
	go func() {
		res, err := client.Get(base + "/readyz")
		if err == nil {
			res.Body.Close()
			err = fmt.Errorf("the request was answered with %d", res.StatusCode)
		}
		answered <- err
	}()
	testfx.Eventually(t, "the request is in flight", func() bool { return a.Stats().Connections == 1 })

	grace, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	err = returns(t, func() error { return a.Shutdown(grace) })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown = %v; want the deadline", err)
	}
	// The server cut the connection: the client gets a transport error, not an answer.
	select {
	case err := <-answered:
		var transport *url.Error
		if !errors.As(err, &transport) {
			t.Fatalf("the client got %v; want its connection cut", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the request in flight was not cut")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	client.CloseIdleConnections()
	atRest()
}

// A pool connection that is still borrowed when the grace period ends must not hold the process:
// Shutdown returns the context's error, and the pool closes once the connection is back.
func TestShutdown_doesNotWaitForABorrowedConnection(t *testing.T) {
	pool := testfx.NewPool(t)
	atRest := testfx.GoroutineBaseline(t)
	a, _ := startOn(t, pool)

	ctx := context.Background()
	borrowed, err := a.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	grace, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := returns(t, func() error { return a.Shutdown(grace) }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown = %v; want the deadline", err)
	}
	// The connection still works for its holder; nothing new can be borrowed.
	if _, err := borrowed.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatalf("the borrowed connection was cut: %v", err)
	}
	if _, err := a.pool.Acquire(ctx); err == nil {
		t.Fatal("the pool still lends connections after Shutdown")
	}
	// A second call with time to spare waits for the pool, which closes once the connection is back.
	borrowed.Release()
	if err := returns(t, func() error { return a.Shutdown(ctx) }); err != nil {
		t.Fatalf("second Shutdown: %v", err)
	}
	if got := a.pool.Stat().TotalConns(); got != 0 {
		t.Fatalf("%d pool connections are open after Shutdown", got)
	}
	atRest()
}

// Start owns an injected listener: on every failure it is closed, so the port is free again.
func TestStart_closesTheInjectedListenerOnFailure(t *testing.T) {
	pool := testfx.NewPool(t)
	broken := pool.Config().ConnConfig.Copy()
	broken.Database = "schulkern_missing"
	cases := map[string]func(*Options) Config{
		"invalid DSN":          func(*Options) Config { return Config{DBURL: "postgres://app@%zz/db"} },
		"unreachable database": func(o *Options) Config { o.DB = broken; return Config{} },
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			opts := Options{Listener: ln, Log: quiet()}
			cfg := prepare(&opts)
			if _, err := Start(context.Background(), cfg, opts); err == nil {
				t.Fatal("Start succeeded")
			}
			if _, err := ln.Accept(); !errors.Is(err, net.ErrClosed) {
				t.Fatalf("Accept on the injected listener: %v; want it closed", err)
			}
		})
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

	// Nothing listens there, so Start retries until its context ends: a short time limit instead of
	// the start's patience of a minute (connectPatience) gives the same error sooner.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err = Start(ctx,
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
	// Before the shutdown: a connection the client opened and never used is "new" to the server,
	// which waits five seconds before it treats such a connection as idle.
	defer http.DefaultClient.CloseIdleConnections()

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

// The login chain through the whole wiring (slice K2): a request for a sign-in link queues a job,
// Quiesce runs it, the mail leaves through the injected mailer, and its link opens a session.
func TestStart_signInLinkThroughTheWholeWiring(t *testing.T) {
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, fake)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	origin, _ := url.Parse(base)
	a, err := Start(context.Background(), Config{Env: EnvDevelopment, BaseURL: origin, BlobDir: t.TempDir()}, Options{
		Clock: fake, Listener: ln, DB: pool.Config().ConnConfig, Log: quiet(), Mailer: box,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
	}()
	post := func(path, body string) *http.Response {
		t.Helper()
		res, err := http.Post(base+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}

	const mirjam = "mirjam@example.ch"
	if res := post("/auth/magic-link", `{"email":"`+mirjam+`"}`); res.StatusCode != 200 {
		t.Fatalf("POST /auth/magic-link: %d", res.StatusCode)
	}
	// Quiesce returns only when the mail has left, whether the runner had already taken the job or not.
	if err := a.Quiesce(context.Background()); err != nil {
		t.Fatal(err)
	}
	mails := box.To(t, mirjam)
	if len(mails) != 1 {
		t.Fatalf("%d mails after Quiesce, want 1", len(mails))
	}
	// The link starts with the installation's base URL and opens a session.
	_, token, found := strings.Cut(mails[0].Text, base+"/login/confirm#")
	if !found {
		t.Fatalf("the mail holds no link to %s:\n%s", base, mails[0].Text)
	}
	token = strings.Fields(token)[0]
	res := post("/auth/magic-link/confirm", `{"token":"`+token+`"}`)
	if res.StatusCode != 200 || len(res.Cookies()) != 2 {
		t.Fatalf("confirm: %d with %d cookies", res.StatusCode, len(res.Cookies()))
	}

	// The school's name and theme are served from the database.
	if code, body := status(t, base+"/school.json"); code != 200 || !strings.Contains(body, `"name":"Spiel-Schule"`) {
		t.Fatalf("/school.json: %d %s", code, body)
	}
	if code, body := status(t, base+"/theme.css"); code != 200 || !strings.HasPrefix(body, ":root{--sk-h:") {
		t.Fatalf("/theme.css: %d %s", code, body)
	}
	http.DefaultClient.CloseIdleConnections()
}

// Without Quiesce: the runner itself sends the mail soon after the request (it is woken, it does
// not wait for its next look), as on an installation.
func TestStart_theRunnerSendsWithoutBeingAsked(t *testing.T) {
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, fake)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a, err := Start(context.Background(), Config{Env: EnvDevelopment, BlobDir: t.TempDir()}, Options{
		Clock: fake, Listener: ln, DB: pool.Config().ConnConfig, Log: quiet(), Mailer: box,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post("http://"+a.listener.Addr().String()+"/auth/magic-link", "application/json", strings.NewReader(`{"email":"mirjam@example.ch"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	testfx.Eventually(t, "the runner has sent the mail", func() bool {
		var done int
		err := pool.QueryRow(context.Background(), `SELECT count(*) FROM background_jobs WHERE status = 'DONE' AND kind = 'auth.magic_link'`).Scan(&done)
		return err == nil && done == 1
	})
	if got := len(box.To(t, "mirjam@example.ch")); got != 1 {
		t.Fatalf("%d mails, want 1", got)
	}
	http.DefaultClient.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	// The runner has stopped: a job that is queued now stays queued.
	select {
	case <-a.jobsDone:
	default:
		t.Fatal("the job runner still runs after Shutdown")
	}
}

// The mailer of the release wiring is SMTP as configured: without a server the job fails and is
// queued again; nothing is lost and nothing panics.
func TestStart_defaultMailerIsTheConfiguredSMTP(t *testing.T) {
	pool := testfx.NewPool(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Env: EnvDevelopment, SMTP: SMTP{Host: "127.0.0.1", Port: "1", From: "schule@demo.schulkern.test"}, BlobDir: t.TempDir()}
	a, err := Start(context.Background(), cfg, Options{
		Clock: clocktest.NewFakeClock(testfx.FixtureStart()), Listener: ln, DB: pool.Config().ConnConfig, Log: quiet(),
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post("http://"+a.listener.Addr().String()+"/auth/magic-link", "application/json", strings.NewReader(`{"email":"mirjam@example.ch"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if err := a.Quiesce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var state, class string
	if err := pool.QueryRow(context.Background(), `SELECT status, last_error FROM background_jobs WHERE kind = 'auth.magic_link'`).Scan(&state, &class); err != nil {
		t.Fatal(err)
	}
	if state != "QUEUED" || class != "smtp_unavailable" {
		t.Fatalf("the job is %s (%s), want queued again as smtp_unavailable", state, class)
	}
	http.DefaultClient.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

// logLines is a slog destination the test can read while the app writes.
type logLines struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logLines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A pod can start before the network policy lets it reach PostgreSQL: the first connect retries
// instead of ending the process.
func TestStart_retriesTheFirstDatabaseConnect(t *testing.T) {
	pool := testfx.NewPool(t)
	real := pool.Config().ConnConfig

	// A port nobody listens on yet; the database is reachable there only later.
	hold, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	proxyAddr := hold.Addr().String()
	if err := hold.Close(); err != nil {
		t.Fatal(err)
	}
	host, portText, _ := net.SplitHostPort(proxyAddr)
	var port uint16
	if _, err := fmt.Sscan(portText, &port); err != nil {
		t.Fatal(err)
	}
	db := real.Copy()
	db.Host, db.Port = host, port
	db.Fallbacks = nil
	db.TLSConfig = nil

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	logs := &logLines{}
	type result struct {
		a   *App
		err error
	}
	done := make(chan result, 1)
	go func() {
		a, err := Start(context.Background(), Config{Env: EnvDevelopment, ListenAddr: ln.Addr().String(), BlobDir: t.TempDir()}, Options{
			Clock:    clocktest.NewFakeClock(time.Date(2026, 8, 17, 8, 0, 0, 0, clock.Zurich)),
			Listener: ln,
			DB:       db,
			Log:      slog.New(slog.NewTextHandler(logs, nil)),
		})
		done <- result{a, err}
	}()

	testfx.Eventually(t, "the first connect has been refused and retried", func() bool {
		return strings.Contains(logs.String(), "database not reachable yet, retrying")
	})
	select {
	case r := <-done:
		t.Fatalf("Start returned before the database was reachable: %v", r.err)
	default:
	}

	// The database becomes reachable: a forwarder on the port that refused.
	proxy, err := net.Listen("tcp", proxyAddr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proxy.Close() })
	network, target := pgconn.NetworkAddress(real.Host, real.Port)
	go func() {
		for {
			c, err := proxy.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				u, err := net.Dial(network, target)
				if err != nil {
					return
				}
				defer u.Close()
				go func() { _, _ = io.Copy(u, c); _ = u.Close() }()
				_, _ = io.Copy(c, u)
			}()
		}
	}()

	r := <-done
	if r.err != nil {
		t.Fatalf("Start after the database came up: %v", r.err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.a.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}
