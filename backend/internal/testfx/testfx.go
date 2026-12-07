// Package testfx gives every test its own PostgreSQL 18 database: a clone of a
// fixture template (ADR-11, AGENTS.md §6.8).
//
// Ported from lernja-proto/sdk/go/testing/testdb. Kept: clones are reached by
// config (pgx.ConnectConfig), never by a rebuilt connection string, because
// (*pgx.ConnConfig).ConnString() returns the original DSN and would silently
// point at the wrong database; a missing database fails the test unless the
// environment declares that it has none. Changed (AGENTS.md §3): testfx builds
// the template itself, under an advisory lock, from a superuser DSN; its name
// is keyed by a hash of the migrations (and of the seed, from slice K2).
//
// Environment:
//
//	SCHULKERN_TEST_DB_URL            superuser DSN of the maintenance database,
//	                                 e.g. postgres://postgres@postgres:5432/postgres
//	SCHULKERN_TEST_DB_UNAVAILABLE=1  declares that there is no PostgreSQL here:
//	                                 tests skip instead of failing
//
// The same functions serve Go tests (NewPool, NewEmpty, GoroutineBaseline),
// the journey harness (cmd/schulkern-e2e: EnsureTemplate, CreateClone,
// DropDatabase) and the start of a gate or journey run (Sweep, through
// tools/dbsweep).
package testfx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/migrations"
)

const (
	// EnvURL names the superuser DSN.
	EnvURL = "SCHULKERN_TEST_DB_URL"
	// EnvUnavailable turns a missing DSN into a skip. It is the only way.
	EnvUnavailable = "SCHULKERN_TEST_DB_UNAVAILABLE"

	templatePrefix = "schulkern_tpl_"
	clonePrefix    = "schulkern_t_"

	// templateLockKey serialises template builds across processes.
	templateLockKey int64 = 0x5343484b54504c // "SCHKTPL"

	// poolMaxConns caps a test's pool so that many parallel tests stay inside max_connections.
	poolMaxConns int32 = 8
)

// ErrNoDatabase means SCHULKERN_TEST_DB_URL is not set.
var ErrNoDatabase = errors.New("testfx: " + EnvURL + " is not set")

// AdminConfig parses SCHULKERN_TEST_DB_URL.
func AdminConfig() (*pgx.ConnConfig, error) {
	dsn := os.Getenv(EnvURL)
	if dsn == "" {
		return nil, ErrNoDatabase
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("testfx: parsing %s: %w", EnvURL, err)
	}
	return cfg, nil
}

// TemplateName is the name of the template for the current migrations.
func TemplateName() (string, error) {
	sum, err := migrate.Checksum(migrations.FS)
	if err != nil {
		return "", err
	}
	return templatePrefix + sum[:16], nil
}

// EnsureTemplate builds the fixture template if it does not exist yet and
// returns its name. Concurrent callers (test packages, Playwright workers)
// wait on an advisory lock; all but the first find the template ready.
func EnsureTemplate(ctx context.Context, admin *pgx.ConnConfig) (string, error) {
	name, err := TemplateName()
	if err != nil {
		return "", err
	}
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return "", fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		return "", fmt.Errorf("testfx: taking the template lock: %w", err)
	}
	// Closing the connection releases the lock.

	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		return "", fmt.Errorf("testfx: looking for the template: %w", err)
	}
	if exists {
		return name, nil
	}

	// Build under a temporary name and rename at the end, so a crashed build never leaves a
	// half-filled template behind.
	building := name + "_building"
	if err := DropDatabase(ctx, admin, building); err != nil {
		return "", err
	}
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident(building)); err != nil {
		return "", fmt.Errorf("testfx: creating the template: %w", err)
	}
	if err := fill(ctx, configForDB(admin, building)); err != nil {
		return "", err
	}
	if _, err := conn.Exec(ctx, "ALTER DATABASE "+ident(building)+" RENAME TO "+ident(name)); err != nil {
		return "", fmt.Errorf("testfx: publishing the template: %w", err)
	}
	return name, nil
}

// fill applies the migrations to the template. Slice K2 adds the seed here.
func fill(ctx context.Context, cfg *pgx.ConnConfig) error {
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("testfx: connecting to the template: %w", err)
	}
	// The template must have no session when it is cloned.
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := migrate.Apply(ctx, conn, migrations.FS, clock.SystemClock{}.Now()); err != nil {
		return fmt.Errorf("testfx: migrating the template: %w", err)
	}
	return nil
}

// CreateClone creates a database from the template and returns its name and a
// config that connects to it.
func CreateClone(ctx context.Context, admin *pgx.ConnConfig) (string, *pgx.ConnConfig, error) {
	template, err := EnsureTemplate(ctx, admin)
	if err != nil {
		return "", nil, err
	}
	return createDatabase(ctx, admin, template)
}

func createDatabase(ctx context.Context, admin *pgx.ConnConfig, template string) (string, *pgx.ConnConfig, error) {
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return "", nil, fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	name := uniqueName()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident(name)+" TEMPLATE "+ident(template)); err != nil {
		return "", nil, fmt.Errorf("testfx: cloning %s: %w", template, err)
	}
	return name, configForDB(admin, name), nil
}

// DropDatabase drops a database and ends any session still attached to it.
func DropDatabase(ctx context.Context, admin *pgx.ConnConfig, name string) error {
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+ident(name)+" WITH (FORCE)"); err != nil {
		return fmt.Errorf("testfx: dropping %s: %w", name, err)
	}
	return nil
}

