package seed_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

// visitorSettings are what a visitor of the demo changes in each table of settings, in this order.
var visitorSettings = [][2]string{
	{"school_settings", `UPDATE school_settings SET name = 'Schule der Besucher', login_grade = 12, sign_in_google = true, workload_bands = '{1,2,3,4,5,6}'`},
	{"academic_years", `UPDATE academic_years SET name = name || ' neu'`},
	{"school_holidays", `UPDATE school_holidays SET name = 'Freier Tag'`},
	{"sites", `INSERT INTO sites (name) VALUES ('Neuer Standort')`},
	{"site_travel", `UPDATE site_travel SET minutes = 599`},
	{"rooms", `INSERT INTO rooms (name) VALUES ('Neues Zimmer')`},
	{"subjects", `INSERT INTO subjects (name, prefix) VALUES ('Neues Fach', 'XYZ')`},
	{"school_levels", `UPDATE school_levels SET name = 'Neue Stufe' WHERE name = 'Mittelstufe'`},
	{"level_workload_bands", `INSERT INTO level_workload_bands (level_id, position, from_ws, to_ws) SELECT level_id, 1, 5, 6 FROM school_levels WHERE name = 'Oberstufe'`},
	{"grade_labels", `INSERT INTO grade_labels (grade, label) VALUES (2, 'Neue Klasse')`},
	{"time_grids", `UPDATE time_grids SET name = 'Neues Raster' WHERE is_default`},
	{"time_windows", `UPDATE time_windows SET ends_at = ends_at - interval '5 minutes'`},
	{"grid_grade_rules", `INSERT INTO grid_grade_rules (grid_id, grade) SELECT time_grid_id, 0 FROM time_grids WHERE NOT is_default ORDER BY name LIMIT 1`},
	{"offering_types", `INSERT INTO offering_types (grid_id, label, kind, colour, position) SELECT time_grid_id, 'Eigene Art', 'GUIDED', 1, 9 FROM time_grids WHERE is_default`},
	{"coaching_grid_settings", `INSERT INTO coaching_grid_settings (grid_id, enabled, updated_at) SELECT time_grid_id, true, now() FROM time_grids WHERE is_default`},
	{"coaching_windows", `INSERT INTO coaching_windows (window_id) SELECT time_window_id FROM time_windows WHERE kind = 'MODULE' ON CONFLICT DO NOTHING`},
	{"epoch_year_settings", `INSERT INTO epoch_year_settings (academic_year_id, year_planning_from, updated_at) SELECT academic_year_id, '2000-01-01', now() FROM academic_years
		ON CONFLICT (academic_year_id) DO UPDATE SET year_planning_from = excluded.year_planning_from`},
	{"epoch_timetable_settings", `INSERT INTO epoch_timetable_settings (families) VALUES (false)`},
	{"reflection_catalogs", `INSERT INTO reflection_catalogs (version, payload, created_at) VALUES (1, '\x00', now())`},
	{"catalog_scopes", `INSERT INTO catalog_scopes (user_id, updated_at) SELECT user_id, now() FROM demo_personas LIMIT 1`},
}

// noSettings are the tables that look like settings and are none.
var noSettings = []string{
	"backup_runs", "demo_personas", "demo_seed", "outbox_cursor", "schema_migrations", // the installation's own bookkeeping
	"module_code_numbers", "module_rules", // they belong to the modules of the catalog
}

// REQ-TECH-QA-012: the reset puts back every setting of the school that a visitor changed. A new table of settings (without
// personal data, or named like one) needs a line above, so the reset cannot forget it.
func TestReset_everySettingOfAVisitorGoes(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	resetAt(t, pool, townsDay)
	ctx := context.Background()
	named := append([]string{}, noSettings...)
	before := map[string]string{}
	for _, v := range visitorSettings {
		named = append(named, v[0])
		before[v[0]] = content(t, pool, v[0])
	}
	rows, err := pool.Query(ctx, `
		SELECT c.relname::text FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace AND NOT c.relname = ANY($1::text[])
		  AND (obj_description(c.oid, 'pg_class') LIKE 'retention: NONE%' OR c.relname ~ '_(settings|types|rules|labels|bands|scopes|catalogs)$') ORDER BY 1`, named)
	if err != nil {
		t.Fatal(err)
	}
	missing, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) > 0 {
		t.Errorf("settings the test does not know (visitorSettings, and the clean-up of Reset): %v", missing)
	}
	for _, v := range visitorSettings {
		was := content(t, pool, v[0])
		if _, err := pool.Exec(ctx, v[1]); err != nil {
			t.Fatalf("%s: %v", v[0], err)
		}
		if content(t, pool, v[0]) == was {
			t.Errorf("%s: the visitor changed nothing", v[0])
		}
	}
	resetAt(t, pool, townsDay)
	for _, v := range visitorSettings {
		if got := content(t, pool, v[0]); got != before[v[0]] {
			t.Errorf("%s after the reset:\n%s\nwant\n%s", v[0], got, before[v[0]])
		}
	}
}

// content is what a table says: its rows without the IDs and without the counter of the saves.
func content(t *testing.T, pool *pgxpool.Pool, table string) string {
	t.Helper()
	return scalar[string](t, pool, `SELECT coalesce(string_agg(x.r, E'\n' ORDER BY x.r), '') FROM (
		SELECT regexp_replace((to_jsonb(t) - 'version')::text, '"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f-]{22}"', '"ID"', 'g') AS r FROM `+pgx.Identifier{table}.Sanitize()+` t) x`)
}
