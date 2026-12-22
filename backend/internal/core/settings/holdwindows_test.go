package settings_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-GOV-024, DATA-MODEL §4: whoever puts something into a window keeps the grid and its windows as they are until the commit;
// two of them do not wait for each other, and another grid stays free.
func TestHoldWindows(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	ctx := context.Background()
	var def, other string
	if err := pool.QueryRow(ctx, `SELECT default_time_grid_id()::text`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO time_grids (name, level_id) SELECT 'Anderes Raster', level_id FROM school_levels LIMIT 1 RETURNING time_grid_id::text`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 1, 1, '08:15', '09:45', 'MODULE')`, other); err != nil {
		t.Fatal(err)
	}
	if err := in(t, pool, func(holder pgx.Tx) error {
		if err := settings.HoldWindows(ctx, holder, def); err != nil {
			return err
		}
		// Another transaction that does not wait: what it cannot lock is held.
		try := func(do func(tx pgx.Tx) error) error {
			return in(t, pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '1ms'`); err != nil {
					t.Fatal(err)
				}
				return do(tx)
			})
		}
		if err := try(func(tx pgx.Tx) error { return settings.LockWindows(ctx, tx, "") }); err == nil {
			t.Error("the windows can be changed while somebody holds them")
		}
		if err := try(func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `SELECT 1 FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, def)
			return err
		}); err == nil {
			t.Error("the grid can be removed while somebody holds it")
		}
		if err := try(func(tx pgx.Tx) error { return settings.HoldWindows(ctx, tx, def) }); err != nil {
			t.Errorf("a second holder: %v", err)
		}
		return try(func(tx pgx.Tx) error { return settings.LockWindows(ctx, tx, other) })
	}); err != nil {
		t.Errorf("the other grid: %v", err)
	}
	if err := in(t, pool, func(tx pgx.Tx) error { return settings.HoldWindows(ctx, tx, "no grid") }); err == nil {
		t.Error("held the windows of no grid")
	}
}
