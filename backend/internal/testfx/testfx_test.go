package testfx

import (
	"context"
	"slices"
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

	shipped, err := migrate.Load(migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	for name, pool := range map[string]interface {
		QueryRow(context.Context, string, ...any) pgx.Row
		Query(context.Context, string, ...any) (pgx.Rows, error)
	}{"a": a, "b": b} {
		pending, err := migrate.Pending(ctx, pool, shipped)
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

// Sweep drops leftover clones and old templates and keeps the current template. The test uses its
// own prefixes: the real ones belong to the tests that run next to this one.
func TestSweep_dropsLeftoversAndKeepsTheCurrentTemplate(t *testing.T) {
	admin := adminOrSkip(t)
	ctx := context.Background()
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	unique := uniqueName()[len(clonePrefix):]
	clones, templates := "schulkern_sweeptest_c_"+unique+"_", "schulkern_sweeptest_tpl_"+unique+"_"
	keep := templates + "current"
	all := []string{clones + "a", clones + "b", templates + "old", templates + "old_building", keep, "schulkern_sweeptest_other_" + unique}
	for _, name := range all {
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident(name)+" TEMPLATE template0"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = DropDatabase(context.Background(), admin, name) })
	}

	dropped, err := sweep(ctx, admin, clones, templates, keep)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{clones + "a", clones + "b", templates + "old", templates + "old_building"}; !slices.Equal(dropped, want) {
		t.Fatalf("dropped %v, want %v", dropped, want)
	}
	for _, name := range all {
		var exists bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if want := !slices.Contains(dropped, name); exists != want {
			t.Errorf("%s exists = %v, want %v", name, exists, want)
		}
	}
	if again, err := sweep(ctx, admin, clones, templates, keep); err != nil || len(again) != 0 {
		t.Fatalf("second sweep: %v, %v; want nothing left to drop", again, err)
	}
}

func TestGoroutineBaseline_failsOnALeakAndWaitsForUnwinding(t *testing.T) {
	// A goroutine that ends shortly after the check starts is not a leak.
	release := make(chan struct{})
	check := GoroutineBaseline(t)
	go func() { <-release }()
	go close(release)
	check()

	// One that stays is, and the failure shows its stack.
	block := make(chan struct{})
	defer close(block)
	rec := &recorder{TB: t}
	check = goroutineBaseline(rec, 50*time.Millisecond)
	go func() { <-block }()
	runIsolated(check)
	if !rec.failed {
		t.Fatal("a goroutine that outlives the shutdown must fail the check")
	}
}
