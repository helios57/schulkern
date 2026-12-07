// Package app wires one installation: configuration, the database pool, the
// migrations and the HTTP server. cmd/schulkern (release) and
// cmd/schulkern-e2e (test build, ADR-11) start the same wiring; the test
// build only injects a settable clock, a listener on a free port and its
// database clone.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/migrations"
	"github.com/helios57/schulkern/backend/web"
)

// poolMaxConns is the pool size of OPERATIONS-AND-DEPLOYMENT §1.
const poolMaxConns = 16

// Options are the injected parts. The zero value is the release wiring.
type Options struct {
	Clock    clock.Clock     // default: clock.SystemClock
	Listener net.Listener    // default: listen on Config.ListenAddr
	DB       *pgx.ConnConfig // default: parsed from Config.DBURL
	Log      *slog.Logger    // default: slog.Default()
}

// App is a running installation.
type App struct {
	clock      clock.Clock
	log        *slog.Logger
	pool       *pgxpool.Pool
	http       *http.Server
	listener   net.Listener
	migrations []migrate.Migration // loaded once at start; /readyz compares the database with them
	served     chan struct{}       // closed when the server has stopped serving
	serveErr   error               // why it stopped, nil after a Shutdown; read only after served is closed
	busyMu     sync.Mutex
	busy       map[net.Conn]struct{} // HTTP connections with a request in flight
}

// Stats are the figures the leak check reads after every test (AGENTS.md §6.6).
type Stats struct {
	Connections int64 `json:"connections"` // open connections with a request or a socket on them
	Streams     int64 `json:"streams"`     // open RPC streams (slice K3)
	Subscribers int64 `json:"subscribers"` // event subscribers (slice K4)
}

// Start connects to the database, applies pending migrations and serves. It
// owns an injected listener from the first line on: when Start fails, the
// listener is closed.
func Start(ctx context.Context, cfg Config, opts Options) (_ *App, err error) {
	a := &App{clock: opts.Clock, log: opts.Log, listener: opts.Listener, served: make(chan struct{}), busy: map[net.Conn]struct{}{}}
	defer func() {
		if err == nil {
			return
		}
		if a.listener != nil {
			_ = a.listener.Close()
		}
		if a.pool != nil {
			a.pool.Close()
		}
	}()
	if a.clock == nil {
		a.clock = clock.SystemClock{}
	}
	if a.log == nil {
		a.log = slog.Default()
	}

	poolCfg, err := pgxpool.ParseConfig(cfg.DBURL)
	if err != nil {
		// pgx repeats the DSN in its error; it may hold a password.
		return nil, errors.New("app: SCHULKERN_DB_URL is not a valid PostgreSQL connection string")
	}
	if opts.DB != nil {
		poolCfg.ConnConfig = opts.DB
	}
	poolCfg.MaxConns = poolMaxConns

	if a.migrations, err = migrate.Load(migrations.FS); err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	if err := a.migrate(ctx, poolCfg.ConnConfig); err != nil {
		return nil, err
	}
	if a.pool, err = pgxpool.NewWithConfig(ctx, poolCfg); err != nil {
		return nil, fmt.Errorf("app: creating the database pool: %w", err)
	}

	if a.listener == nil {
		// The one place under internal/ that opens a listening socket (gate in ci/gates-inner.sh).
		if a.listener, err = net.Listen("tcp", cfg.ListenAddr); err != nil {
			return nil, fmt.Errorf("app: listening: %w", err)
		}
	}
	a.http = &http.Server{
		Handler:           httpapi.NewHandler(httpapi.Options{Ready: a.Ready, Web: web.FS(), BaseURL: cfg.BaseURL}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ConnState:         a.trackConn,
	}
	go func() {
		if err := a.http.Serve(a.listener); !errors.Is(err, http.ErrServerClosed) {
			a.serveErr = err
		}
		close(a.served)
	}()
	a.log.Info("serving", "addr", a.listener.Addr().String(), "env", string(cfg.Env))
	return a, nil
}

func (a *App) migrate(ctx context.Context, db *pgx.ConnConfig) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return fmt.Errorf("app: connecting to the database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	applied, err := migrate.ApplyLoaded(ctx, conn, a.migrations, a.clock.Now())
	if err != nil {
		return fmt.Errorf("app: %w", err)
	}
	if applied > 0 {
		a.log.Info("migrations applied", "count", applied)
	}
	return nil
}

// trackConn counts connections that carry a request (or, from K3, a socket).
func (a *App) trackConn(c net.Conn, state http.ConnState) {
	a.busyMu.Lock()
	defer a.busyMu.Unlock()
	if state == http.StateActive {
		a.busy[c] = struct{}{}
	} else {
		// Idle, closed or hijacked (a hijacked socket is counted by wsgrpc from slice K3).
		delete(a.busy, c)
	}
}

// Addr is the address the server listens on.
func (a *App) Addr() net.Addr { return a.listener.Addr() }

// Done is closed when the server has stopped serving: after Shutdown, or by
// itself when its listener failed. Shutdown then returns why.
func (a *App) Done() <-chan struct{} { return a.served }

// Ready is the /readyz check: the database answers and the schema is current.
func (a *App) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	pending, err := migrate.Pending(ctx, a.pool, a.migrations)
	if err != nil {
		a.log.Warn("not ready", "check", "database")
		return err
	}
	if pending > 0 {
		a.log.Warn("not ready", "check", "migrations", "pending", pending)
		return fmt.Errorf("app: %d migrations pending", pending)
	}
	return nil
}

// Quiesce returns when the installation has nothing left to do at the current
// clock time: due jobs have run (slice K2) and the outbox is drained (slice
// K4). The test build calls it after moving the clock; nothing is due yet in
// this slice.
func (a *App) Quiesce(context.Context) error { return nil }

// Stats returns the live counters.
func (a *App) Stats() Stats {
	a.busyMu.Lock()
	defer a.busyMu.Unlock()
	return Stats{Connections: int64(len(a.busy))}
}

// Shutdown stops accepting, lets running requests finish and closes the pool.
// When ctx expires first, the remaining connections are cut and ctx's error is
// returned; Shutdown never waits longer than ctx allows, also not for a pool
// connection that is still borrowed (the pool then closes in the background
// once it is returned). It may be called again, and after the server ended by
// itself; it then returns at once with the error that ended the server, if any.
// From slice K3 it calls wsgrpcSrv.Shutdown before httpSrv.Shutdown (AGENTS.md §5).
func (a *App) Shutdown(ctx context.Context) error {
	err := a.http.Shutdown(ctx)
	if err != nil {
		// Requests that outlive the grace period must not keep the process (and its pool) alive.
		_ = a.http.Close()
	}
	<-a.served
	if err == nil {
		err = a.serveErr
	}
	// pool.Close waits until every borrowed connection is back.
	closed := make(chan struct{})
	go func() {
		a.pool.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-ctx.Done():
		if err == nil {
			err = ctx.Err()
		}
	}
	return err
}
