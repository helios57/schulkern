package testfx

import (
	"context"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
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
	message         string
}

func (r *recorder) Helper() {}
func (r *recorder) Fatalf(format string, args ...any) {
	r.failed = true
	r.message = fmt.Sprintf(format, args...)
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

// Sweep drops leftover clones and old templates and keeps the current template, every database
// with a session and every database that is younger than the limit (another run next to this one
// owns those). The test uses its own prefixes: the real ones belong to the tests that run next to
// this one.
func TestSweep_dropsOldLeftoversWithoutASession(t *testing.T) {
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
	inUse := clones + "in_use"
	all := []string{clones + "a", clones + "b", inUse, templates + "old", templates + "old_building", keep, "schulkern_sweeptest_other_" + unique}
	for _, name := range all {
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident(name)+" TEMPLATE template0"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = DropDatabase(context.Background(), admin, name) })
	}
	// What a test that is under way looks like: a session on its clone.
	session, err := pgx.ConnectConfig(ctx, configForDB(admin, inUse))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close(ctx)

	exists := func(name string) bool {
		t.Helper()
		var exists bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		return exists
	}

	// Young databases stay: they may belong to a run that has just created them.
	dropped, err := sweep(ctx, admin, clones, templates, keep, time.Now().Add(-SweepAge))
	if err != nil || len(dropped) != 0 {
		t.Fatalf("sweep of databases created just now: dropped %v, err %v; want none", dropped, err)
	}

	// With the limit in the future every one of them is old enough.
	old := time.Now().Add(time.Hour)
	dropped, err = sweep(ctx, admin, clones, templates, keep, old)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{clones + "a", clones + "b", templates + "old", templates + "old_building"}; !slices.Equal(dropped, want) {
		t.Fatalf("dropped %v, want %v", dropped, want)
	}
	for _, name := range all {
		if want := !slices.Contains(dropped, name); exists(name) != want {
			t.Errorf("%s exists = %v, want %v", name, !want, want)
		}
	}
	if err := session.Ping(ctx); err != nil {
		t.Fatalf("the session on the database in use was cut: %v", err)
	}
	if again, err := sweep(ctx, admin, clones, templates, keep, old); err != nil || len(again) != 0 {
		t.Fatalf("second sweep: %v, %v; want nothing left to drop", again, err)
	}

	// Once its session is gone, the clone is a leftover like the others.
	session.Close(ctx)
	Eventually(t, "the session has ended", func() bool {
		var sessions int
		if err := conn.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = $1", inUse).Scan(&sessions); err != nil {
			t.Fatal(err)
		}
		return sessions == 0
	})
	if last, err := sweep(ctx, admin, clones, templates, keep, old); err != nil || !slices.Equal(last, []string{inUse}) {
		t.Fatalf("sweep after the session ended: %v, %v; want %s", last, err, inUse)
	}
}

// A sweep waits while a clone is being made (shared lock against exclusive lock), so it cannot
// take the template away between the look and the copy.
func TestCreateClone_holdsTheTemplateLockAgainstASweep(t *testing.T) {
	admin := adminOrSkip(t)
	ctx := context.Background()
	holder, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	// What a sweep holds while it drops databases.
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		t.Fatal(err)
	}

	type clone struct {
		name string
		err  error
	}
	made := make(chan clone, 1)
	go func() {
		name, _, err := CreateClone(ctx, admin)
		made <- clone{name, err}
	}()
	Eventually(t, "CreateClone waits for the lock", func() bool {
		var waiting int
		if err := holder.QueryRow(ctx,
			"SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND objid = $1", templateLockKey&0xffffffff).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		return waiting > 0
	})
	select {
	case c := <-made:
		t.Fatalf("CreateClone returned (%q, %v) while the exclusive lock was held", c.name, c.err)
	default:
	}
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1)", templateLockKey); err != nil {
		t.Fatal(err)
	}
	c := <-made
	if c.err != nil {
		t.Fatal(c.err)
	}
	if err := DropDatabase(ctx, admin, c.name); err != nil {
		t.Fatal(err)
	}
}

