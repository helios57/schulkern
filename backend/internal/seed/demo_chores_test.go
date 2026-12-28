package seed_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// REQ-TECH-QA-012, REQ-CUST-OPS-040 (issue 520): the demo has a level with chores for the epoch and one with chores of the day; the rest keep the defaults.
func TestWriteDemoChores(t *testing.T) {
	t.Parallel()
	pool, ctx := demoPool(t), context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if err := seed.WriteDemoChores(ctx, conn.Conn(), townsDay); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ what, sql string }{
		{"two levels", `SELECT count(*) = 2 AND bool_and(by_level AND NOT parents) FROM chore_rules`},
		{"chores of both", `SELECT count(DISTINCT level_id) = 2 AND count(*) FILTER (WHERE stands_in) > 0 AND count(*) FILTER (WHERE extra) > 0 FROM chores`},
		{"chores of the epoch", `SELECT count(*) > 5 FROM chore_assignments WHERE term_id IS NOT NULL AND chore_id IS NOT NULL`},
		{"somebody without a chore", `SELECT count(*) > 0 FROM chore_assignments WHERE term_id IS NOT NULL AND chore_id IS NULL`},
		{"chores of five days", `SELECT count(DISTINCT day) = 5 FROM chore_assignments`},
		{"no more than the seats", `SELECT bool_and(n <= seats) FROM (SELECT count(*) AS n, seats FROM chore_assignments JOIN chores USING (chore_id) WHERE day IS NOT NULL GROUP BY chore_id, day, seats) x`},
		{"a skipped one in every place", `SELECT count(*) > 0 AND count(*) = (SELECT count(DISTINCT site_id) FROM chores JOIN chore_assignments USING (chore_id) WHERE day IS NOT NULL) FROM chore_assignments WHERE skipped`},
	} {
		var ok bool
		if err := pool.QueryRow(ctx, c.sql).Scan(&ok); err != nil || !ok {
			t.Errorf("%s: %v %v", c.what, ok, err)
		}
	}
}
