// Package testfx gives every test its own PostgreSQL 18 database: a clone of a
// fixture template (ADR-11, AGENTS.md §6.8).
//
// Ported from lernja-proto/sdk/go/testing/testdb. Kept: clones are reached by
// config (pgx.ConnectConfig), never by a rebuilt connection string, because
// (*pgx.ConnConfig).ConnString() returns the original DSN and would silently
// point at the wrong database; a missing database fails the test unless the
// environment declares that it has none. Changed (AGENTS.md §3): testfx builds
// the template itself, under an advisory lock, from a superuser DSN; its name
// is keyed by a hash of the migrations, of the access log's schema, of the seed (internal/seed) and of the
// instant it is built at, FixtureStart.
//
// Environment:
//
//	SCHULKERN_TEST_DB_URL            superuser DSN of the maintenance database,
//	                                 e.g. postgres://postgres@/postgres?host=/var/run/postgresql
//	SCHULKERN_TEST_DB_UNAVAILABLE=1  declares that there is no PostgreSQL here:
//	                                 tests skip instead of failing
//	SCHULKERN_TEST_RUN_ID            eight hex digits that start the name of every
//	                                 clone of one gate run, so the run can prove
//	                                 that it left none behind (Leftover)
//
// Several runs may share one PostgreSQL (two worktrees on one machine). They
// never take each other's databases: a clone is created under a shared
// advisory lock, the sweep works under the exclusive one and drops only
// databases that have no session and are older than SweepAge.
//
// The same functions serve Go tests (NewPool, NewEmpty, GoroutineBaseline),
// the journey harness (cmd/schulkern-e2e: EnsureTemplate, CreateClone,
// DropDatabase) and the gates (Sweep at the start of a run, Leftover after the
// tests, both through tools/dbsweep).
package testfx

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/migrations"
)

const (
	// EnvURL names the superuser DSN.
	EnvURL = "SCHULKERN_TEST_DB_URL"
	// EnvUnavailable turns a missing DSN into a skip. It is the only way.
	EnvUnavailable = "SCHULKERN_TEST_DB_UNAVAILABLE"
	// EnvRunID names the run: eight hex digits, the start of every clone's name.
	EnvRunID = "SCHULKERN_TEST_RUN_ID"

	// SweepAge is how old a database without a session must be before the sweep
	// takes it for a leftover. A clone of a running test is younger or has a
	// session; a killed run's clones are swept by a run that starts later.
	SweepAge = 5 * time.Minute

	// SessionTemplateAge is how old a session template without a session must be before the
	// sweep takes it for a leftover: longer than any journey run, which clones it until its end.
	SessionTemplateAge = 12 * time.Hour

	templatePrefix = "schulkern_tpl_"
	clonePrefix    = "schulkern_t_"
	// SessionTemplatePrefix starts the name of a journey run's session template: a clone of the
	// fixture template in which the setup project signed the staff personas in for real
	// (AGENTS.md §6.8 Sessions, cmd/schulkern-e2e). The tests of the run clone it.
	SessionTemplatePrefix = "schulkern_ss_"
	// derivedPrefix starts the name of a derived template: a clone of the fixture template that a
	// fill function turned into another starting state once (DerivedTemplate), such as the demo
	// seed of a demo instance (cmd/schulkern-e2e). Its servers clone it instead of repeating the fill.
	derivedPrefix = "schulkern_dt_"

	// templateLockKey guards the templates across processes: exclusive while one is built or
	// while the sweep drops databases, shared while a clone is made from one.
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

// DSN is the connection string of a config, as an operator's Secret holds it. A server reached through its socket (deploy/compose.yaml) has
// its directory as the host, which stands in the query of the URL.
func DSN(c *pgx.ConnConfig) string {
	u := url.URL{Scheme: "postgres", User: url.User(c.User), Path: "/" + c.Database}
	if c.Password != "" {
		u.User = url.UserPassword(c.User, c.Password)
	}
	q := url.Values{}
	if network, _ := pgconn.NetworkAddress(c.Host, c.Port); network == "unix" {
		q.Set("host", c.Host)
		q.Set("port", strconv.Itoa(int(c.Port)))
	} else {
		u.Host = net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port)))
	}
	if c.TLSConfig == nil {
		q.Set("sslmode", "disable")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// FixtureStart is the instant every fixture begins at: Monday, 11 January 2027, 08:00 in Zurich,
// the first lesson of an ordinary school week (winter time, the Christmas holidays are over). The
// fixture template is built at this instant, and the test build's clock starts there unless a
// test sets another one, so no fixture and no test depends on the day it runs.
func FixtureStart() time.Time { return seed.FixtureStart() }

// TemplateName is the name of the template for the current migrations and seed.
func TemplateName() (string, error) { return templateName(FixtureStart()) }

// templateName keys the template by what it is built from: the migrations, the seed and the instant.
func templateName(start time.Time) (string, error) {
	sum, err := migrate.Checksum(migrations.FS)
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(sum + " " + accesslog.DDL + anyTime + " " + seed.Hash() + " " + start.UTC().Format(time.RFC3339)))
	return templatePrefix + hex.EncodeToString(key[:8]), nil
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

// auditRoles creates the roles of `schulkern bootstrap` where the server has none yet: the schema `audit` belongs to one of them and lets the
// other execute its functions. Nobody signs in with them here.
const auditRoles = `DO $$ DECLARE r text; BEGIN
	FOREACH r IN ARRAY ARRAY['schulkern_app', 'schulkern_audit_owner'] LOOP
		BEGIN EXECUTE format('CREATE ROLE %I NOLOGIN', r); EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END;
	END LOOP;
END $$`

// InstallAccessLog gives a database the schema `audit` as `schulkern bootstrap` does.
func InstallAccessLog(ctx context.Context, conn *pgx.Conn) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, auditRoles); err != nil {
			return err
		}
		if err := accesslog.Install(ctx, tx); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, anyTime)
		return err
	})
}