// The run's ID starts the name of every clone, and Leftover finds exactly the clones of the run.
func TestLeftover_listsTheClonesOfThisRun(t *testing.T) {
	admin := adminOrSkip(t)
	ctx := context.Background()

	t.Setenv(EnvRunID, "")
	if _, err := Leftover(ctx, admin); err == nil || !strings.Contains(err.Error(), "not measured") {
		t.Fatalf("Leftover without a run ID: %v; want not measured", err)
	}

	run := uniqueName()[len(clonePrefix):][8:16] // random, so it is not the ID of the run this test is part of
	t.Setenv(EnvRunID, run)
	if names, err := Leftover(ctx, admin); err != nil || len(names) != 0 {
		t.Fatalf("Leftover before a clone exists: %v, %v", names, err)
	}
	name, _, err := CreateClone(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = DropDatabase(context.Background(), admin, name) })
	if !regexp.MustCompile("^" + clonePrefix + run + "[0-9a-f]{16}$").MatchString(name) {
		t.Fatalf("clone %q does not start with the run ID %s", name, run)
	}
	if names, err := Leftover(ctx, admin); err != nil || !slices.Equal(names, []string{name}) {
		t.Fatalf("Leftover = %v, %v; want %s", names, err, name)
	}
	if err := DropDatabase(ctx, admin, name); err != nil {
		t.Fatal(err)
	}
	if names, err := Leftover(ctx, admin); err != nil || len(names) != 0 {
		t.Fatalf("Leftover after the drop: %v, %v", names, err)
	}

	t.Setenv(EnvRunID, "not-hex!")
	func() {
		defer func() {
			if recover() == nil {
				t.Error("a run ID that is not eight hex digits must not be accepted")
			}
		}()
		uniqueName()
	}()
}

// A journey run's session template: a clone saved under the run's name, cloned by the tests with
// what was written into it, listed as the run's leftover until it is dropped. Only names of the
// session template pattern are taken, so a mistyped name never renames or drops another database.
func TestSessionTemplate_savedClonedListedAndDropped(t *testing.T) {
	admin := adminOrSkip(t)
	ctx := context.Background()
	run := uniqueName()[len(clonePrefix):][8:16]
	t.Setenv(EnvRunID, run)
	template := SessionTemplatePrefix + run + "0123456789abcdef"

	for _, bad := range []string{"", "postgres", clonePrefix + run + "0123456789abcdef", SessionTemplatePrefix + "short"} {
		if err := CheckSessionTemplate(bad); err == nil {
			t.Errorf("CheckSessionTemplate(%q) accepted it", bad)
		}
		if err := DropSessionTemplate(ctx, admin, bad); err == nil {
			t.Errorf("DropSessionTemplate(%q) accepted it", bad)
		}
	}
	if _, _, err := CreateCloneOf(ctx, admin, template); err == nil {
		t.Fatal("a clone of a session template that does not exist was made")
	}

	clone, cfg, err := CreateClone(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = DropDatabase(context.Background(), admin, clone)
		_ = DropDatabase(context.Background(), admin, template)
	})
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "CREATE TABLE signed_in (who text)"); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := SaveAsSessionTemplate(ctx, admin, clone, "postgres"); err == nil {
		t.Fatal("a clone was saved under a name that is not a session template's")
	}
	if err := SaveAsSessionTemplate(ctx, admin, clone, template); err != nil {
		t.Fatal(err)
	}
	if names, err := Leftover(ctx, admin); err != nil || !slices.Equal(names, []string{template}) {
		t.Fatalf("Leftover = %v, %v; want the session template %s", names, err, template)
	}

	name, cloneCfg, err := CreateCloneOf(ctx, admin, template)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = DropDatabase(context.Background(), admin, name) })
	conn, err = pgx.ConnectConfig(ctx, cloneCfg)
	if err != nil {
		t.Fatal(err)
	}
	var tables int
	err = conn.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE tablename = 'signed_in'").Scan(&tables)
	_ = conn.Close(ctx)
	if err != nil || tables != 1 {
		t.Fatalf("the clone of the session template has %d tables signed_in (%v); want 1", tables, err)
	}
	if err := DropDatabase(ctx, admin, name); err != nil {
		t.Fatal(err)
	}

	if err := DropSessionTemplate(ctx, admin, template); err != nil {
		t.Fatal(err)
	}
	if names, err := Leftover(ctx, admin); err != nil || len(names) != 0 {
		t.Fatalf("Leftover after the drop: %v, %v", names, err)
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
	if !rec.failed || !strings.Contains(rec.message, "TestGoroutineBaseline_failsOnALeakAndWaitsForUnwinding.func") {
		t.Fatalf("a goroutine that outlives the shutdown must fail the check and show its stack; failed = %v, message:\n%s", rec.failed, rec.message)
	}

	// Identities, not a count: a new goroutine that stays is a leak even when an old one ended
	// in the meantime, so that as many run as before.
	old := make(chan struct{})
	oldDone := make(chan struct{})
	go func() { <-old; close(oldDone) }()
	rec = &recorder{TB: t}
	check = goroutineBaseline(rec, 50*time.Millisecond)
	countBefore := runtime.NumGoroutine()
	stay := make(chan struct{})
	defer close(stay)
	go func() { <-stay }()
	close(old)
	<-oldDone
	Eventually(t, "as many goroutines run as before", func() bool { return runtime.NumGoroutine() <= countBefore })
	runIsolated(check)
	if !rec.failed {
		t.Fatal("a leaked goroutine was hidden by another one that ended")
	}
}

