package blob_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// RemoveUnused deletes a file only when no record of any table shows it: a feature names its column "…sha256" and is seen.
func TestRemoveUnused_looksAtEveryTable(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	s, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(text string) string {
		t.Helper()
		key, err := s.Put([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	free, shown, elsewhere := put("free"), put("shown"), put("elsewhere")
	exec(`CREATE TABLE one (sha256 text)`)
	exec(`CREATE TABLE "of a feature" (photo_sha256 text)`)
	exec(`INSERT INTO one VALUES ($1)`, shown)
	exec(`INSERT INTO "of a feature" VALUES ($1), (NULL)`, elsewhere)
	now := time.Date(2026, 10, 5, 10, 0, 0, 0, clock.Zurich)
	mark := func(at time.Time, keys ...string) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return blob.MarkUnused(ctx, tx, at, keys) }); err != nil {
			t.Fatal(err)
		}
	}
	mark(now, free, shown, elsewhere, free)
	mark(now)
	// A file waits some days; one that is named again loses its mark.
	if n, err := s.RemoveUnused(ctx, pool, now.Add(blob.Grace-time.Second)); err != nil || n != 0 {
		t.Fatalf("too early: %d, %v", n, err)
	}
	if n, err := s.RemoveUnused(ctx, pool, now.Add(blob.Grace)); err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	for key, want := range map[string]error{free: blob.ErrNotFound, shown: nil, elsewhere: nil} {
		if _, err := s.Get(key); err != want {
			t.Errorf("%s: %v, want %v", key, err, want)
		}
	}
	exec(`DELETE FROM one`)
	if n, err := s.RemoveUnused(ctx, pool, now.Add(2*blob.Grace)); err != nil || n != 0 {
		t.Fatalf("its old mark counts: %d, %v", n, err)
	}
	mark(now, shown)
	later := now.Add(blob.Grace)
	// Whoever writes a file with its row keeps the clean-up away until she has committed.
	held := make(chan error, 1)
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := blob.LockWrite(ctx, tx); err != nil {
			return err
		}
		go func() {
			_, err := s.RemoveUnused(ctx, pool, later)
			held <- err
		}()
		testfx.Eventually(t, "the clean-up waits", func() bool {
			var waits bool
			err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waits)
			return err == nil && waits
		})
		_, err := tx.Exec(ctx, `INSERT INTO one VALUES ($1)`, shown)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(shown); err != nil {
		t.Errorf("the file went while a record began to show it: %v", err)
	}
	mark(now, put("on a closed store"))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveUnused(ctx, pool, later); err == nil {
		t.Error("a file that cannot be deleted")
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.RemoveUnused(gone, pool, later); err == nil {
		t.Error("without a database")
	}
}

// breaker is the database going away: the query with the number at gets a cancelled context.
type breaker struct{ at, n atomic.Int32 }

func (b *breaker) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if b.n.Add(1) != b.at.Load() {
		return ctx
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return ctx
}

func (*breaker) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Whatever query of the clean-up fails, the mark stays, so the next one finishes it.
func TestRemoveUnused_isTriedAgain(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	config := pool.Config().Copy()
	b := &breaker{}
	config.ConnConfig.Tracer = b
	broken, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer broken.Close()
	s, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	key, err := s.Put([]byte("unused"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 5, 10, 0, 0, 0, clock.Zurich)
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return blob.MarkUnused(ctx, tx, now, []string{key}) }); err != nil {
		t.Fatal(err)
	}
	for at := int32(1); ; at++ {
		b.n.Store(0)
		b.at.Store(at)
		_, err := s.RemoveUnused(ctx, broken, now.Add(blob.Grace))
		if b.n.Load() < at {
			if err != nil {
				t.Fatal(err)
			}
			break
		}
		if err == nil {
			t.Fatalf("query %d fails unseen", at)
		}
	}
	if _, err := s.Get(key); err != blob.ErrNotFound {
		t.Errorf("the file is still there: %v", err)
	}
}
