package sealed_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var (
	v1 = "v1:" + strings.Repeat("1a", 32)
	v2 = "v2:" + strings.Repeat("2b", 32)
	v3 = "v3:" + strings.Repeat("3c", 32)
)

func keys(t *testing.T, spec ...string) *crypto.Keys {
	t.Helper()
	k, err := crypto.ParseKeys(strings.Join(spec, ","))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

var column = sealed.Column{Table: "notes", ID: "note_id", Column: "text_sealed", Field: "text", Health: true}

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	ids  []string
}

// newSite has a table with n sealed notes, more than one batch when n is large, and one empty.
func newSite(t *testing.T, n int) *site {
	t.Helper()
	s := &site{t: t, pool: testfx.NewPool(t)}
	s.exec(`CREATE TABLE notes (note_id uuid PRIMARY KEY DEFAULT uuidv7(), text_sealed bytea, saved integer NOT NULL DEFAULT 0)`)
	s.exec(`INSERT INTO notes DEFAULT VALUES`)
	old := keys(t, v1)
	for i := range n {
		var id string
		if err := s.pool.QueryRow(context.Background(), `INSERT INTO notes DEFAULT VALUES RETURNING note_id::text`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		s.put(old, id, fmt.Sprintf("text %d", i))
		s.ids = append(s.ids, id)
	}
	return s
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) put(k *crypto.Keys, id, text string) {
	x, err := k.Seal([]byte(text), crypto.AAD(id, "text"))
	if err != nil {
		s.t.Error(err)
		return
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE notes SET text_sealed = $2, saved = saved + 1 WHERE note_id = $1::uuid`, id, x); err != nil {
		s.t.Error(err)
	}
}

// text opens a note with k.
func (s *site) text(k *crypto.Keys, id string) string {
	var x []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT text_sealed FROM notes WHERE note_id = $1::uuid`, id).Scan(&x); err != nil {
		s.t.Error(err)
		return ""
	}
	plain, err := k.Open(x, crypto.AAD(id, "text"))
	if err != nil {
		s.t.Errorf("a note does not open: %v", err)
	}
	return string(plain)
}

func (s *site) rotate(ctx context.Context, k *crypto.Keys) (sealed.Result, error) {
	out, err := sealed.Rotate(ctx, s.pool, k, testfx.FixtureStart(), []sealed.Column{column})
	if len(out) != 1 {
		s.t.Fatalf("results: %+v", out)
	}
	return out[0], err
}

func (s *site) want(got sealed.Result, rotated, current, unreadable int) {
	s.t.Helper()
	if got.Rotated != rotated || got.Current != current || got.Unreadable != unreadable {
		s.t.Errorf("the run: %d rotated, %d current, %d unreadable, want %d, %d, %d", got.Rotated, got.Current, got.Unreadable, rotated, current, unreadable)
	}
}

// Every value of more than one batch is sealed with the newest key and still belongs to its row; the second run changes no byte; the old key can go. The
// access log has one entry per run that changed something.
func TestRotate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSite(t, 250)
	both := keys(t, v2, v1)
	first, err := s.rotate(ctx, both)
	if err != nil {
		t.Fatal(err)
	}
	s.want(first, 250, 0, 0)
	only := keys(t, v2)
	for i, id := range s.ids {
		if got := s.text(only, id); got != fmt.Sprintf("text %d", i) {
			t.Fatalf("note %d: %q", i, got)
		}
	}
	content := func() (x string) {
		if err := s.pool.QueryRow(ctx, `SELECT md5(string_agg(encode(text_sealed, 'hex'), ',' ORDER BY note_id)) || ' ' || sum(saved) FROM notes`).Scan(&x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	before := content()
	second, err := s.rotate(ctx, both)
	if err != nil {
		t.Fatal(err)
	}
	s.want(second, 0, 250, 0)
	if content() != before {
		t.Error("the second run changed a value")
	}
	var entries string
	if err := s.pool.QueryRow(ctx, `SELECT string_agg(action || ' ' || actor_role || ' ' || fields::text || ' ' || purpose, ', ') FROM audit.entries`).Scan(&entries); err != nil ||
		entries != "UPDATE SYSTEM {text} KEY_ROTATION" {
		t.Errorf("the entries: %q, %v", entries, err)
	}
	if c, err := accesslog.Verify(ctx, s.pool); err != nil || !c.Valid() {
		t.Errorf("the chain: %+v, %v", c, err)
	}
}

// A value that no key opens, one copied from another row and one that is damaged are left as they are and counted; the others are done.
func TestRotate_unreadable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSite(t, 6)
	s.put(keys(t, v3), s.ids[0], "a lost key")
	s.exec(`UPDATE notes SET text_sealed = (SELECT text_sealed FROM notes WHERE note_id = $2::uuid) WHERE note_id = $1::uuid`, s.ids[1], s.ids[2])
	s.exec(`UPDATE notes SET text_sealed = '\x00' WHERE note_id = $1::uuid`, s.ids[3])
	got, err := s.rotate(ctx, keys(t, v2, v1))
	if err != nil {
		t.Fatal(err)
	}
	s.want(got, 3, 0, 3)
	if text := s.text(keys(t, v3), s.ids[0]); text != "a lost key" {
		t.Errorf("the value of the lost key: %q", text)
	}
	// The key is back: the next run finishes.
	s.exec(`DELETE FROM notes WHERE note_id = ANY($1::uuid[])`, []string{s.ids[1], s.ids[3]})
	if got, err = s.rotate(ctx, keys(t, v2, v1, v3)); err != nil {
		t.Fatal(err)
	}
	s.want(got, 1, 3, 0)

	for name, k := range map[string]*crypto.Keys{"no keys": nil, "the zero keys": {}} {
		if _, err := sealed.Rotate(ctx, s.pool, k, testfx.FixtureStart(), nil); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// stop ends the run at its nth statement, as a killed process does.
type stop struct{ n, calls atomic.Int64 }

func (f *stop) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if f.calls.Add(1) != f.n.Load() {
		return ctx
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	return gone
}

func (*stop) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// A run that ends at any statement says so and leaves every value readable; the next one goes on where it stopped.
func TestRotate_goesOnAfterACrash(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSite(t, 8)
	crash := &stop{}
	cfg := s.pool.Config().Copy()
	cfg.ConnConfig.Tracer = crash
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	both, done := keys(t, v2, v1), 0
	for n := int64(1); ; n++ {
		crash.n.Store(n)
		crash.calls.Store(0)
		out, err := sealed.Rotate(ctx, pool, both, testfx.FixtureStart(), []sealed.Column{column})
		done += out[0].Rotated
		if crash.calls.Load() < n {
			if err != nil {
				t.Fatal(err)
			}
			break
		}
		if err == nil || !strings.Contains(err.Error(), "notes.text_sealed") || !errors.Is(err, context.Canceled) {
			t.Fatalf("stopped at statement %d: %v", n, err)
		}
		for i, id := range s.ids {
			if got := s.text(both, id); got != fmt.Sprintf("text %d", i) {
				t.Fatalf("after a stop at statement %d note %d reads %q", n, i, got)
			}
		}
	}
	if done != 8 {
		t.Errorf("%d values rotated in all runs together, want each once", done)
	}
}

// People save and read while two runs rotate: every read opens, no save is lost or overwritten with an older text, and in the end one key is left.
func TestRotate_whilePeopleSave(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSite(t, 60)
	both := keys(t, v2, v1)
	last := make([]string, len(s.ids))
	var people, runs sync.WaitGroup
	for w := range 4 {
		people.Go(func() {
			// Each person has her own rows, so the last text of a row is known.
			for round := range 5 {
				for i := w; i < len(s.ids); i += 4 {
					text := fmt.Sprintf("saved %d by %d", round, w)
					s.put(both, s.ids[i], text)
					last[i] = text
					if got := s.text(both, s.ids[i]); got != text {
						t.Errorf("read after the save: %q, want %q", got, text)
					}
				}
			}
		})
	}
	for range 2 {
		runs.Go(func() {
			if _, err := sealed.Rotate(ctx, s.pool, both, testfx.FixtureStart(), []sealed.Column{column}); err != nil {
				t.Error(err)
			}
		})
	}
	people.Wait()
	runs.Wait()
	if _, err := s.rotate(ctx, both); err != nil {
		t.Fatal(err)
	}
	only := keys(t, v2)
	for i, id := range s.ids {
		if got := s.text(only, id); got != last[i] {
			t.Errorf("note %d: %q, want %q", i, got, last[i])
		}
	}
}

// swap saves another value between the read and the write of the run, once.
type swap struct {
	sealed.DB
	do func()
}

func (d *swap) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	row := d.DB.QueryRow(ctx, sql, args...)
	if d.do == nil || !strings.HasPrefix(sql, `SELECT "text_sealed" FROM`) {
		return row
	}
	do := d.do
	d.do = nil
	return after{row, do}
}

type after struct {
	pgx.Row
	do func()
}

func (r after) Scan(dest ...any) error {
	err := r.Row.Scan(dest...)
	r.do()
	return err
}

// Somebody saves exactly between the run's read and its write, still with the old key: her text stays and is rotated.
func TestRotate_aSaveInBetween(t *testing.T) {
	t.Parallel()
	s := newSite(t, 1)
	db := &swap{DB: s.pool, do: func() { s.put(keys(t, v1), s.ids[0], "saved meanwhile") }}
	out, err := sealed.Rotate(context.Background(), db, keys(t, v2, v1), testfx.FixtureStart(), []sealed.Column{column})
	if err != nil {
		t.Fatal(err)
	}
	s.want(out[0], 1, 0, 0)
	if got := s.text(keys(t, v2), s.ids[0]); got != "saved meanwhile" {
		t.Errorf("the save was overwritten: %q", got)
	}
}

// An instance that still seals with the old key writes behind the run: the run says so, because the old key must stay.
func TestRotate_aLateSaveWithTheOldKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSite(t, 2)
	db := &swap{DB: s.pool}
	db.do = func() { db.do = func() { s.put(keys(t, v1), s.ids[0], "behind the run") } }
	both := keys(t, v2, v1)
	out, err := sealed.Rotate(ctx, db, both, testfx.FixtureStart(), []sealed.Column{column})
	if err != nil {
		t.Fatal(err)
	}
	s.want(out[0], 2, 0, 0)
	if out[0].Late != 1 {
		t.Errorf("%d late values, want 1", out[0].Late)
	}
	again, err := s.rotate(ctx, both)
	if err != nil {
		t.Fatal(err)
	}
	if s.want(again, 1, 1, 0); again.Late != 0 {
		t.Errorf("%d late values after the next run", again.Late)
	}
}

// Where a row holds the name of its field, several values share an ID: each is sealed for its own field, also over the end of a batch.
func TestRotate_theFieldStandsInTheRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSite(t, 0)
	s.exec(`CREATE TABLE files (run_id uuid NOT NULL, kind text NOT NULL, file_sealed bytea, UNIQUE (run_id, kind))`)
	old, both, only := keys(t, v1), keys(t, v2, v1), keys(t, v2)
	const run = "00000000-0000-7000-8000-0000000000f1"
	for i := range 250 {
		kind := fmt.Sprintf("kind_%d", i)
		x, err := old.Seal([]byte(kind), crypto.AAD(run, kind))
		if err != nil {
			t.Fatal(err)
		}
		s.exec(`INSERT INTO files VALUES ($1::uuid, $2, $3)`, run, kind, x)
	}
	out, err := sealed.Rotate(ctx, s.pool, both, testfx.FixtureStart(), []sealed.Column{{Table: "files", ID: "run_id", Column: "file_sealed", FieldColumn: "kind"}})
	if err != nil {
		t.Fatal(err)
	}
	s.want(out[0], 250, 0, 0)
	rows, err := s.pool.Query(ctx, `SELECT kind, file_sealed FROM files`)
	if err != nil {
		t.Fatal(err)
	}
	var kind string
	var x []byte
	if _, err := pgx.ForEachRow(rows, []any{&kind, &x}, func() error {
		plain, err := only.Open(x, crypto.AAD(run, kind))
		if err != nil || string(plain) != kind {
			t.Errorf("%s: %q, %v", kind, plain, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
