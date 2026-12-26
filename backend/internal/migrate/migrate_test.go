package migrate_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

var appliedAt = time.Date(2026, 8, 17, 8, 0, 0, 0, time.UTC)

const base = `CREATE TABLE schema_migrations (
    version integer PRIMARY KEY, name text NOT NULL, checksum text NOT NULL, applied_at timestamptz NOT NULL);
CREATE TABLE things (id integer PRIMARY KEY, label text);`

func files(m map[string]string) fstest.MapFS {
	fs := fstest.MapFS{}
	for name, sql := range m {
		fs[name] = &fstest.MapFile{Data: []byte(sql)}
	}
	return fs
}

func load(t *testing.T, fs fstest.MapFS) []migrate.Migration {
	t.Helper()
	migs, err := migrate.Load(fs)
	if err != nil {
		t.Fatal(err)
	}
	return migs
}

func apply(t *testing.T, pool *pgxpool.Pool, fs fstest.MapFS) (int, error) {
	t.Helper()
	conn, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	return migrate.Apply(context.Background(), conn.Conn(), fs, appliedAt)
}

func TestApply_runsInOrderOnceAndRecords(t *testing.T) {
	pool := testfx.NewEmpty(t)
	ctx := context.Background()
	fs := files(map[string]string{
		"0001_infra_base.sql":  base,
		"0002_test_second.sql": "INSERT INTO things VALUES (1, 'from 0002');",
	})

	if pending, err := migrate.Pending(ctx, pool, load(t, fs)); err != nil || pending != 2 {
		t.Fatalf("pending before = %d, %v; want 2", pending, err)
	}
	if n, err := apply(t, pool, fs); err != nil || n != 2 {
		t.Fatalf("first run applied %d, %v; want 2", n, err)
	}
	if n, err := apply(t, pool, fs); err != nil || n != 0 {
		t.Fatalf("second run applied %d, %v; want 0", n, err)
	}
	if pending, err := migrate.Pending(ctx, pool, load(t, fs)); err != nil || pending != 0 {
		t.Fatalf("pending after = %d, %v; want 0", pending, err)
	}

	var names string
	var at time.Time
	if err := pool.QueryRow(ctx,
		"SELECT string_agg(name, ',' ORDER BY version), min(applied_at) FROM schema_migrations").Scan(&names, &at); err != nil {
		t.Fatal(err)
	}
	if names != "0001_infra_base,0002_test_second" || !at.Equal(appliedAt) {
		t.Fatalf("recorded %q at %v", names, at)
	}
}

// A file with a lower number than one already applied (0029 after 0030, two slices built at once)
// is applied on the next start: the runner applies every file it has not recorded.
func TestApply_appliesALowerFileThatArrivesLater(t *testing.T) {
	pool := testfx.NewEmpty(t)
	first := files(map[string]string{
		"0001_infra_base.sql": base,
		"0030_test_later.sql": "INSERT INTO things VALUES (30, 'from 0030');",
	})
	if n, err := apply(t, pool, first); err != nil || n != 2 {
		t.Fatalf("first run applied %d, %v; want 2", n, err)
	}
	both := files(map[string]string{
		"0001_infra_base.sql":   base,
		"0029_test_between.sql": "INSERT INTO things VALUES (29, 'from 0029');",
		"0030_test_later.sql":   "INSERT INTO things VALUES (30, 'from 0030');",
	})
	if n, err := apply(t, pool, both); err != nil || n != 1 {
		t.Fatalf("second run applied %d, %v; want 1", n, err)
	}
	var labels string
	if err := pool.QueryRow(context.Background(), "SELECT string_agg(label, ',' ORDER BY id) FROM things").Scan(&labels); err != nil {
		t.Fatal(err)
	}
	if labels != "from 0029,from 0030" {
		t.Fatalf("things: %q", labels)
	}
}

