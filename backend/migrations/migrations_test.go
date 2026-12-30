package migrations_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The categories of DATA-MODEL §5, and NONE for a table without personal data.
var retention = regexp.MustCompile(`^retention: (NONE|APPLICANT|OPERATIONAL|SAFETY|HEALTH|ACADEMIC|FINANCIAL|AUDIT_HEALTH|AUDIT_ADMIN|LOGINS|AUDIT_LOGINS|WEEK_PLANS|INCIDENT|VISIT|EVACUATION)\b`)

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
	exec(`ALTER TABLE module_offerings DROP COLUMN capacity_override_reason`)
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

// 0138 copies the school's workload bands to every level and adds the individual target to the plans; a plan inserted without
// the new columns (the previous binary) takes the defaults, and the school's own column stays for it. The test puts a clone
// back into the state before 0138 and runs the migration file again.
func TestMigration0138_levelBands(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE epoch_plans DROP COLUMN target_individual, DROP COLUMN target_level_id`)
	exec(`DROP TABLE level_workload_bands`)
	exec(`ALTER TABLE school_settings ADD COLUMN workload_bands numeric(3,1)[] NOT NULL DEFAULT '{15,18,22,24,28,28}'`)
	sql, err := migrations.FS.ReadFile("0138_epochs_level_bands.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))

	var levels, rows, own int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM school_levels), (SELECT count(*) FROM level_workload_bands),
		(SELECT count(*) FROM level_workload_bands WHERE position = 1 AND from_ws = 15 AND to_ws = 18)`).Scan(&levels, &rows, &own); err != nil {
		t.Fatal(err)
	}
	if levels == 0 || rows != 3*levels || own != levels {
		t.Errorf("%d levels, %d band rows, %d with the school's band 1", levels, rows, own)
	}
	// The previous binary inserts a plan without the new columns.
	var individual bool
	var level *string
	if err := pool.QueryRow(ctx, `
		INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
		VALUES ((SELECT student_id FROM students LIMIT 1), (SELECT epoch_id FROM epochs LIMIT 1), 16, 18, now(), now())
		RETURNING target_individual, target_level_id::text`).Scan(&individual, &level); err != nil || individual || level != nil {
		t.Errorf("a plan of the previous binary: %t %v %v", individual, level, err)
	}
	// A range that is not above 0 or whose from is above its to, and a fourth position, are refused.
	for _, v := range []string{"(0, 5, 1)", "(10, 5, 1)", "(10, 12, 4)"} {
		if _, err := pool.Exec(ctx, `INSERT INTO level_workload_bands (level_id, from_ws, to_ws, position)
			SELECT level_id, `+v[1:len(v)-1]+` FROM school_levels LIMIT 1 ON CONFLICT DO NOTHING`); err == nil {
			t.Errorf("%s is accepted", v)
		}
	}
}

// 0411 puts the midday around the noon that a school has already moved, never beside it.
func TestMigration0411_theMiddayHoldsNoon(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	sql, err := migrations.FS.ReadFile("0411_core_midday.sql")
	if err != nil {
		t.Fatal(err)
	}
	for noon, want := range map[string]string{"12:00": "12:00-13:30", "11:35": "11:35-13:30", "14:00": "12:00-14:00"} {
		for _, step := range []string{`ALTER TABLE school_settings DROP COLUMN midday_from, DROP COLUMN midday_until`, `UPDATE school_settings SET noon = '` + noon + `'`, string(sql)} {
			if _, err := pool.Exec(ctx, step); err != nil {
				t.Fatal(err)
			}
		}
		var got string
		if err := pool.QueryRow(ctx, `SELECT to_char(midday_from, 'HH24:MI') || '-' || to_char(midday_until, 'HH24:MI') FROM school_settings`).Scan(&got); err != nil || got != want {
			t.Errorf("noon at %s: %s, %v, want %s", noon, got, err, want)
		}
	}
}

// 0150 moves a trial that still waits for a decision to CONFIRMED and drops the code TRIAL from its warnings; a regular pending
// enrolment is left alone. The test writes the old state into a clone and runs the file again.
func TestMigration0150_trialAtOnce(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var module, epoch, student string
	if err := pool.QueryRow(ctx, `SELECT (SELECT module_id::text FROM modules LIMIT 1), (SELECT epoch_id::text FROM epochs LIMIT 1),
		(SELECT student_id::text FROM students LIMIT 1)`).Scan(&module, &epoch, &student); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err := pool.QueryRow(ctx, `INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 16, 18, now(), now()) RETURNING plan_id::text`, student, epoch).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	enrolment := func(trial bool, warnings ...string) string {
		t.Helper()
		var offering, id string
		if err := pool.QueryRow(ctx, `INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'RELEASED', now(), now(), now()) RETURNING offering_id::text`, module, epoch).Scan(&offering); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO enrolments (plan_id, offering_id, status, warnings, student_note, trial, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'PENDING', $3, 'Notiz', $4, now(), now()) RETURNING enrolment_id::text`, plan, offering, warnings, trial).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	plain := enrolment(true, "TRIAL")
	clashing := enrolment(true, "TRIAL", "CLASH")
	regular := enrolment(false, "CLASH")

	exec(`DROP TABLE epoch_reminders`)
	sql, err := migrations.FS.ReadFile("0150_epochs_trial_at_once.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))

	read := func(id string) (state, warnings, note string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT status, array_to_string(warnings, ','), coalesce(student_note, '') FROM enrolments WHERE enrolment_id = $1::uuid`, id).
			Scan(&state, &warnings, &note); err != nil {
			t.Fatal(err)
		}
		return
	}
	if s, w, n := read(plain); s != "CONFIRMED" || w != "" || n != "" {
		t.Errorf("a trial: %s %q %q", s, w, n)
	}
	if s, w, _ := read(clashing); s != "CONFIRMED" || w != "CLASH" {
		t.Errorf("a trial that clashes: %s %q", s, w)
	}
	if s, w, n := read(regular); s != "PENDING" || w != "CLASH" || n != "Notiz" {
		t.Errorf("a regular pending enrolment: %s %q %q", s, w, n)
	}
}