// anyTime lets the access log of a test database take the instants of the settable clock, which may lie years from the real day: the function that
// compares them with the clock of the database answers the end of time. The limits themselves are tested on a database without it
// (internal/core/accesslog).
const anyTime = `CREATE OR REPLACE FUNCTION audit.database_time() RETURNS timestamptz LANGUAGE sql VOLATILE SET search_path = pg_catalog, pg_temp
	AS $$ SELECT 'infinity'::timestamptz $$`

// fill applies the migrations to the template and writes the seed, both at FixtureStart.
func fill(ctx context.Context, cfg *pgx.ConnConfig) error {
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("testfx: connecting to the template: %w", err)
	}
	// The template must have no session when it is cloned.
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := migrate.Apply(ctx, conn, migrations.FS, FixtureStart()); err != nil {
		return fmt.Errorf("testfx: migrating the template: %w", err)
	}
	if err := InstallAccessLog(ctx, conn); err != nil {
		return fmt.Errorf("testfx: the access log of the template: %w", err)
	}
	if err := seed.Fill(ctx, conn, FixtureStart()); err != nil {
		return fmt.Errorf("testfx: seeding the template: %w", err)
	}
	return nil
}

// CreateClone creates a database from the template and returns its name and a
// config that connects to it. The clone is made under the shared template
// lock, so a sweep of another run (exclusive) cannot drop the template between
// the look and the copy.
func CreateClone(ctx context.Context, admin *pgx.ConnConfig) (string, *pgx.ConnConfig, error) {
	template, err := TemplateName()
	if err != nil {
		return "", nil, err
	}
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return "", nil, fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx)) // releases the lock

	for range 3 {
		if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock_shared($1)", templateLockKey); err != nil {
			return "", nil, fmt.Errorf("testfx: taking the template lock: %w", err)
		}
		var exists bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", template).Scan(&exists); err != nil {
			return "", nil, fmt.Errorf("testfx: looking for the template: %w", err)
		}
		if exists {
			name := uniqueName()
			if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident(name)+" TEMPLATE "+ident(template)); err != nil {
				return "", nil, fmt.Errorf("testfx: cloning %s: %w", template, err)
			}
			return name, configForDB(admin, name), nil
		}
		// Building needs the exclusive lock, which this session's shared one would block.
		if _, err := conn.Exec(ctx, "SELECT pg_advisory_unlock_shared($1)", templateLockKey); err != nil {
			return "", nil, fmt.Errorf("testfx: releasing the template lock: %w", err)
		}
		if _, err := EnsureTemplate(ctx, admin); err != nil {
			return "", nil, err
		}
	}
	return "", nil, fmt.Errorf("testfx: the template %s disappeared three times while it was cloned", template)
}