func TestApply_refusesAChangedFile(t *testing.T) {
	pool := testfx.NewEmpty(t)
	if _, err := apply(t, pool, files(map[string]string{"0001_infra_base.sql": base})); err != nil {
		t.Fatal(err)
	}
	changed := files(map[string]string{"0001_infra_base.sql": base + "\n-- edited later"})

	if _, err := apply(t, pool, changed); !errors.Is(err, migrate.ErrChanged) {
		t.Fatalf("Apply: %v; want ErrChanged", err)
	}
	if _, err := migrate.Pending(context.Background(), pool, load(t, changed)); !errors.Is(err, migrate.ErrChanged) {
		t.Fatalf("Pending: %v; want ErrChanged", err)
	}
}

func TestApply_failedFileLeavesNothingBehind(t *testing.T) {
	pool := testfx.NewEmpty(t)
	fs := files(map[string]string{
		"0001_infra_base.sql": base,
		"0002_test_bad.sql":   "INSERT INTO things VALUES (1, 'kept?'); INSERT INTO missing VALUES (1);",
	})
	n, err := apply(t, pool, fs)
	if err == nil || n != 1 {
		t.Fatalf("applied %d, err %v; want 1 and an error", n, err)
	}
	var rows, recorded int
	if err := pool.QueryRow(context.Background(),
		"SELECT (SELECT count(*) FROM things), (SELECT count(*) FROM schema_migrations)").Scan(&rows, &recorded); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || recorded != 1 {
		t.Fatalf("things = %d, recorded = %d; the failed file must roll back completely", rows, recorded)
	}
}

func TestApply_noTransactionMarker(t *testing.T) {
	pool := testfx.NewEmpty(t)
	fs := files(map[string]string{
		"0001_infra_base.sql": base,
		// CREATE INDEX CONCURRENTLY fails inside a transaction, so this proves the file ran outside one.
		"0002_test_index.sql": migrate.NoTransactionMarker + "\n-- large index\nCREATE INDEX CONCURRENTLY IF NOT EXISTS things_label_idx ON things (label);\n",
	})
	if n, err := apply(t, pool, fs); err != nil || n != 2 {
		t.Fatalf("applied %d, %v; want 2", n, err)
	}
	var valid bool
	if err := pool.QueryRow(context.Background(),
		"SELECT indisvalid FROM pg_index WHERE indexrelid = 'things_label_idx'::regclass").Scan(&valid); err != nil || !valid {
		t.Fatalf("index valid = %v, %v", valid, err)
	}
}

// A no-transaction file is two steps (statement, then its row). Both ways a crash can leave it
// behind are recoverable: the statement ran but was not recorded, or it left an invalid index.
func TestApply_noTransactionFileRecoversAfterACrash(t *testing.T) {
	ctx := context.Background()
	index := "CREATE INDEX CONCURRENTLY IF NOT EXISTS things_label_idx ON things (label);"
	fs := files(map[string]string{
		"0001_infra_base.sql": base,
		"0002_test_index.sql": migrate.NoTransactionMarker + "\n" + index + "\n",
	})

	t.Run("statement ran, row missing", func(t *testing.T) {
		pool := testfx.NewEmpty(t)
		if n, err := apply(t, pool, files(map[string]string{"0001_infra_base.sql": base})); err != nil || n != 1 {
			t.Fatalf("base: %d, %v", n, err)
		}
		if _, err := pool.Exec(ctx, index); err != nil {
			t.Fatal(err)
		}
		if n, err := apply(t, pool, fs); err != nil || n != 1 {
			t.Fatalf("second start: applied %d, %v; want 1", n, err)
		}
	})

	t.Run("invalid index left behind", func(t *testing.T) {
		pool := testfx.NewEmpty(t)
		if n, err := apply(t, pool, files(map[string]string{"0001_infra_base.sql": base})); err != nil || n != 1 {
			t.Fatalf("base: %d, %v", n, err)
		}
		// What an interrupted CREATE INDEX CONCURRENTLY leaves: the index exists and is not valid.
		if _, err := pool.Exec(ctx, "CREATE INDEX things_label_idx ON things (label)"); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "UPDATE pg_index SET indisvalid = false WHERE indexrelid = 'things_label_idx'::regclass"); err != nil {
			t.Fatal(err)
		}
		n, err := apply(t, pool, fs)
		if err == nil || n != 0 || !strings.Contains(err.Error(), "things_label_idx is invalid") {
			t.Fatalf("applied %d, %v; want a refusal that names the invalid index", n, err)
		}
		var recorded int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations WHERE version = 2").Scan(&recorded); err != nil || recorded != 0 {
			t.Fatalf("recorded = %d, %v; the file must not be recorded", recorded, err)
		}
		// The documented recovery: drop the index, start again.
		if _, err := pool.Exec(ctx, "DROP INDEX things_label_idx"); err != nil {
			t.Fatal(err)
		}
		if n, err := apply(t, pool, fs); err != nil || n != 1 {
			t.Fatalf("after the recovery: applied %d, %v; want 1", n, err)
		}
	})
}