// 0166 turns WITHDRAWN into REMOVED for the entries whose columns prove that they waited (a note or a warning of the family that nobody
// decided, a position behind the places of the draw) and leaves every held place and every doubtful row alone.
func TestMigration0166_onlyProvablyWaitingEntries(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	var module, epoch, student, staff string
	if err := pool.QueryRow(ctx, `SELECT (SELECT module_id::text FROM modules LIMIT 1), (SELECT epoch_id::text FROM epochs LIMIT 1),
		(SELECT student_id::text FROM students LIMIT 1), (SELECT user_id::text FROM users LIMIT 1)`).Scan(&module, &epoch, &student, &staff); err != nil {
		t.Fatal(err)
	}
	id := func(sql string, args ...any) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	plan := id(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 16, 18, '2026-10-06', '2026-10-06') RETURNING plan_id::text`, student, epoch)
	// ended is an enrolment cancelled with the reason; set names the columns that tell its story ($3 the staff member, $4 a draw run
	// with 2 places).
	ended := func(reason, set string) string {
		t.Helper()
		offering := id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'RELEASED', '2026-10-06', '2026-10-06', '2026-10-06') RETURNING offering_id::text`, module, epoch)
		run := id(`INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places)
			VALUES ($1::uuid, $2::uuid, '2026-10-09', 5, 2) RETURNING draw_run_id::text`, epoch, offering)
		en := id(`INSERT INTO enrolments (plan_id, offering_id, status, cancelled_at, cancel_reason, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'CANCELLED', '2026-11-02', $3, '2026-10-06', '2026-11-02') RETURNING enrolment_id::text`, plan, offering, reason)
		return id(`WITH v AS (SELECT $2::uuid AS staff, $3::uuid AS run)
			UPDATE enrolments SET `+set+` FROM v WHERE enrolment_id = $1::uuid RETURNING enrolment_id::text`, en, staff, run)
	}
	audited := func(en, action string) string {
		t.Helper()
		id(`INSERT INTO admin_audit_log (at, actor_roles, action, subject_kind, subject_id, related_id)
			SELECT '2026-10-07', 0, $2, 'STUDENT', $3::uuid, offering_id FROM enrolments WHERE enrolment_id = $1::uuid RETURNING entry_id::text`, en, action, student)
		return en
	}
	want := map[string]struct{ what, reason string }{
		ended("WITHDRAWN", `student_note = 'Bitte', warnings = '{RULE_AGREEMENT}'`):                   {"pending with a note", "REMOVED"},
		ended("WITHDRAWN", `student_note = 'Bitte', warnings = '{CLASH}', entered_by = v.staff`):      {"pending of a class teacher's run", "REMOVED"},
		ended("WITHDRAWN", `warnings = '{CLASH}'`):                                                    {"pending without a note", "REMOVED"},
		ended("WITHDRAWN", `draw_run_id = v.run, draw_position = 3`):                                  {"behind the places of the draw", "REMOVED"},
		ended("WITHDRAWN", `draw_run_id = v.run, draw_position = 2`):                                  {"the last winner of the draw", "WITHDRAWN"},
		ended("WITHDRAWN", `draw_run_id = v.run`):                                                     {"promoted from the waitlist", "WITHDRAWN"},
		ended("WITHDRAWN", `warnings = '{}'`):                                                         {"confirmed at once", "WITHDRAWN"},
		ended("WITHDRAWN", `student_note = 'Bitte', warnings = '{CLASH}', decided_at = '2026-10-08'`): {"accepted", "WITHDRAWN"},
		ended("WITHDRAWN", `warnings = '{CLASH}', entered_by = v.staff`):                              {"entered by staff: a doubt", "WITHDRAWN"},
		ended("WITHDRAWN", `warnings = '{CLASH}', override_at = '2026-10-08'`):                        {"over the maximum", "WITHDRAWN"},
		ended("WITHDRAWN", `draw_position = 4, entered_by = v.staff`):                                 {"a position without a run: a doubt", "WITHDRAWN"},
		audited(ended("WITHDRAWN", `warnings = '{CLASH}'`), "ENROLMENT_MOVED"):                        {"moved by a person whose account is gone", "WITHDRAWN"},
		ended("OFFERING_CANCELLED", `student_note = 'Bitte', warnings = '{CLASH}'`):                   {"another reason", "OFFERING_CANCELLED"},
	}
	sheet := ended("WITHDRAWN", `warnings = '{CLASH}'`)
	want[sheet] = struct{ what, reason string }{"with a completion sheet", "WITHDRAWN"}
	id(`INSERT INTO module_completions (enrolment_id, status, recorded_by, recorded_at)
		VALUES ($1::uuid, 'NOT_COMPLETED', $2::uuid, '2026-11-01') RETURNING enrolment_id::text`, sheet, staff)

	sql, err := migrations.FS.ReadFile("0166_epochs_withdrawn_held.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	for en, w := range want {
		if got := id(`SELECT cancel_reason FROM enrolments WHERE enrolment_id = $1::uuid`, en); got != w.reason {
			t.Errorf("%s: %s, want %s", w.what, got, w.reason)
		}
	}
}

