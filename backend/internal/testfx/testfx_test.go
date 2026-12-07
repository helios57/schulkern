package testfx

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/migrations"
)

// The K1 clone test: two tests' databases are migrated, separate from each
// other and from the template.
func TestNewPool_clonesAreMigratedAndIsolated(t *testing.T) {
	ctx := context.Background()
	a, b := NewPool(t), NewPool(t)

	var dbA, dbB string
	if err := a.QueryRow(ctx, "SELECT current_database()").Scan(&dbA); err != nil {
		t.Fatal(err)
	}
	if err := b.QueryRow(ctx, "SELECT current_database()").Scan(&dbB); err != nil {
		t.Fatal(err)
	}
	if dbA == dbB {
		t.Fatalf("both pools are on %q", dbA)
	}

	for name, pool := range map[string]interface {
		QueryRow(context.Context, string, ...any) pgx.Row
		Query(context.Context, string, ...any) (pgx.Rows, error)
	}{"a": a, "b": b} {
		pending, err := migrate.Pending(ctx, pool, migrations.FS)
		if err != nil || pending != 0 {
			t.Fatalf("clone %s: pending = %d, err = %v; want a current schema", name, pending, err)
		}
	}

	now := time.Date(2026, 8, 17, 8, 0, 0, 0, time.UTC)
	if _, err := a.Exec(ctx,
		`INSERT INTO background_jobs (feature, kind, payload, status, run_at, created_at)
		 VALUES ('core', 'test', '\x', 'QUEUED', $1, $1)`, now); err != nil {
		t.Fatal(err)
	}
	var inA, inB int
	if err := a.QueryRow(ctx, "SELECT count(*) FROM background_jobs").Scan(&inA); err != nil {
		t.Fatal(err)
	}
	if err := b.QueryRow(ctx, "SELECT count(*) FROM background_jobs").Scan(&inB); err != nil {
		t.Fatal(err)
	}
	if inA != 1 || inB != 0 {
		t.Fatalf("rows: a = %d, b = %d; want 1 and 0", inA, inB)
	}

	// A third clone made after the write still starts empty: the template was not touched.
	c := NewPool(t)
	var inC int
	if err := c.QueryRow(ctx, "SELECT count(*) FROM background_jobs").Scan(&inC); err != nil {
		t.Fatal(err)
	}
	if inC != 0 {
		t.Fatalf("a new clone has %d rows; the template was polluted", inC)
	}
}

func TestEnsureTemplate_concurrentCallersGetOneTemplate(t *testing.T) {
	admin := adminOrSkip(t)
	ctx := context.Background()

	const callers = 6
	names := make([]string, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() { names[i], errs[i] = EnsureTemplate(ctx, admin) })
	}
	wg.Wait()
	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if names[i] != names[0] {
			t.Fatalf("caller %d got %q, caller 0 got %q", i, names[i], names[0])
		}
	}

	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var count int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM pg_database WHERE datname = $1", names[0]).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("%d databases named %q", count, names[0])
	}
}

func TestCleanup_dropsTheClone(t *testing.T) {
	admin := adminOrSkip(t)
	ctx := context.Background()

	var name string
	t.Run("uses a clone", func(t *testing.T) {
		pool := NewPool(t)
		if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&name); err != nil {
			t.Fatal(err)
		}
	})

	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatalf("clone %q still exists after its test ended", name)
	}
}

func TestMissingURL_failsUnlessAbsenceIsDeclared(t *testing.T) {
	t.Setenv(EnvURL, "")

	t.Run("fails by default", func(t *testing.T) {
		t.Setenv(EnvUnavailable, "")
		rec := &recorder{TB: t}
		runIsolated(func() { adminOrSkip(rec) })
		if !rec.failed || rec.skipped {
			t.Fatalf("failed = %v, skipped = %v; want a failure", rec.failed, rec.skipped)
		}
	})
	t.Run("skips when declared", func(t *testing.T) {
		t.Setenv(EnvUnavailable, "1")
		rec := &recorder{TB: t}
		runIsolated(func() { adminOrSkip(rec) })
		if rec.failed || !rec.skipped {
			t.Fatalf("failed = %v, skipped = %v; want a skip", rec.failed, rec.skipped)
		}
	})
}

// recorder captures Fatalf and Skipf instead of ending the real test.
type recorder struct {
	testing.TB
	failed, skipped bool
}

func (r *recorder) Helper() {}
func (r *recorder) Fatalf(string, ...any) {
	r.failed = true
	panic(stop{})
}
func (r *recorder) Skipf(string, ...any) {
	r.skipped = true
	panic(stop{})
}

type stop struct{}

func runIsolated(f func()) {
	defer func() {
		if v := recover(); v != nil {
			if _, ok := v.(stop); !ok {
				panic(v)
			}
		}
	}()
	f()
}
