package migrations_test

import (
	"context"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The categories of DATA-MODEL §5, and NONE for a table without personal data.
var retention = regexp.MustCompile(`^retention: (NONE|APPLICANT|OPERATIONAL|SAFETY|HEALTH|ACADEMIC|FINANCIAL|AUDIT_HEALTH|AUDIT_ADMIN|INCIDENT)\b`)

// DATA-MODEL §1.10: every table states its retention category (or that it holds no personal
// data) as the start of its comment. A new table without one fails here.
func TestSchema_everyTableStatesItsRetention(t *testing.T) {
	pool := testfx.NewPool(t)
	rows, err := pool.Query(context.Background(), `
		SELECT c.relname, coalesce(obj_description(c.oid, 'pg_class'), '')
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema')
		ORDER BY c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	type table struct{ name, comment string }
	tables, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (table, error) {
		var tb table
		err := row.Scan(&tb.name, &tb.comment)
		return tb, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) < 9 {
		t.Fatalf("%d tables found; the query does not see the schema", len(tables))
	}
	personal := map[string]bool{"users": true, "auth_sessions": true, "auth_email_tokens": true, "background_jobs": true}
	for _, tb := range tables {
		m := retention.FindStringSubmatch(tb.comment)
		if m == nil {
			t.Errorf("table %s: its comment %q does not start with \"retention: <CATEGORY>\" (DATA-MODEL §5, or NONE)", tb.name, tb.comment)
			continue
		}
		if personal[tb.name] && m[1] == "NONE" {
			t.Errorf("table %s holds personal data and needs a retention category", tb.name)
		}
	}
}

// DATA-MODEL §1.1: the two extensions exist from the first migration that needs them.
func TestSchema_extensions(t *testing.T) {
	pool := testfx.NewPool(t)
	for _, name := range []string{"btree_gist", "citext"} {
		var exists bool
		if err := pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = $1)`, name).Scan(&exists); err != nil || !exists {
			t.Errorf("extension %s: exists %t, %v", name, exists, err)
		}
	}
}

// 0122 moves a capacity override that slice 2D.2 stored in override_reason into the capacity columns and leaves a
// release override (told by its audit entry OFFERING_RELEASED) alone. The test puts a clone back into the state
// before 0122 (the columns dropped, the old columns holding both overrides) and runs the migration file again.
func TestMigration0122_movesCapacityOverrides(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE module_offerings DROP COLUMN capacity_override_reason, DROP COLUMN capacity_override_by, DROP COLUMN capacity_override_at`)
	var module, epoch, actor string
	if err := pool.QueryRow(ctx, `SELECT (SELECT module_id::text FROM modules LIMIT 1), (SELECT epoch_id::text FROM epochs LIMIT 1),
		(SELECT user_id::text FROM users LIMIT 1)`).Scan(&module, &epoch, &actor); err != nil {
		t.Fatal(err)
	}
	at := "2026-10-06T10:00:00Z"
	offering := func(reason string, action string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at,
				override_reason, override_by, override_at)
			VALUES ($1::uuid, $2::uuid, 'RELEASED', $4::timestamptz, $4::timestamptz, $4::timestamptz,
				NULLIF($5, ''), CASE WHEN $5 = '' THEN NULL ELSE $3::uuid END, CASE WHEN $5 = '' THEN NULL ELSE $4::timestamptz END)
			RETURNING offering_id::text`, module, epoch, actor, at, reason).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if action != "" {
			exec(`INSERT INTO admin_audit_log (at, actor_user_id, actor_roles, action, subject_kind, subject_id, related_id, reason, override)
				VALUES ($1::timestamptz, $2::uuid, 0, $3, 'STAFF', $2::uuid, $4::uuid, $5, true)`, at, actor, action, id, reason)
		}
		return id
	}
	capacity := offering("Zu viele Anmeldungen", "OFFERING_CHANGED")
	release := offering("Raum doppelt belegt", "OFFERING_RELEASED")
	none := offering("", "")

	sql, err := migrations.FS.ReadFile("0122_epochs_capacity_override.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))

	read := func(id string) (own, capReason string, capBy, ownBy bool) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT coalesce(override_reason, ''), coalesce(capacity_override_reason, ''), capacity_override_by IS NOT NULL,
			override_by IS NOT NULL FROM module_offerings WHERE offering_id = $1::uuid`, id).Scan(&own, &capReason, &capBy, &ownBy); err != nil {
			t.Fatal(err)
		}
		return
	}
	if own, c, by, ownBy := read(capacity); own != "" || c != "Zu viele Anmeldungen" || !by || ownBy {
		t.Errorf("capacity override: override_reason %q, capacity_override_reason %q, by %t, old by %t", own, c, by, ownBy)
	}
	if own, c, by, ownBy := read(release); own != "Raum doppelt belegt" || c != "" || by || !ownBy {
		t.Errorf("release override: override_reason %q, capacity_override_reason %q, by %t, old by %t", own, c, by, ownBy)
	}
	if own, c, _, _ := read(none); own != "" || c != "" {
		t.Errorf("no override: %q, %q", own, c)
	}
}

// 0125 gives the weekly windows to the default grid and keeps the constraint names the settings code sets
// immediate; a row written without a grid (the previous binary) lands on the default grid; one grid per site and
// level (NULL counts as equal) and every grid but the default names a site or a level.
func TestMigration0125_theDefaultGrid(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	var def, name string
	var grids, windows, inDefault int
	if err := pool.QueryRow(ctx, `
		SELECT time_grid_id::text, name, (SELECT count(*) FROM time_grids), (SELECT count(*) FROM time_windows),
		       (SELECT count(*) FROM time_windows WHERE grid_id = (SELECT time_grid_id FROM time_grids WHERE is_default))
		FROM time_grids WHERE is_default AND site_id IS NULL AND level_id IS NULL`).Scan(&def, &name, &grids, &windows, &inDefault); err != nil {
		t.Fatal(err)
	}
	if name != "Standardraster" || grids != 1 || windows == 0 || windows != inDefault {
		t.Errorf("the default grid %q: %d grids, %d windows, %d of them in it", name, grids, windows, inDefault)
	}
	var constraints int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conrelid = 'time_windows'::regclass AND conname IN ('time_windows_position_key', 'time_windows_no_overlap')`).Scan(&constraints); err != nil || constraints != 2 {
		t.Errorf("constraints by name: %d %v", constraints, err)
	}
	var onDefault bool
	if err := pool.QueryRow(ctx, `
		WITH w AS (INSERT INTO time_windows (weekday, position, starts_at, ends_at, kind) VALUES (1, 9, '19:00', '20:00', 'MODULE') RETURNING grid_id)
		SELECT grid_id = default_time_grid_id() FROM w`).Scan(&onDefault); err != nil || !onDefault {
		t.Errorf("a window of the previous binary: %t %v", onDefault, err)
	}
	for what, sql := range map[string]string{
		"a second grid for everyone": `INSERT INTO time_grids (name) VALUES ('Zweites Standardraster')`,
		"a grid without scope":       `INSERT INTO time_grids (name, is_default) VALUES ('Nirgends', false)`,
		"a window overlapping one":   `INSERT INTO time_windows (weekday, position, starts_at, ends_at, kind) VALUES (1, 10, '19:30', '20:30', 'MODULE')`,
	} {
		if _, err := pool.Exec(ctx, sql); err == nil {
			// The overlap check is deferred to the commit; a single statement outside a transaction commits at once.
			t.Errorf("%s was accepted", what)
		}
	}
}