// NewPool returns a pool on a fresh clone of the fixture template. The clone
// is dropped when the test ends.
func NewPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	admin := adminOrSkip(t)
	name, cfg, err := CreateClone(context.Background(), admin)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return poolFor(t, admin, name, cfg)
}

// NewEmpty returns a pool on a fresh empty database (no migrations), for tests
// of the migration runner itself.
func NewEmpty(t testing.TB) *pgxpool.Pool {
	t.Helper()
	admin := adminOrSkip(t)
	name, cfg, err := createDatabase(context.Background(), admin, "template0")
	if err != nil {
		t.Fatalf("%v", err)
	}
	return poolFor(t, admin, name, cfg)
}

func poolFor(t testing.TB, admin *pgx.ConnConfig, name string, cfg *pgx.ConnConfig) *pgxpool.Pool {
	t.Helper()
	t.Cleanup(func() {
		if err := DropDatabase(context.Background(), admin, name); err != nil {
			t.Errorf("%v", err)
		}
	})

	// The pool takes the parsed config; it is never serialised back to a DSN (package doc).
	poolCfg, err := pgxpool.ParseConfig("")
	if err != nil {
		t.Fatalf("testfx: %v", err)
	}
	poolCfg.ConnConfig = cfg
	poolCfg.MaxConns = poolMaxConns
	pool, err := pgxpool.NewWithConfig(context.Background(), poolCfg)
	if err != nil {
		t.Fatalf("testfx: creating the pool for %s: %v", name, err)
	}
	t.Cleanup(pool.Close) // runs before the drop above

	// The invariant this package protects, checked instead of trusted.
	var actual string
	if err := pool.QueryRow(context.Background(), "SELECT current_database()").Scan(&actual); err != nil {
		t.Fatalf("testfx: probing %s: %v", name, err)
	}
	if actual != name {
		t.Fatalf("testfx: connected to %q, want the clone %q", actual, name)
	}
	return pool
}

// adminOrSkip ends the test when no database is configured: it fails, unless
// the environment has declared that it has no PostgreSQL.
func adminOrSkip(t testing.TB) *pgx.ConnConfig {
	t.Helper()
	admin, err := AdminConfig()
	if err == nil {
		return admin
	}
	if errors.Is(err, ErrNoDatabase) && os.Getenv(EnvUnavailable) != "" {
		//skipguard:allow declared absence of PostgreSQL; the default below is a failure
		t.Skipf("testfx: %s is set: no PostgreSQL in this environment", EnvUnavailable)
	}
	t.Fatalf("%v. Run the tests through ci/gates.sh or ci/dev.sh (they provide PostgreSQL 18), "+
		"or declare the absence with %s=1.", err, EnvUnavailable)
	return nil
}

// configForDB copies base and points the copy at db.
func configForDB(base *pgx.ConnConfig, db string) *pgx.ConnConfig {
	cfg := base.Copy()
	cfg.Database = db
	return cfg
}

func uniqueName() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("testfx: crypto/rand: " + err.Error())
	}
	return clonePrefix + hex.EncodeToString(b[:])
}

func ident(name string) string { return pgx.Identifier{name}.Sanitize() }

// Sweep drops what a killed run left behind: every clone and every template
// except the one for the current migrations. A process that is killed cannot
// drop its clone, and every change of the migrations leaves the previous
// template. It runs at the start of ci/gates.sh and of a journey run, never
// while tests run: it would take their clones away. It returns the names it
// dropped.
func Sweep(ctx context.Context, admin *pgx.ConnConfig) ([]string, error) {
	keep, err := TemplateName()
	if err != nil {
		return nil, err
	}
	return sweep(ctx, admin, clonePrefix, templatePrefix, keep)
}

func sweep(ctx context.Context, admin *pgx.ConnConfig, clones, templates, keep string) ([]string, error) {
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return nil, fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	// Not while a template is being built (its temporary name has the template prefix).
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		return nil, fmt.Errorf("testfx: taking the template lock: %w", err)
	}

	rows, err := conn.Query(ctx, "SELECT datname FROM pg_database ORDER BY datname")
	if err != nil {
		return nil, fmt.Errorf("testfx: listing the databases: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("testfx: listing the databases: %w", err)
	}
	var dropped []string
	for _, name := range names {
		leftover := strings.HasPrefix(name, clones) || (strings.HasPrefix(name, templates) && name != keep)
		if !leftover {
			continue
		}
		if err := DropDatabase(ctx, admin, name); err != nil {
			return dropped, err
		}
		dropped = append(dropped, name)
	}
	return dropped, nil
}

// GoroutineBaseline notes how many goroutines run now and returns the check
// for the end of the test: once the thing under test has shut down, no more
// goroutines may run than before (AGENTS.md §6.6). The check waits for
// goroutines that are still unwinding and fails with their stacks.
func GoroutineBaseline(t testing.TB) (check func()) {
	t.Helper()
	return goroutineBaseline(t, 5*time.Second)
}

func goroutineBaseline(t testing.TB, patience time.Duration) func() {
	before := runtime.NumGoroutine()
	return func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), patience)
		defer cancel()
		for runtime.NumGoroutine() > before {
			if ctx.Err() != nil {
				stacks := make([]byte, 1<<16)
				stacks = stacks[:runtime.Stack(stacks, true)]
				t.Fatalf("testfx: %d goroutines run after the shutdown, %d ran before the start:\n%s",
					runtime.NumGoroutine(), before, stacks)
				return
			}
			runtime.Gosched()
		}
	}
}