// DerivedTemplate is a template derived from the fixture template: Variant names what Fill makes of
// a clone of it and must change with everything the result depends on (the caller's inputs and its
// code); the template's name is keyed by it and by the fixture template's name.
type DerivedTemplate struct {
	Variant string
	Fill    func(ctx context.Context, db *pgx.ConnConfig) error
}

// Name is the name of the derived template.
func (d DerivedTemplate) Name() (string, error) {
	base, err := TemplateName()
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(base + " " + d.Variant))
	return derivedPrefix + hex.EncodeToString(key[:12]), nil
}

// Ensure builds the derived template if it does not exist yet and returns its name. Builders of the
// same template wait on an advisory lock of their own; the fill runs on a clone of the fixture
// template under a temporary name, outside the template lock (clones of other templates go on), and
// the result is published by a rename, so a crashed build never leaves a half-filled template.
func (d DerivedTemplate) Ensure(ctx context.Context, admin *pgx.ConnConfig) (string, error) {
	name, err := d.Name()
	if err != nil {
		return "", err
	}
	base, err := EnsureTemplate(ctx, admin)
	if err != nil {
		return "", err
	}
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return "", fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx)) // releases the locks
	lock := sha256.Sum256([]byte(name))
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", int64(binary.BigEndian.Uint64(lock[:8]))); err != nil {
		return "", fmt.Errorf("testfx: taking the lock of %s: %w", name, err)
	}
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		return "", fmt.Errorf("testfx: looking for %s: %w", name, err)
	}
	if exists {
		return name, nil
	}
	building := name + "_building"
	if err := DropDatabase(ctx, admin, building); err != nil {
		return "", err
	}
	// The fixture template is copied under the shared template lock, like every clone.
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock_shared($1)", templateLockKey); err != nil {
		return "", fmt.Errorf("testfx: taking the template lock: %w", err)
	}
	_, err = conn.Exec(ctx, "CREATE DATABASE "+ident(building)+" TEMPLATE "+ident(base))
	if _, unlock := conn.Exec(ctx, "SELECT pg_advisory_unlock_shared($1)", templateLockKey); err == nil && unlock != nil {
		err = unlock
	}
	if err != nil {
		return "", fmt.Errorf("testfx: cloning %s for %s: %w", base, name, err)
	}
	if err := d.Fill(ctx, configForDB(admin, building)); err != nil {
		_ = DropDatabase(context.WithoutCancel(ctx), admin, building)
		return "", fmt.Errorf("testfx: filling %s: %w", name, err)
	}
	if _, err := conn.Exec(ctx, "ALTER DATABASE "+ident(building)+" RENAME TO "+ident(name)); err != nil {
		_ = DropDatabase(context.WithoutCancel(ctx), admin, building)
		return "", fmt.Errorf("testfx: publishing %s: %w", name, err)
	}
	return name, nil
}