// 0682: the one draw of a whole-year series stood under its first offering. Without the series an enrolment in a later offering names no run any more,
// or it would read as moved there by the draw; one in the first offering and one the draw of another offering really moved keep theirs.
func TestMigration0682_theDrawOfASeriesMovedNobody(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE draw_runs ADD COLUMN series_id uuid`)
	exec(`ALTER TABLE module_offerings ADD COLUMN series_id uuid`)
	exec(`CREATE TABLE offering_series (series_id uuid PRIMARY KEY)`)
	exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
		SELECT (SELECT student_id FROM students ORDER BY student_id LIMIT 1), epoch_id, 16, 18, '2026-10-06', '2026-10-06' FROM epochs ORDER BY number LIMIT 2`)
	exec(`INSERT INTO module_offerings (module_id, epoch_id, status, group_label, released_at, created_at, updated_at)
		SELECT (SELECT module_id FROM modules LIMIT 1), p.epoch_id, 'RELEASED', v.label, '2026-10-06', '2026-10-06', '2026-10-06'
		FROM (SELECT epoch_id, row_number() OVER (ORDER BY number) AS n FROM epochs JOIN epoch_plans USING (epoch_id) WHERE epoch_plans.created_at = '2026-10-06') p
		JOIN (VALUES ('first', 1), ('later', 2), ('full', 1), ('moved', 1)) v (label, n) USING (n)`)
	exec(`INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places, series_id)
		SELECT epoch_id, offering_id, '2026-10-09', 5, 2, CASE group_label WHEN 'first' THEN uuidv7() END
		FROM module_offerings WHERE group_label IN ('first', 'full')`)
	exec(`INSERT INTO enrolments (plan_id, offering_id, status, draw_run_id, created_at, updated_at)
		SELECT pl.plan_id, o.offering_id, 'CONFIRMED', d.draw_run_id, '2026-10-06', '2026-10-09'
		FROM (VALUES ('first', 'first'), ('later', 'first'), ('moved', 'full')) v (label, drawn)
		JOIN module_offerings o ON o.group_label = v.label JOIN epoch_plans pl ON pl.epoch_id = o.epoch_id AND pl.created_at = '2026-10-06'
		JOIN module_offerings r ON r.group_label = v.drawn JOIN draw_runs d ON d.offering_id = r.offering_id`)

	sql, err := migrations.FS.ReadFile("0682_epochs_no_series.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))

	var got string
	if err := pool.QueryRow(ctx, `SELECT string_agg(o.group_label || ' ' || (en.draw_run_id IS NOT NULL) || ' ' || en.status, ', ' ORDER BY o.group_label)
		FROM enrolments en JOIN module_offerings o USING (offering_id) WHERE o.group_label IN ('first', 'later', 'moved')`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "first true CONFIRMED, later false CONFIRMED, moved true CONFIRMED"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// 0709: what was decided before stands in the one table: a substitute for every teacher who is away, also one without a row of the staff, a dropped lesson and an
// entry of the view *Team*; a substitute for a lesson nobody is away from any more is gone.
func TestMigration0709_whatWasDecidedStands(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"0650_epochs_special_days.sql", "0660_epochs_team_day.sql"} {
		sql, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if name[:4] == "0650" {
			exec(`DROP VIEW lesson_substitutes; DROP VIEW lesson_drops; DROP TABLE lesson_covers; DROP FUNCTION lesson_cover_counts; DROP FUNCTION staff_works_on; DROP FUNCTION special_day_clash`)
		}
		for _, table := range []string{"offering_covers", "day_substitutions"} {
			if part := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \(.*?\n\);`).FindString(string(sql)); part != "" {
				exec(part)
			}
		}
	}
	exec(`CREATE VIEW offering_substitutes AS SELECT offering_id FROM offering_covers; CREATE VIEW lesson_substitutes AS SELECT offering_id FROM day_substitutions`)
	exec(`INSERT INTO module_offerings (module_id, epoch_id, status, group_label, weekday, starts_at, ends_at, released_at, created_at, updated_at)
		SELECT (SELECT module_id FROM modules LIMIT 1), epoch_id, 'RELEASED', v.label, 1, v.first::time, v.last::time, '2026-10-06', '2026-10-06', '2026-10-06'
		FROM epochs JOIN (VALUES ('dropped', '08:00', '09:00'), ('covered', '09:00', '10:00'), ('later', '15:00', '16:00'), ('entered', '16:00', '17:00')) v (label, first, last) ON true
		WHERE active_period @> DATE '2026-11-09'`)
	const who = `(SELECT user_id, row_number() OVER (ORDER BY user_id) AS n FROM users WHERE roles & 4 <> 0 AND status = 'ACTIVE') p`
	exec(`DELETE FROM staff_members WHERE user_id IN (SELECT user_id FROM ` + who + ` WHERE n < 4)`)
	exec(`INSERT INTO module_offering_teachers (offering_id, user_id, lead) SELECT offering_id, user_id, n = 1 FROM module_offerings, ` + who + ` WHERE group_label IS NOT NULL AND created_at = '2026-10-06' AND n < 3`)
	exec(`WITH d AS (INSERT INTO special_days (epoch_id, name, first_day, last_day, window_opens, window_closes, in_year_report, draw_seed, released_at)
			SELECT epoch_id, 'Projekttag', '2026-11-09', '2026-11-09', '2026-10-06', '2026-10-07', false, 1, '2026-10-06' FROM epochs WHERE active_period @> DATE '2026-11-09' RETURNING special_day_id),
		o AS (INSERT INTO special_offerings (special_day_id, title, starts_at, ends_at, released) SELECT special_day_id, 'Wald', '08:00', '12:00', true FROM d RETURNING offering_id),
		x AS (INSERT INTO special_offering_days SELECT offering_id, '2026-11-09' FROM o)
		INSERT INTO special_offering_teachers SELECT offering_id, user_id FROM o, ` + who + ` WHERE n < 3`)
	exec(`INSERT INTO offering_covers (offering_id, day, special_day_id, decision, substitute_id, starts_at, ends_at, decided_at)
		SELECT offering_id, '2026-11-09', (SELECT special_day_id FROM special_days WHERE name = 'Projekttag'), CASE group_label WHEN 'dropped' THEN 'DROPPED' ELSE 'SUBSTITUTE' END,
		       CASE WHEN group_label <> 'dropped' THEN user_id END, starts_at, ends_at, '2026-10-06' FROM module_offerings, ` + who + ` WHERE group_label IN ('dropped', 'covered', 'later') AND n = 3`)
	exec(`INSERT INTO staff_members (user_id, updated_at) SELECT user_id, '2026-10-06' FROM ` + who + ` WHERE n IN (1, 4) ON CONFLICT DO NOTHING`)
	exec(`INSERT INTO day_substitutions (day, offering_id, replaced_id, member_id, entered_at, starts_at, ends_at)
		SELECT '2026-11-09', offering_id, a.member_id, b.member_id, '2026-10-06', starts_at, ends_at FROM module_offerings, ` + who + ` JOIN staff_members a USING (user_id),
		       (SELECT m.member_id FROM ` + who + ` JOIN staff_members m USING (user_id) WHERE n = 4) b WHERE group_label = 'entered' AND n = 1`)

	// A notice that somebody has left goes; one about an entry of today stays, also where the title holds the letters.
	for _, p := range []notify.Params{{Subject: "Wald", Before: "x", After: "gone"}, {Subject: "Polygone zeichnen", Before: "x", After: "in"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO notifications (user_id, category, kind, subject_kind, subject_id, payload, created_at)
			SELECT user_id, 'epochs', 'epochs.substitute', 'ACCOUNT', user_id, $1, '2026-10-06' FROM users LIMIT 1`, p.Marshal()); err != nil {
			t.Fatal(err)
		}
	}

	sql, err := migrations.FS.ReadFile("0709_epochs_lesson_covers.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))

	var got string
	if err := pool.QueryRow(ctx, `SELECT string_agg(o.group_label || ' ' || c.special || ' ' || coalesce(r.n::text, '-') || '<' || coalesce(s.n::text, '-'), ', ' ORDER BY o.group_label, r.n)
		FROM lesson_covers c JOIN module_offerings o USING (offering_id)
		LEFT JOIN (SELECT member_id, n FROM `+who+` JOIN staff_members USING (user_id)) r ON r.member_id = c.replaced_id
		LEFT JOIN (SELECT member_id, n FROM `+who+` JOIN staff_members USING (user_id)) s ON s.member_id = c.member_id`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "covered true 1<3, covered true 2<3, dropped true -<-, entered false 1<4"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM lesson_covers WHERE special_day_id IS NOT NULL) || ' ' || (SELECT count(*) FROM notifications WHERE kind = 'epochs.substitute')`).Scan(&got); err != nil || got != "1 1" {
		t.Errorf("the special day of what is dropped, and the notices: %s, %v", got, err)
	}
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM lesson_drops) || ' ' || (SELECT count(*) FROM lesson_substitutes)`).Scan(&got); err != nil || got != "1 3" {
		t.Errorf("what counts: %s, %v", got, err)
	}
}

// old is a clone that a test puts back to the state before a migration, for the rows the previous binary wrote.
type old struct {
	t    *testing.T
	pool *pgxpool.Pool
}

func (o old) exec(sql string) {
	o.t.Helper()
	if _, err := o.pool.Exec(context.Background(), sql); err != nil {
		o.t.Fatal(err)
	}
}

func (o old) get(sql string) (v string) {
	o.t.Helper()
	if err := o.pool.QueryRow(context.Background(), sql).Scan(&v); err != nil {
		o.t.Fatal(err)
	}
	return v
}

// run runs a migration as the runner does, in one transaction.
func (o old) run(name string) error {
	o.t.Helper()
	sql, err := migrations.FS.ReadFile(name)
	if err != nil {
		o.t.Fatal(err)
	}
	return pgx.BeginFunc(context.Background(), o.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), string(sql))
		return err
	})
}

