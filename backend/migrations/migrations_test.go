package migrations_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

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
	exec(`UPDATE school_settings SET workload_bands = '{15,18,22,24,28,28}'`)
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
	var column string
	if err := pool.QueryRow(ctx, `SELECT workload_bands::text FROM school_settings`).Scan(&column); err != nil || column != "{15.0,18.0,22.0,24.0,28.0,28.0}" {
		t.Errorf("the school's column stays for the previous binary: %q %v", column, err)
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

// 0152 widens the status check and adds `upgrades`, and rewrites no row: a sheet of the previous binary (a second attempt in the old
// columns, upgrades NULL) is as it was, and the previous binary's statuses still pass (UJ-16.E41). The test puts the clone back to
// the state before the file, writes the old sheets and runs the file.
func TestMigration0152_completionStatesRewriteNothing(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE module_completions DROP CONSTRAINT module_completions_status_check, DROP COLUMN upgrades`)
	exec(`ALTER TABLE module_completions ADD CONSTRAINT module_completions_status_check CHECK (status IN ('COMPLETED', 'NOT_COMPLETED'))`)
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
	sheet := func(status, retake string, percent int, late string) string {
		t.Helper()
		var offering, enrolment string
		if err := pool.QueryRow(ctx, `INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'RELEASED', now(), now(), now()) RETURNING offering_id::text`, module, epoch).Scan(&offering); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'CONFIRMED', now(), now()) RETURNING enrolment_id::text`, plan, offering).Scan(&enrolment); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO module_completions (enrolment_id, status, retake_on, retake_percent, late_reason, recorded_at)
			VALUES ($1::uuid, $2, NULLIF($3, '')::date, NULLIF($4, 0), NULLIF($5, ''), now())`, enrolment, status, retake, percent, late)
		return enrolment
	}
	jonas := sheet("COMPLETED", "2026-12-17", 70, "")
	mia := sheet("NOT_COMPLETED", "2026-12-17", 40, "")
	elin := sheet("COMPLETED", "", 0, "nach der Abschlusswoche")
	read := func() map[string]string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT enrolment_id::text, status || '|' || coalesce(retake_on::text, '') || '|' || coalesce(retake_percent::text, '') || '|' || coalesce(late_reason, '')
			FROM module_completions`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var id, v string
			if err := rows.Scan(&id, &v); err != nil {
				t.Fatal(err)
			}
			out[id] = v
		}
		return out
	}
	was := read()
	if _, err := pool.Exec(ctx, `INSERT INTO module_completions (enrolment_id, status, recorded_at) VALUES ($1::uuid, 'ATTENDED', now())`, jonas); err == nil {
		t.Fatal("the previous check takes ATTENDED")
	}
	sql, err := migrations.FS.ReadFile("0152_epochs_completion_states.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))
	now := read()
	for _, id := range []string{jonas, mia, elin} {
		if was[id] == "" || now[id] != was[id] {
			t.Errorf("sheet %s: %q became %q", id, was[id], now[id])
		}
	}
	var nulls int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM module_completions WHERE upgrades IS NULL`).Scan(&nulls); err != nil || nulls != 3 {
		t.Errorf("upgrades is NULL on %d sheets: %v", nulls, err)
	}
	for _, status := range []string{"COMPLETED_UPGRADE", "ATTENDED", "WORK_MISSING", "REMOVAL_REQUESTED"} {
		exec(`UPDATE module_completions SET status = $2 WHERE enrolment_id = $1::uuid`, mia, status)
	}
	if _, err := pool.Exec(ctx, `UPDATE module_completions SET status = 'MAYBE' WHERE enrolment_id = $1::uuid`, mia); err == nil {
		t.Error("an unknown status is accepted")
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
		run := id(`INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places, result_sha256)
			VALUES ($1::uuid, $2::uuid, '2026-10-09', 5, 2, repeat('a', 64)) RETURNING draw_run_id::text`, epoch, offering)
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
	exec(`INSERT INTO draw_runs (epoch_id, offering_id, run_at, requests, places, result_sha256, series_id)
		SELECT epoch_id, offering_id, '2026-10-09', 5, 2, repeat('a', 64), CASE group_label WHEN 'first' THEN uuidv7() END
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
	exec(`DROP TABLE completion_reminder_settings`)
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

// 0644 refuses two epochs of a school year with common days. An installation may hold such epochs already, from before the program asked for a reason: they
// stay as they are, the new version starts, and only a new one is refused. The test puts a clone back into the state before 0644.
func TestMigration0644_epochsThatOverlapAlready(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) error {
		_, err := pool.Exec(ctx, sql, args...)
		return err
	}
	must := func(sql string, args ...any) {
		t.Helper()
		if err := exec(sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	must(`DROP TABLE taken_along, epoch_copy_offerings, epoch_copies, epoch_preparers_version, epoch_preparers CASCADE`)
	must(`DROP TRIGGER IF EXISTS epoch_preparers_leave ON users`)
	must(`DROP FUNCTION epoch_preparer_left, grid_copies_enrolments, student_family, places_taken, waitlist_end, plan_unseen, enrolment_picked CASCADE`)
	must(`ALTER TABLE enrolments DROP COLUMN quiet CASCADE`)
	must(`ALTER TABLE level_enrolment_rules DROP COLUMN copy_enrolments CASCADE`)
	must(`ALTER TABLE epochs DROP CONSTRAINT epochs_no_overlap`)
	must(`ALTER TABLE epochs DROP COLUMN IF EXISTS overlap_kept`)
	// Three epochs beside those of the fixtures: 11 and 12 share days, 13 shares some with both; 14 stands alone.
	epoch := `INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		SELECT academic_year_id, $1, daterange($2::date, $3::date), tstzrange('2020-01-01', '2020-01-02'), daterange($3::date - 5, $3::date), 1 FROM epochs WHERE number = 1`
	must(epoch, 11, "2019-01-07", "2019-02-18")
	must(epoch, 12, "2019-02-11", "2019-03-18")
	must(epoch, 13, "2019-02-04", "2019-03-04")
	must(epoch, 14, "2019-05-06", "2019-06-03")
	const all = `SELECT string_agg(number || ' ' || active_period::text, ', ' ORDER BY number) FROM epochs`
	var before, after string
	if err := pool.QueryRow(ctx, all).Scan(&before); err != nil {
		t.Fatal(err)
	}
	file, err := migrations.FS.ReadFile("0644_epochs_copy_enrolments.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := exec(string(file)); err != nil {
		t.Fatalf("the new version does not start: %v", err)
	}
	if err := pool.QueryRow(ctx, all).Scan(&after); err != nil || before != after {
		t.Errorf("the epochs before: %s\nafter: %s %v", before, after, err)
	}
	for number, first := range map[int]string{15: "2019-01-14", 16: "2019-05-13"} {
		if err := exec(epoch, number, first, "2019-05-20"); err == nil || !strings.Contains(err.Error(), "epochs_no_overlap") {
			t.Errorf("a new epoch from %s: %v", first, err)
		}
	}
	must(epoch, 17, "2019-09-02", "2019-10-07")
}