// CreateClone creates a database from the derived template, building the template first when it
// does not exist yet, under the shared template lock like CreateClone.
func (d DerivedTemplate) CreateClone(ctx context.Context, admin *pgx.ConnConfig) (string, *pgx.ConnConfig, error) {
	template, err := d.Name()
	if err != nil {
		return "", nil, err
	}
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return "", nil, fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx)) // releases the lock
	for range 3 {
		if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock_shared($1)", templateLockKey); err != nil {
			return "", nil, fmt.Errorf("testfx: taking the template lock: %w", err)
		}
		var exists bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", template).Scan(&exists); err != nil {
			return "", nil, fmt.Errorf("testfx: looking for %s: %w", template, err)
		}
		if exists {
			name := uniqueName()
			if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident(name)+" TEMPLATE "+ident(template)); err != nil {
				return "", nil, fmt.Errorf("testfx: cloning %s: %w", template, err)
			}
			return name, configForDB(admin, name), nil
		}
		if _, err := conn.Exec(ctx, "SELECT pg_advisory_unlock_shared($1)", templateLockKey); err != nil {
			return "", nil, fmt.Errorf("testfx: releasing the template lock: %w", err)
		}
		if _, err := d.Ensure(ctx, admin); err != nil {
			return "", nil, err
		}
	}
	return "", nil, fmt.Errorf("testfx: the template %s disappeared three times while it was cloned", template)
}

// sessionTemplatePattern is the name of a session template: the prefix and 24 hex digits, the
// first eight of them the run's ID when the run has one (e2e/fixtures/global-setup.ts).
var sessionTemplatePattern = regexp.MustCompile(`^` + SessionTemplatePrefix + `[0-9a-f]{24}$`)

// CheckSessionTemplate fails unless name is the name of a session template.
func CheckSessionTemplate(name string) error {
	if !sessionTemplatePattern.MatchString(name) {
		return fmt.Errorf("testfx: %q is not a session template name (%s and 24 hex digits)", name, SessionTemplatePrefix)
	}
	return nil
}

// CreateCloneOf creates a database from a session template, under the shared template lock like
// CreateClone. The session template must exist: the setup project of the run builds it first.
func CreateCloneOf(ctx context.Context, admin *pgx.ConnConfig, template string) (string, *pgx.ConnConfig, error) {
	if err := CheckSessionTemplate(template); err != nil {
		return "", nil, err
	}
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return "", nil, fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx)) // releases the lock
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock_shared($1)", templateLockKey); err != nil {
		return "", nil, fmt.Errorf("testfx: taking the template lock: %w", err)
	}
	name := uniqueName()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident(name)+" TEMPLATE "+ident(template)); err != nil {
		return "", nil, fmt.Errorf("testfx: cloning the session template %s (did the setup project run?): %w", template, err)
	}
	return name, configForDB(admin, name), nil
}

// SaveAsSessionTemplate renames a clone that nobody uses any more to a session template name.
func SaveAsSessionTemplate(ctx context.Context, admin *pgx.ConnConfig, clone, name string) error {
	if err := CheckSessionTemplate(name); err != nil {
		return err
	}
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, "ALTER DATABASE "+ident(clone)+" RENAME TO "+ident(name)); err != nil {
		return fmt.Errorf("testfx: saving %s as the session template: %w", clone, err)
	}
	return nil
}

// DropSessionTemplate drops a session template at the end of its run.
func DropSessionTemplate(ctx context.Context, admin *pgx.ConnConfig, name string) error {
	if err := CheckSessionTemplate(name); err != nil {
		return err
	}
	return DropDatabase(ctx, admin, name)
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

// NewPool returns a pool on a fresh clone of the derived template, which the first caller builds.
func (d DerivedTemplate) NewPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	admin := adminOrSkip(t)
	name, cfg, err := d.CreateClone(context.Background(), admin)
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
		// The declared absence of PostgreSQL; the default below is a failure. The one skip skipguard
		// accepts; the gates have PostgreSQL, and a test that skips there fails the go-test gate.
		//skipguard:allow no-database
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

var runIDPattern = regexp.MustCompile(`^[0-9a-f]{8}$`)

// uniqueName returns a new clone name: the prefix and 24 hex digits, the first
// eight of them the run's ID when the environment names one.
func uniqueName() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("testfx: crypto/rand: " + err.Error())
	}
	name := hex.EncodeToString(b[:])
	if run := os.Getenv(EnvRunID); run != "" {
		if !runIDPattern.MatchString(run) {
			panic("testfx: " + EnvRunID + " must be eight hex digits")
		}
		name = run + name[len(run):]
	}
	return clonePrefix + name
}

func ident(name string) string { return pgx.Identifier{name}.Sanitize() }