func TestApply_acceptsADatabaseAheadOfTheBinary(t *testing.T) {
	pool := testfx.NewEmpty(t)
	newer := files(map[string]string{
		"0001_infra_base.sql": base,
		"0002_test_next.sql":  "ALTER TABLE things ADD COLUMN added_later text;",
	})
	if _, err := apply(t, pool, newer); err != nil {
		t.Fatal(err)
	}
	previous := files(map[string]string{"0001_infra_base.sql": base})
	if n, err := apply(t, pool, previous); err != nil || n != 0 {
		t.Fatalf("previous binary: applied %d, %v; want 0 and no error", n, err)
	}
	if pending, err := migrate.Pending(context.Background(), pool, load(t, previous)); err != nil || pending != 0 {
		t.Fatalf("previous binary: pending %d, %v", pending, err)
	}
}

// Two instances starting together: the advisory lock makes one wait, and each file runs once.
func TestApply_concurrentRunnersApplyEachFileOnce(t *testing.T) {
	pool := testfx.NewEmpty(t)
	fs := files(map[string]string{
		"0001_infra_base.sql":  base,
		"0002_test_second.sql": "INSERT INTO things VALUES (1, 'once');",
	})
	const runners = 4
	counts := make([]int, runners)
	errs := make([]error, runners)
	var wg sync.WaitGroup
	for i := range runners {
		wg.Go(func() { counts[i], errs[i] = apply(t, pool, fs) })
	}
	wg.Wait()
	total := 0
	for i := range runners {
		if errs[i] != nil {
			t.Fatalf("runner %d: %v", i, errs[i])
		}
		total += counts[i]
	}
	if total != 2 {
		t.Fatalf("runners applied %d files in total; want 2", total)
	}
}

func TestLoad_rejectsBadFiles(t *testing.T) {
	cases := map[string]fstest.MapFS{
		"is not named": files(map[string]string{"1_base.sql": "SELECT 1;"}),
		"is used by":   files(map[string]string{"0001_a_one.sql": "SELECT 1;", "0001_b_two.sql": "SELECT 1;"}),
		"exactly one statement": files(map[string]string{
			"0001_a_one.sql": migrate.NoTransactionMarker + "\nSELECT 1; SELECT 2;"}),
		"IF NOT EXISTS": files(map[string]string{
			"0001_a_one.sql": migrate.NoTransactionMarker + "\n-- IF NOT EXISTS only in a comment\nCREATE INDEX CONCURRENTLY a_idx ON a (b);"}),
	}
	for want, fs := range cases {
		if _, err := migrate.Load(fs); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Load: %v; want an error containing %q", err, want)
		}
	}
}