// 0701 and 0702: an enrolment that was moved, or left for the replacement of the draw, is a removed one, and a place the draw gave in another offering names no draw. The
// others stay as they are.
func TestMigration0701And0702_movedIsRemoved(t *testing.T) {
	o := old{t, testfx.NewPool(t)}
	o.exec(`ALTER TABLE enrolments DROP CONSTRAINT enrolments_cancel_reason_check, ADD COLUMN alternative_offering_id uuid;
		ALTER TABLE enrolments ADD CONSTRAINT enrolments_cancel_reason_check CHECK (cancel_reason IN ('REMOVED', 'WITHDRAWN', 'MOVED', 'PROMOTED', 'OFFERING_CANCELLED'));
		ALTER TABLE draw_runs ADD COLUMN moved integer, ADD COLUMN moved_to integer;
		INSERT INTO module_offerings (module_id, epoch_id, status, group_label, released_at, created_at, updated_at)
			SELECT (SELECT module_id FROM modules LIMIT 1), (SELECT epoch_id FROM epochs ORDER BY number LIMIT 1), 'RELEASED', v, '2026-10-06', '2026-10-06', '2026-10-06'
			FROM unnest(ARRAY['MOVED', 'PROMOTED', 'WITHDRAWN', 'OFFERING_CANCELLED', 'drawn', 'replacement']) v;
		INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places) SELECT epoch_id, offering_id, '2026-10-09', 5, 2 FROM module_offerings WHERE group_label = 'drawn';
		WITH p AS (INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
			SELECT (SELECT student_id FROM students ORDER BY student_id LIMIT 1), epoch_id, 16, 18, '2026-10-06', '2026-10-06' FROM epochs ORDER BY number LIMIT 1 RETURNING plan_id)
		INSERT INTO enrolments (plan_id, offering_id, status, cancel_reason, cancelled_at, draw_run_id, created_at, updated_at)
			SELECT plan_id, offering_id, CASE WHEN x THEN 'CANCELLED' ELSE 'CONFIRMED' END, CASE WHEN x THEN group_label END, CASE WHEN x THEN timestamptz '2026-10-09' END,
			       CASE WHEN NOT x THEN (SELECT draw_run_id FROM draw_runs WHERE run_at = '2026-10-09') END, '2026-10-06', '2026-10-06'
			FROM p, module_offerings, LATERAL (SELECT group_label NOT IN ('drawn', 'replacement') AS x) c WHERE module_offerings.created_at = '2026-10-06' AND group_label IS NOT NULL`)
	for _, name := range []string{"0701_plans_no_move.sql", "0702_plans_no_draw_alternative.sql"} {
		if err := o.run(name); err != nil {
			t.Fatal(err)
		}
	}
	got := o.get(`SELECT string_agg(o.group_label || ' ' || coalesce(en.cancel_reason, en.status) || ' ' || (en.draw_run_id IS NOT NULL), ', ' ORDER BY o.group_label COLLATE "C")
		FROM enrolments en JOIN module_offerings o USING (offering_id) WHERE en.created_at = '2026-10-06' AND o.created_at = '2026-10-06' AND o.group_label IS NOT NULL`)
	if want := "MOVED REMOVED false, OFFERING_CANCELLED OFFERING_CANCELLED false, PROMOTED REMOVED false, WITHDRAWN WITHDRAWN false, drawn CONFIRMED true, replacement CONFIRMED false"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// 0703 and 0704: the requests and the history of what is gone go with it, the others stay.
func TestMigration0703And0704_onlyWhatIsGone(t *testing.T) {
	o := old{t, testfx.NewPool(t)}
	o.exec(`ALTER TABLE export_runs DROP CONSTRAINT export_runs_kind_check,
			ADD CONSTRAINT export_runs_kind_check CHECK (kind IN ('PARTICIPANTS_CSV', 'ENROLMENTS_CSV', 'MEAL_LINES_CSV'));
		DELETE FROM override_requests; DELETE FROM export_runs;
		INSERT INTO override_requests (kind, payload, requested_by, requested_at) SELECT k, '', (SELECT user_id FROM users LIMIT 1), '2026-10-06'
			FROM unnest(ARRAY['epochs.withdraw', 'epochs.enrol_over_maximum', 'epochs.cancel_offering', 'absences.past']) k;
		INSERT INTO export_runs (kind, subject_label, row_count, exported_at) SELECT k, 'x', 1, '2026-10-06' FROM unnest(ARRAY['PARTICIPANTS_CSV', 'ENROLMENTS_CSV', 'MEAL_LINES_CSV']) k`)
	for _, name := range []string{"0703_plans_no_requests.sql", "0704_epochs_no_exports_page.sql"} {
		if err := o.run(name); err != nil {
			t.Fatal(err)
		}
	}
	if got := o.get(`SELECT (SELECT string_agg(kind, ',') FROM override_requests) || ' ' || (SELECT string_agg(kind, ',') FROM export_runs)`); got != "absences.past MEAL_LINES_CSV" {
		t.Errorf("left: %s", got)
	}
}

// 0710: what waited for the office because of a restriction goes with its notices; every other request and notice stays.
func TestMigration0710_whatWaitedIsGone(t *testing.T) {
	o := old{t, testfx.NewPool(t)}
	o.exec(`DROP TABLE no_handovers;
		CREATE TABLE pickup_restrictions ();
		CREATE FUNCTION pickup_restricted(uuid, uuid, daterange) RETURNS boolean LANGUAGE sql AS 'SELECT false';
		ALTER TABLE phone_entries ADD COLUMN owner_id uuid;
		ALTER TABLE absences ADD COLUMN sent_first_day date, ADD COLUMN sent_last_day date, ADD COLUMN sent_part text;
		ALTER TABLE meal_day_overrides ADD COLUMN waiver_untold boolean;
		ALTER TABLE admin_audit_log ADD COLUMN named_id uuid;
		DELETE FROM override_requests; DELETE FROM notifications;
		INSERT INTO override_requests (kind, payload, requested_by, requested_at)
			SELECT k, '', user_id, '2026-11-01' FROM users, unnest(ARRAY['absences.restricted', 'absences.past']) k WHERE first_name = 'Mirjam' AND last_name = 'Keller';
		INSERT INTO notifications (user_id, created_at, category, kind, subject_kind, subject_id, payload)
			SELECT user_id, '2026-11-01', 'absences', k, 'ACCOUNT', user_id, '' FROM users, unnest(ARRAY['absences.restricted_reported', 'absences.reported']) k
			WHERE first_name = 'Mirjam' AND last_name = 'Keller'`)
	if err := o.run("0710_core_no_handovers.sql"); err != nil {
		t.Fatal(err)
	}
	if got := o.get(`SELECT (SELECT string_agg(kind, ' ') FROM override_requests) || ', ' || (SELECT string_agg(kind, ' ') FROM notifications)`); got != "absences.past, absences.reported" {
		t.Errorf("left: %s", got)
	}
}

// 0722: whoever drove the bus and does something else keeps the rest, whoever only drove is locked and signed out.
func TestMigration0722_theDriverIsGone(t *testing.T) {
	o := old{t, testfx.NewPool(t)}
	o.exec(`ALTER TABLE role_terms DROP CONSTRAINT role_terms_role_check, ADD CONSTRAINT role_terms_role_check CHECK (role > 0);
		ALTER TABLE role_names DROP CONSTRAINT role_names_role_check, ADD CONSTRAINT role_names_role_check CHECK (role <> '');
		INSERT INTO role_names (role, name) VALUES ('BUS_DRIVER', 'Chauffeur');
		UPDATE users SET roles = 64 WHERE first_name = 'Elena' AND last_name = 'Rossi';
		UPDATE users SET roles = roles | 64 WHERE first_name = 'Claudia' AND last_name = 'Schmid';
		INSERT INTO role_terms (user_id, role, valid_from, given_at) SELECT user_id, 64, '2026-08-01', '2026-08-01' FROM users WHERE first_name = 'Claudia' AND last_name = 'Schmid'`)
	if err := o.run("0722_core_no_bus_driver.sql"); err != nil {
		t.Fatal(err)
	}
	got := o.get(`SELECT string_agg(first_name || ' ' || roles || ' ' || status, ', ' ORDER BY first_name) || ' ' || (SELECT count(*) FROM role_names WHERE role = 'BUS_DRIVER')
		|| ' ' || (SELECT count(*) FROM role_terms WHERE role = 64) FROM users WHERE (first_name, last_name) IN (('Elena', 'Rossi'), ('Claudia', 'Schmid'))`)
	if got != "Claudia 32 ACTIVE, Elena 64 LOCKED 0 0" {
		t.Errorf("left: %s", got)
	}
}

// 0723: per meal, a month costs nothing until the school enters its amounts and a single meal what a meal cost; what has left stays with its corrections, and
// the end of a period is the end of the subscription.
func TestMigration0723_aMonthCostsAFlatRate(t *testing.T) {
	o := old{t, testfx.NewPool(t)}
	o.exec(`CREATE TABLE meal_billing (valid_from date PRIMARY KEY, mode text NOT NULL); CREATE TABLE meal_prices (valid_from date, price_rappen bigint, staff_price_rappen bigint);
		CREATE TABLE menus (); CREATE TABLE menu_dishes ();
		ALTER TABLE billable_lines ADD COLUMN quantity_full integer;
		ALTER TABLE meal_day_overrides ADD COLUMN absence_over boolean, ADD COLUMN waived_at timestamptz;
		ALTER TABLE meal_subscriptions ADD COLUMN period_kind text, ADD COLUMN discount_percent numeric, ADD COLUMN discount_reason text, ADD COLUMN weekdays_unconfirmed boolean;
		ALTER TABLE meal_settings ADD COLUMN periods text[];
		DELETE FROM meal_flat_rates;
		INSERT INTO meal_billing VALUES ('0001-01-01', 'PER_MEAL'), ('2027-02-01', 'FLAT'), ('2027-06-01', 'NONE');
		ALTER TABLE meal_flat_rates DROP CONSTRAINT meal_flat_rates_first_of_month, ADD FOREIGN KEY (valid_from) REFERENCES meal_billing;
		INSERT INTO meal_flat_rates SELECT '2027-02-01', w, w * 1000, w * 500 FROM generate_series(0, 5) w;
		INSERT INTO meal_prices VALUES ('0001-01-01', 950, 475), ('2026-12-01', 1000, 500);
		INSERT INTO meal_subscriptions (student_id, weekdays, menu, first_day, last_day, created_at) SELECT student_id, 10, 'STANDARD', d.first::date, d.last::date, '2026-11-01'
			FROM students, (VALUES ('2026-11-10', '2026-11-30'), ('2026-12-01', '2026-12-18'), ('2027-01-11', NULL)) d (first, last) WHERE first_name = 'Leo';
		INSERT INTO meal_day_overrides (student_id, meal_date, extra, menu, cancelled_at, cancelled_late, waived_at)
			SELECT student_id, '2026-11-09', true, 'STANDARD', '2026-11-09', true, '2026-11-10' FROM students WHERE first_name = 'Leo';
		INSERT INTO billable_lines (kind, student_id, account_key, period_from, period_to, service_from, service_to, quantity, unit_rappen, amount_rappen, text, calculation, created_at, consumed_at)
			SELECT 'meals.' || v.kind, student_id, v.key, '2026-11-01', '2026-11-30', '2026-11-10', '2026-11-10', 1, v.amount, v.amount, 'x', 'x', '2026-11-01', v.at::timestamptz
			FROM students, (VALUES ('subscription', 'MONTH:2026-11', 950, '2026-11-02'), ('adjustment', 'MONTH:2026-11', -950, NULL), ('subscription', 'MONTH:2026-12', 1900, NULL),
				('single', 'DAY:2026-12-10', 1000, NULL), ('subscription', 'FLAT:2027-02', 2000, NULL)) v (kind, key, amount, at) WHERE first_name = 'Leo';
		INSERT INTO sync_runs (kind, status, report, committable, created_at) VALUES ('meals', 'DRY_RUN', '\x00', false, '2026-11-02')`)
	if err := o.run("0723_meals_flat_rate_only.sql"); err != nil {
		t.Fatal(err)
	}
	for what, x := range map[string][2]string{
		"the amounts": {`SELECT string_agg(valid_from || ' ' || w, ', ' ORDER BY valid_from) FROM (SELECT valid_from, string_agg(price_rappen || '/' || staff_price_rappen, ' ' ORDER BY weekdays) w FROM meal_flat_rates GROUP BY 1) x`,
			"0001-01-01 1000/500 0/0 0/0 0/0 0/0 0/0, 2027-02-01 0/0 1000/500 2000/1000 3000/1500 4000/2000 5000/2500, 2027-06-01 0/0 0/0 0/0 0/0 0/0 0/0"},
		"the lines": {`SELECT string_agg(account_key || ' ' || amount_rappen, ', ' ORDER BY account_key, amount_rappen DESC) FROM billable_lines`, "DAY:2026-12-10 1000, FLAT:2027-02 2000, MONTH:2026-11 950, MONTH:2026-11 -950"},
		"the subscriptions": {`SELECT string_agg(first_day || '/' || coalesce(last_day::text, 'open') || '/' || coalesce(ended_on::text, '-'), ', ' ORDER BY first_day) FROM meal_subscriptions`,
			"2026-11-10/2026-11-30/-, 2026-12-01/2026-12-18/2026-12-18, 2027-01-11/open/-"},
		"a single meal that was waived": {`SELECT cancelled_late::text FROM meal_day_overrides`, "false"},
		"the runs of the import":        {`SELECT count(*)::text FROM sync_runs WHERE kind = 'meals'`, "0"},
	} {
		if got := o.get(x[0]); got != x[1] {
			t.Errorf("%s: %s, want %s", what, got, x[1])
		}
	}
}

// before0706 is a school year of its own with epochs of these numbers and days, saved with a reason where they overlap.
func before0706(t *testing.T, epochs string) old {
	o := old{t, testfx.NewPool(t)}
	o.exec(`CREATE TABLE plan_reminders (); CREATE TABLE completion_reminder_settings ();
		ALTER TABLE epoch_timetable_settings ADD COLUMN families boolean;
		ALTER TABLE epochs DROP CONSTRAINT epochs_no_overlap, ADD COLUMN override_reason text, ADD COLUMN override_by uuid, ADD COLUMN override_at timestamptz;
		ALTER TABLE epochs ADD CONSTRAINT epochs_no_overlap EXCLUDE USING gist (academic_year_id WITH =, active_period WITH &&) WHERE (override_at IS NULL);
		INSERT INTO academic_years (name, period) VALUES ('2035/36', '[2035-08-01,2036-08-01)');
		INSERT INTO epochs (academic_year_id, number, active_period, closing_week, enrolment_window, draw_seed, override_reason, override_at)
			SELECT academic_year_id, v.n, daterange(v.first::date, v.last::date, '[]'), daterange(v.closing::date, v.last::date, '[]'), '[2035-08-02,2035-08-03)', 1, 'parallel', '2035-08-01'
			FROM academic_years, (VALUES ` + epochs + `) v (n, first, closing, last) WHERE name = '2035/36'`)
	return o
}

// 0706: an epoch that ran into the next one ends the day before it.
func TestMigration0706_epochsEndBeforeTheNext(t *testing.T) {
	o := before0706(t, `(1, '2035-09-03', '2035-10-08', '2035-10-12'), (2, '2035-10-10', '2035-11-05', '2035-11-09'), (3, '2035-11-01', '2035-12-03', '2035-12-07'), (4, '2036-01-07', '2036-02-04', '2036-02-08')`)
	if err := o.run("0706_epochs_fixed_rules.sql"); err != nil {
		t.Fatal(err)
	}
	got := o.get(`SELECT string_agg(number || ' ' || active_period || ' ' || closing_week, ', ' ORDER BY number) FROM epochs JOIN academic_years USING (academic_year_id) WHERE name = '2035/36'`)
	if want := "1 [2035-09-03,2035-10-10) [2035-10-08,2035-10-10), 2 [2035-10-10,2035-11-01) [2035-10-31,2035-11-01), 3 [2035-11-01,2035-12-08) [2035-12-03,2035-12-08), 4 [2036-01-07,2036-02-09) [2036-02-04,2036-02-09)"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// 0706: two epochs that begin on the same day stop it; it says which ones and what to do, and nothing is changed.
func TestMigration0706_theSameFirstDay(t *testing.T) {
	o := before0706(t, `(1, '2035-09-03', '2035-10-08', '2035-10-12'), (2, '2035-09-03', '2035-11-05', '2035-11-09'), (3, '2035-11-01', '2035-12-03', '2035-12-07')`)
	err := o.run("0706_epochs_fixed_rules.sql")
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || !strings.Contains(pg.Message, "2035/36: epoch 1 (2035-09-03 to 2035-10-12) and epoch 2 (2035-09-03 to 2035-10-31)") || !strings.Contains(pg.Hint, "another first day") {
		t.Fatalf("it says %v", err)
	}
	if got := o.get(`SELECT upper(active_period)::text FROM epochs JOIN academic_years USING (academic_year_id) WHERE name = '2035/36' AND number = 2`); got != "2035-11-10" {
		t.Errorf("the second one ends before %s", got)
	}
}

// 0707: a survey about the coaches with another number of statements than the five goes with its answers, every other one stays.
func TestMigration0707_theFiveStatements(t *testing.T) {
	o := old{t, testfx.NewPool(t)}
	o.exec(`CREATE TABLE survey_settings (); ALTER TABLE surveys ADD COLUMN form bytea;
		ALTER TABLE survey_answers DROP CONSTRAINT survey_answers_statements;
		DELETE FROM surveys;
		INSERT INTO surveys (kind, epoch_id, opens_on, closes_on, opened_at, created_at)
			SELECT k, epoch_id, '2026-10-06', '2026-10-09', '2026-10-06', '2026-10-06' FROM (SELECT epoch_id, number FROM epochs ORDER BY number, epoch_id LIMIT 2) e, unnest(ARRAY['COACH', 'OFFERING']) k;
		INSERT INTO survey_answers (survey_id, subject_kind, coach_user_id, ratings)
			SELECT survey_id, 'COACH', (SELECT user_id FROM users LIMIT 1), CASE n WHEN 1 THEN ARRAY[1, 2, 3, 4, 5] ELSE ARRAY[1, 2, 3] END
			FROM (SELECT survey_id, row_number() OVER (ORDER BY number, epoch_id) AS n FROM surveys JOIN epochs USING (epoch_id) WHERE kind = 'COACH') s`)
	if err := o.run("0707_epochs_survey_settings.sql"); err != nil {
		t.Fatal(err)
	}
	if got := o.get(`SELECT string_agg(kind || ' ' || (SELECT count(*) FROM survey_answers a WHERE a.survey_id = s.survey_id), ', ' ORDER BY kind) FROM surveys s`); got != "COACH 1, OFFERING 0, OFFERING 0" {
		t.Errorf("left: %s", got)
	}
}

// 0155 marks every plan that has a completion as told for the student and the coach, with the latest entry of its enrolments and self
// modules, and leaves its guardians untold; a plan without a completion stays unmarked (slice 2F.10, roll-out). The test puts the clone
// back to the state before the file, writes what the previous binary wrote and runs the file.
func TestMigration0155_plansWithCompletionsCountAsTold(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	id := func(sql string, args ...any) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	exec(`ALTER TABLE epoch_plans DROP COLUMN completions_notified_at, DROP COLUMN parents_notified_at, DROP COLUMN parents_notified_by`)
	exec(`ALTER TABLE epoch_reminders DROP CONSTRAINT epoch_reminders_kind_check`)
	exec(`ALTER TABLE epoch_reminders ADD CONSTRAINT epoch_reminders_kind_check CHECK (kind IN ('TRIAL', 'PLANS'))`)
	epoch := id(`SELECT epoch_id::text FROM epochs ORDER BY number LIMIT 1`)
	user := id(`SELECT user_id::text FROM users LIMIT 1`)
	offering := id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
		SELECT module_id, $1::uuid, 'RELEASED', now(), now(), now() FROM modules LIMIT 1 RETURNING offering_id::text`, epoch)
	plan := func(n int) (plan, student string) {
		student = id(`SELECT student_id::text FROM students ORDER BY student_id OFFSET $1 LIMIT 1`, n)
		return id(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 16, 18, now(), now()) RETURNING plan_id::text`, student, epoch), student
	}
	recorded, pupil := plan(0)
	selfOnly, other := plan(1)
	open, _ := plan(2)
	for _, p := range []string{recorded, open} {
		exec(`INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'CONFIRMED', now(), now())`, p, offering)
	}
	exec(`INSERT INTO module_completions (enrolment_id, status, comment, recorded_by, recorded_at)
		SELECT enrolment_id, 'COMPLETED', '', $2::uuid, '2026-12-15 10:00+01' FROM enrolments WHERE plan_id = $1::uuid`, recorded, user)
	for student, at := range map[string]string{pupil: "2026-12-17 10:00+01", other: "2026-12-16 10:00+01"} {
		self := id(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, state, submitted_at, decided_at, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'Solar', 1, 'APPROVED', now(), now(), now(), now()) RETURNING self_module_id::text`, student, epoch)
		exec(`INSERT INTO self_module_completions (self_module_id, status, comment, recorded_by, recorded_at) VALUES ($1::uuid, 'COMPLETED', '', $2::uuid, $3::timestamptz)`, self, user, at)
	}
	sql, err := migrations.FS.ReadFile("0155_epochs_completion_notices.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))
	for p, want := range map[string]string{recorded: "2026-12-17 10:00", selfOnly: "2026-12-16 10:00", open: ""} {
		if got := id(`SELECT coalesce(to_char(completions_notified_at AT TIME ZONE 'Europe/Zurich', 'YYYY-MM-DD HH24:MI'), '') FROM epoch_plans WHERE plan_id = $1::uuid`, p); got != want {
			t.Errorf("told at %q, want %q", got, want)
		}
	}
	if n := id(`SELECT count(*)::text FROM epoch_plans WHERE parents_notified_at IS NOT NULL OR parents_notified_by IS NOT NULL`); n != "0" {
		t.Errorf("%s plans whose guardians count as told", n)
	}
	exec(`INSERT INTO epoch_reminders (epoch_id, kind, sent_at) VALUES ($1::uuid, 'COMPLETION_NOTICE', now())`, epoch)
}