// Fixtures do not depend on the day they are built: the template is filled at FixtureStart, a
// Monday morning in Zurich, and its name changes with that instant.
func TestFixtureStart_isAMondayMorningInZurichAndTheTemplateIsBuiltThen(t *testing.T) {
	start := FixtureStart()
	if got := start.Format(time.RFC3339); got != "2027-01-11T08:00:00+01:00" {
		t.Fatalf("FixtureStart = %s", got)
	}
	if start.Weekday() != time.Monday || start.Location().String() != "Europe/Zurich" {
		t.Fatalf("FixtureStart is a %s in %s; want a Monday in Europe/Zurich", start.Weekday(), start.Location())
	}

	pool := NewPool(t)
	var first, last time.Time
	if err := pool.QueryRow(context.Background(), "SELECT min(applied_at), max(applied_at) FROM schema_migrations").Scan(&first, &last); err != nil {
		t.Fatal(err)
	}
	if !first.Equal(start) || !last.Equal(start) {
		t.Fatalf("the template was migrated between %s and %s; want exactly FixtureStart %s", first, last, start)
	}

	name, err := TemplateName()
	if err != nil {
		t.Fatal(err)
	}
	other, err := templateName(start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(name, templatePrefix) || len(name) != len(templatePrefix)+16 || other == name {
		t.Fatalf("template names: %q for FixtureStart, %q an hour later; want two different names", name, other)
	}
}

// The check pauses between two looks; it does not spin on a core while goroutines unwind. And it
// reports the goroutine that stays, nothing of its own: its patience is counted in pauses, not
// kept by a context with a deadline, whose timer would end on a goroutine that the last look finds.
func TestLeakedGoroutines_pausesBetweenLooksAndAddsNoGoroutine(t *testing.T) {
	before := goroutines()
	block := make(chan struct{})
	defer close(block)
	go func() { <-block }()

	const patience = 50 * time.Millisecond
	leaked, looks := leakedGoroutines(before, patience)
	if len(leaked) != 1 || !strings.Contains(leaked[0], "TestLeakedGoroutines_pausesBetweenLooksAndAddsNoGoroutine.func") {
		t.Fatalf("leaked = %d goroutines, want the one that blocks:\n\n%s", len(leaked), strings.Join(leaked, "\n\n"))
	}
	// One look at the start and one after every pause.
	if want := int(patience/pollPause) + 1; looks != want {
		t.Fatalf("looked %d times in %v; want %d (a pause of %v between two looks)", looks, patience, want, pollPause)
	}
}

// Eventually looks again after a pause until the condition holds, and fails the test when it never does.
func TestEventually(t *testing.T) {
	looks := 0
	Eventually(t, "the third look", func() bool { looks++; return looks == 3 })
	if looks != 3 {
		t.Fatalf("looked %d times, want 3", looks)
	}

	synctest.Test(t, func(t *testing.T) {
		rec := &recorder{TB: t}
		looks := 0
		runIsolated(func() { Eventually(rec, "what never happens", func() bool { looks++; return false }) })
		if !rec.failed || rec.message != "never happened: what never happens" {
			t.Fatalf("failed = %v, message %q; want a failure that names what never happened", rec.failed, rec.message)
		}
		// Ten seconds of patience, a look every pause: it did not spin.
		if most := int(10*time.Second/pollPause) + 1; looks < 2 || looks > most {
			t.Fatalf("looked %d times in ten seconds; want at most %d", looks, most)
		}
	})
}

// A derived template is filled once from the fixture template: concurrent clones of it wait for the
// one build, every clone holds what the fill wrote, a fill that fails publishes nothing, and another
// variant is another template.
func TestDerivedTemplate_isFilledOnceAndCloned(t *testing.T) {
	admin := adminOrSkip(t)
	ctx := context.Background()
	var mu sync.Mutex
	fills := 0
	d := DerivedTemplate{
		Variant: "testfx " + uniqueName(),
		Fill: func(ctx context.Context, db *pgx.ConnConfig) error {
			mu.Lock()
			fills++
			mu.Unlock()
			conn, err := pgx.ConnectConfig(ctx, db)
			if err != nil {
				return err
			}
			defer conn.Close(ctx)
			_, err = conn.Exec(ctx, `CREATE TABLE derived_marker (v text); INSERT INTO derived_marker VALUES ('filled')`)
			return err
		},
	}
	name, err := d.Name()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(name, derivedPrefix) {
		t.Fatalf("name %q lacks the prefix %q", name, derivedPrefix)
	}
	t.Cleanup(func() { _ = DropDatabase(context.Background(), admin, name) })

	clones := make([]string, 3)
	errs := make([]error, 3)
	var wg sync.WaitGroup
	for i := range clones {
		wg.Go(func() {
			var cfg *pgx.ConnConfig
			clones[i], cfg, errs[i] = d.CreateClone(ctx, admin)
			if errs[i] != nil {
				return
			}
			t.Cleanup(func() { _ = DropDatabase(context.Background(), admin, clones[i]) })
			conn, err := pgx.ConnectConfig(ctx, cfg)
			if err != nil {
				errs[i] = err
				return
			}
			defer conn.Close(ctx)
			var v string
			errs[i] = conn.QueryRow(ctx, `SELECT v FROM derived_marker`).Scan(&v)
			if errs[i] == nil && v != "filled" {
				errs[i] = fmt.Errorf("marker %q", v)
			}
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("clone %d: %v", i, err)
		}
	}
	if fills != 1 {
		t.Fatalf("the fill ran %d times, want once", fills)
	}
	if clones[0] == clones[1] || clones[1] == clones[2] || clones[0] == clones[2] {
		t.Fatalf("clones share a name: %v", clones)
	}

	failing := DerivedTemplate{Variant: d.Variant + " failing", Fill: func(context.Context, *pgx.ConnConfig) error { return fmt.Errorf("planted") }}
	other, err := failing.Name()
	if err != nil {
		t.Fatal(err)
	}
	if other == name {
		t.Fatal("two variants share one template name")
	}
	if _, err := failing.Ensure(ctx, admin); err == nil || !strings.Contains(err.Error(), "planted") {
		t.Fatalf("Ensure with a failing fill: %v, want the fill's error", err)
	}
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	databases := func(prefix string) (n int) {
		t.Helper()
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE starts_with(datname, $1)`, prefix).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if left := databases(other); left != 0 {
		t.Fatalf("a failed fill left %d databases named %s…", left, other)
	}

	// The rename fails because the name is taken meanwhile: what was built is removed too.
	taken := DerivedTemplate{Variant: d.Variant + " taken"}
	takenName, err := taken.Name()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = DropDatabase(ctx, admin, takenName) }()
	taken.Fill = func(ctx context.Context, _ *pgx.ConnConfig) error {
		_, err := conn.Exec(ctx, "CREATE DATABASE "+ident(takenName))
		return err
	}
	if _, err := taken.Ensure(ctx, admin); err == nil || !strings.Contains(err.Error(), "publishing") {
		t.Fatalf("Ensure with a taken name: %v, want the rename's error", err)
	}
	if left := databases(takenName + "_building"); left != 0 {
		t.Fatalf("a failed rename left %d databases named %s_building", left, takenName)
	}
}
