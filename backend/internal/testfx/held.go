package testfx

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Hold installs the SQL of a trigger whose function waits for the advisory lock 1, and holds that lock until release is called: whoever fires
// the trigger waits meanwhile. release may be called twice; a test defers it after the Wait of its goroutines, so a failure in between lets
// them go on and leaves no lock at a pooled connection.
func Hold(t testing.TB, pool *pgxpool.Pool, trigger string) (release func()) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		CREATE FUNCTION hold() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(1); RETURN NEW; END $$;
		CREATE TRIGGER hold `+trigger+` EXECUTE FUNCTION hold()`); err != nil {
		t.Fatal(err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	release = func() {
		if released {
			return
		}
		released = true
		defer conn.Release()
		if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock_all()`); err != nil {
			t.Error(err)
		}
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(1)`); err != nil {
		release()
		t.Fatal(err)
	}
	return release
}

// Waiting says whether n statements of the test's database wait for a lock.
func Waiting(t testing.TB, pool *pgxpool.Pool, n int) func() bool {
	return func() bool {
		var waiting int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
			t.Error(err)
		}
		return waiting == n
	}
}
