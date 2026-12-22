package seed_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// maxResetLocks is the most locks a reset may hold. A server with the settings of deploy/k8s (max_connections=30, the default 64
// max_locks_per_transaction) has room for about 4,200 in its shared lock table, for all sessions together; past it the reset fails with
// "out of shared memory", and so does whoever else needs a lock at that moment. The reset takes one lock per table and index it touches,
// so the number grows with the schema, and must not grow with the commands it sends.
const maxResetLocks = 2000

// REQ-TECH-QA-011: the reset is one transaction, which keeps every lock to its end. The longest one (the summer: five epochs with their
// plans, completions and feedbacks) stays far below the room of the demo's server. watchLocks counts them in the next reset, checkLocks
// judges it (run by TestReset_theDemoHoldsASchoolYear in the summer break).
func watchLocks(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	// A deferred trigger runs at the commit, inside the transaction of the reset, when it holds all its locks.
	for _, sql := range []string{
		`CREATE TABLE reset_locks (kind text, n integer)`,
		`CREATE FUNCTION count_reset_locks() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
			INSERT INTO reset_locks SELECT locktype, count(*) FROM pg_locks WHERE pid = pg_backend_pid() GROUP BY 1; RETURN NULL; END $$`,
		`CREATE CONSTRAINT TRIGGER reset_locks AFTER INSERT ON demo_personas DEFERRABLE INITIALLY DEFERRED
			FOR EACH ROW WHEN (NEW.persona = '` + seed.Karin.Persona + `') EXECUTE FUNCTION count_reset_locks()`,
	} {
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
}

func checkLocks(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	t.Logf("locks by kind: %s", one[string](t, pool, `SELECT string_agg(kind || ' ' || n, ', ' ORDER BY n DESC) FROM reset_locks`))
	if n := one[int](t, pool, `SELECT coalesce(sum(n), 0)::integer FROM reset_locks`); n == 0 || n > maxResetLocks {
		t.Errorf("the reset holds %d locks at its end, want 1 to %d", n, maxResetLocks)
	}
}