// Sweep drops what a killed run left behind: clones, and templates other than
// the one for the current migrations. A process that is killed cannot drop
// its clone, and every change of the migrations leaves the previous template.
// It takes only databases that have no session and are older than SweepAge,
// so it never takes a database of a run that is under way next to this one.
// It returns the names it dropped.
func Sweep(ctx context.Context, admin *pgx.ConnConfig) ([]string, error) {
	keep, err := TemplateName()
	if err != nil {
		return nil, err
	}
	now := clock.SystemClock{}.Now()
	dropped, err := sweep(ctx, admin, clonePrefix, templatePrefix, keep, now.Add(-SweepAge))
	if err != nil {
		return dropped, err
	}
	// A session template has no session while its run clones it, so only a much older one is
	// taken: one that a killed run's global teardown could not drop.
	old, err := sweep(ctx, admin, SessionTemplatePrefix, SessionTemplatePrefix, "", now.Add(-SessionTemplateAge))
	dropped = append(dropped, old...)
	if err != nil {
		return dropped, err
	}
	// A derived template is cloned for as long as its inputs stay the same, so it too is taken only
	// when it is much older: one whose inputs (the fixture template, the test build) changed long ago.
	derived, err := sweep(ctx, admin, derivedPrefix, derivedPrefix, "", now.Add(-SessionTemplateAge))
	return append(dropped, derived...), err
}

// sweep drops the databases with the clone prefix, and those with the template
// prefix except keep, that have no session and were created before olderThan.
func sweep(ctx context.Context, admin *pgx.ConnConfig, clones, templates, keep string, olderThan time.Time) ([]string, error) {
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return nil, fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	// Exclusive: not while a template is being built (its temporary name has the template
	// prefix) and not while a clone is being made from one.
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		return nil, fmt.Errorf("testfx: taking the template lock: %w", err)
	}

	// PostgreSQL keeps no creation time; the PG_VERSION file of a database's directory is
	// written when the database is created and never again.
	rows, err := conn.Query(ctx, `
		SELECT d.datname,
		       (pg_stat_file('base/' || d.oid || '/PG_VERSION', true)).modification,
		       EXISTS (SELECT 1 FROM pg_stat_activity a WHERE a.datid = d.oid)
		FROM pg_database d
		ORDER BY d.datname`)
	if err != nil {
		return nil, fmt.Errorf("testfx: listing the databases: %w", err)
	}
	type database struct {
		name    string
		created *time.Time
		inUse   bool
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (database, error) {
		var d database
		err := row.Scan(&d.name, &d.created, &d.inUse)
		return d, err
	})
	if err != nil {
		return nil, fmt.Errorf("testfx: listing the databases: %w", err)
	}
	var dropped []string
	for _, d := range all {
		leftover := strings.HasPrefix(d.name, clones) || (strings.HasPrefix(d.name, templates) && d.name != keep)
		if !leftover || d.inUse || d.created == nil || !d.created.Before(olderThan) {
			continue
		}
		// Without FORCE: a session that attached since the listing keeps its database.
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+ident(d.name)); err != nil {
			var busy *pgconn.PgError
			if errors.As(err, &busy) && busy.Code == "55006" { // object_in_use
				continue
			}
			return dropped, fmt.Errorf("testfx: dropping %s: %w", d.name, err)
		}
		dropped = append(dropped, d.name)
	}
	return dropped, nil
}

