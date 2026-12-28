package testfx

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Cutter cancels the nth statement of a call on a real connection, as a database that goes away in the middle does.
type Cutter struct{ n, seen atomic.Int64 }

// TraceQueryStart implements pgx.QueryTracer.
func (c *Cutter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if n := c.n.Load(); n > 0 && c.seen.Add(1) == n {
		cut, cancel := context.WithCancel(ctx)
		cancel()
		return cut
	}
	return ctx
}

// TraceQueryEnd implements pgx.QueryTracer.
func (*Cutter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Faulty is a second pool on the database of pool whose statements the cutter can fail.
func Faulty(t testing.TB, pool *pgxpool.Pool) (*pgxpool.Pool, *Cutter) {
	t.Helper()
	c := &Cutter{}
	cfg := pool.Config()
	cfg.ConnConfig.Tracer = c
	second, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(second.Close)
	return second, c
}

// At runs do with its nth statement failing, for what answers with the error itself, as a job does.
func (c *Cutter) At(n int64, do func() error) error {
	defer c.n.Store(0)
	c.seen.Store(0)
	c.n.Store(n)
	return do()
}

// EveryStatement runs do with its 1st, 2nd, … statement failing until it runs through: every failure answers INTERNAL, and nothing is half
// stored (state, a query of one text on the healthy pool, stays the same).
func (c *Cutter) EveryStatement(t testing.TB, pool *pgxpool.Pool, what, state string, do func() error) {
	t.Helper()
	read := func() (s string) {
		if err := pool.QueryRow(context.Background(), state).Scan(&s); err != nil {
			t.Fatalf("%s: %v", state, err)
		}
		return s
	}
	before := read()
	defer c.n.Store(0)
	for n := int64(1); n < 200; n++ {
		c.seen.Store(0)
		c.n.Store(n)
		err := do()
		if c.seen.Load() < n {
			if err != nil {
				t.Errorf("%s: %v without a failed statement", what, err)
			}
			return
		}
		if status.Code(err) != codes.Internal {
			t.Fatalf("%s: statement %d failed and the answer is %v", what, n, err)
		}
		if after := read(); after != before {
			t.Fatalf("%s: statement %d failed and left %s, before %s", what, n, after, before)
		}
	}
	t.Fatalf("%s: too many statements", what)
}