// The release build packs the files: what has run is not read again, and what runs must have the checksum that stands in the list.
func TestPacked(t *testing.T) {
	pool := testfx.NewEmpty(t)
	if _, err := apply(t, pool, files(map[string]string{"0001_infra_base.sql": base})); err != nil {
		t.Fatal(err)
	}
	second := "INSERT INTO things VALUES (1, 'once');\n"
	pack := func(texts ...string) string {
		var out bytes.Buffer
		zw := gzip.NewWriter(&out)
		_, _ = zw.Write([]byte(strings.Join(texts, "")))
		_ = zw.Close()
		return out.String()
	}
	line := func(text, name string) string {
		return fmt.Sprintf("%x %d %s\n", sha256.Sum256([]byte(text)), len(text), name)
	}
	list := line(base, "0001_infra_base.sql")
	// Everything has run: the packed texts are not looked at.
	if n, err := apply(t, pool, files(map[string]string{migrate.List: list, migrate.Packed: "damaged"})); err != nil || n != 0 {
		t.Fatalf("nothing to do: applied %d, %v", n, err)
	}
	list += line(second, "0002_test_second.sql")
	for want, bad := range map[string]map[string]string{
		"unpacking all":         {migrate.List: list, migrate.Packed: "damaged"},
		"unpacking 0002_test":   {migrate.List: list, migrate.Packed: pack(base, second[:5])},
		"0002_test_second: its": {migrate.List: list, migrate.Packed: pack(base, strings.Replace(second, "once", "else", 1))},
		"opening":               {migrate.List: list},
		"a line that is none":   {migrate.List: "nothing\n"},
	} {
		if n, err := apply(t, pool, files(bad)); err == nil || n != 0 || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: applied %d, %v", want, n, err)
		}
	}
	if n, err := apply(t, pool, files(map[string]string{migrate.List: list, migrate.Packed: pack(base, second)})); err != nil || n != 1 {
		t.Fatalf("applied %d, %v; want the second alone", n, err)
	}
	if got, err := migrate.Pending(context.Background(), pool, load(t, files(map[string]string{"0001_infra_base.sql": base, "0002_test_second.sql": second}))); err != nil || got != 0 {
		t.Errorf("a build that is not packed finds other checksums: %d, %v", got, err)
	}
}

func TestChecksum_ignoresLineEndingsButNotContent(t *testing.T) {
	lf, _ := migrate.Checksum(files(map[string]string{"0001_a_one.sql": "SELECT 1;\nSELECT 2;\n"}))
	crlf, _ := migrate.Checksum(files(map[string]string{"0001_a_one.sql": "SELECT 1;\r\nSELECT 2;\r\n"}))
	other, _ := migrate.Checksum(files(map[string]string{"0001_a_one.sql": "SELECT 1;\nSELECT 3;\n"}))
	if lf == "" || lf != crlf || lf == other {
		t.Fatalf("lf %q, crlf %q, other %q", lf, crlf, other)
	}
}

// The shipped migrations: they load, apply to an empty database, and hold the tables of slice K1.
func TestShippedMigrations_applyToAnEmptyDatabase(t *testing.T) {
	pool := testfx.NewEmpty(t)
	conn, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := migrate.Apply(context.Background(), conn.Conn(), migrations.FS, appliedAt); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"schema_migrations", "domain_events", "outbox_cursor", "background_jobs", "processed_commands"} {
		var exists bool
		if err := pool.QueryRow(context.Background(), "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil || !exists {
			t.Errorf("table %s: exists = %v, err = %v", table, exists, err)
		}
	}
	var cursorRows int
	var lastSeq int64
	if err := pool.QueryRow(context.Background(), "SELECT count(*), max(last_seq) FROM outbox_cursor").Scan(&cursorRows, &lastSeq); err != nil {
		t.Fatal(err)
	}
	if cursorRows != 1 || lastSeq != 0 {
		t.Fatalf("outbox_cursor: %d rows, last_seq %d; want one row at 0", cursorRows, lastSeq)
	}
	if _, err := pool.Exec(context.Background(), "INSERT INTO outbox_cursor (id, last_seq) VALUES (false, 0)"); err == nil {
		t.Fatal("a second outbox_cursor row was accepted")
	}
}