// Leftover lists the clones and the session template of this run (EnvRunID)
// that still exist. After the tests of a run there must be none: every test and
// every test server drops its clone, and the journey run's global teardown
// drops its session template.
func Leftover(ctx context.Context, admin *pgx.ConnConfig) ([]string, error) {
	run := os.Getenv(EnvRunID)
	if !runIDPattern.MatchString(run) {
		return nil, errors.New("testfx: not measured: " + EnvRunID + " is not set to eight hex digits")
	}
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return nil, fmt.Errorf("testfx: connecting to the maintenance database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	rows, err := conn.Query(ctx, `
		SELECT datname FROM pg_database WHERE starts_with(datname, $1) OR starts_with(datname, $2) ORDER BY datname`,
		clonePrefix+run, SessionTemplatePrefix+run)
	if err != nil {
		return nil, fmt.Errorf("testfx: listing the databases: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("testfx: listing the databases: %w", err)
	}
	return names, nil
}

// GoroutineBaseline notes which goroutines run now and returns the check for
// the end of the test: once the thing under test has shut down, no goroutine
// may run that did not run before (AGENTS.md §6.6). It compares identities,
// not a count: a leaked goroutine is not hidden by another one that ended. The
// check waits for goroutines that are still unwinding and fails with the
// stacks of those that stay.
func GoroutineBaseline(t testing.TB) (check func()) {
	t.Helper()
	return goroutineBaseline(t, 5*time.Second)
}

func goroutineBaseline(t testing.TB, patience time.Duration) func() {
	before := goroutines()
	return func() {
		t.Helper()
		if leaked, _ := leakedGoroutines(before, patience); len(leaked) > 0 {
			t.Fatalf("testfx: %d goroutines run after the shutdown that did not run before the start:\n\n%s",
				len(leaked), strings.Join(leaked, "\n\n"))
		}
	}
}

// pollPause is the time between two looks of a check that polls: the
// goroutine check and Eventually.
const pollPause = 2 * time.Millisecond

// leakedGoroutines looks until no goroutine runs that is not in before, at
// most for patience. It returns the stacks of the goroutines that stay, and
// how often it looked.
//
// The patience is counted in pauses, not taken from a context with a deadline:
// such a context ends on a goroutine of its own (time.AfterFunc), which the
// last look would find and report as leaked. The timer of clock.Wait has no
// goroutine.
func leakedGoroutines(before map[string]string, patience time.Duration) (leaked []string, looks int) {
	pauses := int(patience / pollPause)
	for {
		looks++
		leaked = leaked[:0]
		for id, stack := range goroutines() {
			if _, ran := before[id]; !ran {
				leaked = append(leaked, stack)
			}
		}
		if len(leaked) == 0 {
			return nil, looks
		}
		if looks > pauses {
			sort.Strings(leaked)
			return leaked, looks
		}
		// A goroutine that unwinds signals nobody, so the check looks again after a
		// pause in real time. It must not spin: a loop on runtime.Gosched() holds a
		// core that the goroutines it waits for need.
		_ = clock.Wait(context.Background(), pollPause)
	}
}

// Eventually waits until cond holds, looking again after a short pause in
// real time, and fails the test if it does not hold within ten seconds. For
// what a test cannot wait on with a channel: a session that PostgreSQL has
// closed, a request that has reached the server. It is the one polling loop of
// the tests (a test never waits by itself, AGENTS.md §6.1), and it does not
// spin on a core.
func Eventually(t testing.TB, what string, cond func() bool) {
	t.Helper()
	EventuallyWithin(t, 10*time.Second, what, cond)
}

// EventuallyWithin is Eventually with a patience of its own: for what an installation does on
// its own schedule, e.g. a job that the next look of the runner (every 10 s) or of the relay's
// leader poll picks up.
func EventuallyWithin(t testing.TB, patience time.Duration, what string, cond func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	for !cond() {
		if clock.Wait(ctx, pollPause) != nil {
			t.Fatalf("never happened: %s", what)
			return
		}
	}
}

var goroutineHeader = regexp.MustCompile(`^goroutine (\d+) `)

// goroutines returns the stack of every goroutine by its ID (the number in
// "goroutine 12 [running]:" of a stack dump, which the runtime never reuses).
func goroutines() map[string]string {
	dump := make([]byte, 1<<16)
	for {
		n := runtime.Stack(dump, true)
		if n < len(dump) {
			dump = dump[:n]
			break
		}
		dump = make([]byte, 2*len(dump))
	}
	out := map[string]string{}
	for _, stack := range strings.Split(strings.TrimSpace(string(dump)), "\n\n") {
		if m := goroutineHeader.FindStringSubmatch(stack); m != nil {
			out[m[1]] = stack
		}
	}
	return out
}
