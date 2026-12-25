package seed_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// townsDay is the reset whose towns and settings are looked at (checkTowns): inside the window of epoch 2.
var townsDay = time.Date(2026, 10, 5, 10, 0, 0, 0, clock.Zurich)

func scalar[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// REQ-CUST-ACAD-049, REQ-TECH-QA-012: the public demo school has two towns; the second has its own classes and its own time grid with other start times, and the demo teacher's class sits in the second.
func checkTowns(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if len(seed.GridSites) != 2 {
		t.Fatalf("the demo has two towns: %v", seed.GridSites)
	}
	for _, town := range seed.GridSites {
		n := scalar[int](t, pool, `
			SELECT count(*) FROM classes c JOIN sites s ON s.site_id = coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))
			WHERE s.name = $1`, town)
		if n < 1 {
			t.Errorf("%s has %d classes", town, n)
		}
	}
	own := scalar[string](t, pool, `SELECT min(w.starts_at)::text FROM time_windows w JOIN time_grids g ON g.time_grid_id = w.grid_id
		JOIN sites s ON s.site_id = g.site_id WHERE s.name = $1 AND w.weekday = 1`, seed.GridSites[1])
	def := scalar[string](t, pool, `SELECT min(w.starts_at)::text FROM time_windows w JOIN time_grids g ON g.time_grid_id = w.grid_id
		WHERE g.is_default AND w.weekday = 1`)
	if own == "" || own == def {
		t.Errorf("the second town's grid starts at %q, the default grid at %q", own, def)
	}
	town := scalar[string](t, pool, `
		SELECT s.name FROM classes c JOIN demo_personas d ON d.user_id = c.class_teacher_user_id
		JOIN sites s ON s.site_id = coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))
		WHERE d.persona = $1`, seed.Lukas.Persona)
	if town != seed.GridSites[1] {
		t.Errorf("Lukas Meier's class is in %s, want %s", town, seed.GridSites[1])
	}
	checkLevelsAndBlockGrids(t, pool)
	checkDemoSettings(t, pool)
	checkTravelTime(t, pool)
	checkCatalogOfEveryStudent(t, pool)
	// REQ-CUST-ACAD-051: the Basisstufe and the Mittelstufe get a feedback, the Oberstufe keeps its completion sheets.
	if got := scalar[string](t, pool, `SELECT string_agg(l.name || '=' || e.mode, ', ' ORDER BY l.grade_from) FROM level_evaluations e
		JOIN school_levels l ON l.level_id = e.level_id`); got != "Basisstufe=FEEDBACK, Mittelstufe=FEEDBACK_YEAR_REPORT" {
		t.Errorf("the evaluations of the demo: %s", got)
	}
	// REQ-CUST-ACAD-048: most lessons of the younger children are in the class.
	if got := scalar[string](t, pool, `SELECT string_agg(l.name || '=' || b.from_ws || '-' || b.to_ws, ', ' ORDER BY l.grade_from) FROM level_workload_bands b
		JOIN school_levels l ON l.level_id = b.level_id`); got != "Basisstufe=3.0-8.0, Mittelstufe=3.0-8.0" {
		t.Errorf("the weekly hours of the levels of the demo: %s", got)
	}
}

// REQ-CUST-ACAD-050 (run by checkTowns): the demo has exactly one travel time, between its two towns.
func checkTravelTime(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if n := scalar[int](t, pool, `SELECT count(*) FROM site_travel`); n != 1 {
		t.Fatalf("site_travel has %d rows, want 1", n)
	}
	n := scalar[int](t, pool, `SELECT count(*) FROM site_travel t JOIN sites a ON a.site_id = t.site_a JOIN sites b ON b.site_id = t.site_b
		WHERE t.minutes = $3 AND a.name IN ($1, $2) AND b.name IN ($1, $2) AND a.site_id <> b.site_id`, seed.GridSites[0], seed.GridSites[1], seed.TravelMinutes)
	if n != 1 {
		t.Fatalf("no travel time of %d minutes between %v", seed.TravelMinutes, seed.GridSites)
	}
}

// Every demo student's own grid holds a full catalog in every epoch, so a parent planning a child finds enough to choose from, and no
// teacher is booked twice at the same real time on any grid (run by checkTowns).
func checkCatalogOfEveryStudent(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	rows, err := pool.Query(ctx, `
		SELECT e.number, min(n.released), count(*)
		FROM epochs e
		JOIN LATERAL (
			SELECT (SELECT count(*) FROM module_offerings o
			        WHERE o.epoch_id = e.epoch_id AND o.status = 'RELEASED' AND o.personal_for_student_id IS NULL
			          AND o.grid_id = student_grid_id(se.student_id, lower(e.active_period))) AS released
			FROM student_enrollments se WHERE se.active_period @> lower(e.active_period)) n ON true
		WHERE year_released(e.academic_year_id)
		GROUP BY e.number ORDER BY e.number`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	epochs := 0
	for rows.Next() {
		var number, least, students int
		if err := rows.Scan(&number, &least, &students); err != nil {
			t.Fatal(err)
		}
		epochs++
		if students < 50 || least < 8 {
			t.Errorf("epoch %d: the emptiest grid of %d students holds %d released offerings, want at least 8", number, students, least)
		}
	}
	if epochs < 5 {
		t.Fatalf("%d epochs", epochs)
	}
	// Two released offerings of one teacher in one epoch that overlap on the same weekday.
	clashes := scalar[int](t, pool, `
		SELECT count(*) FROM module_offerings a
		JOIN module_offerings b ON b.epoch_id = a.epoch_id AND b.offering_id > a.offering_id AND b.weekday = a.weekday
		 AND a.starts_at < b.ends_at AND b.starts_at < a.ends_at
		JOIN module_offering_teachers ta ON ta.offering_id = a.offering_id
		JOIN module_offering_teachers tb ON tb.offering_id = b.offering_id AND tb.user_id = ta.user_id
		WHERE a.status = 'RELEASED' AND b.status = 'RELEASED' AND a.weekday IS NOT NULL AND b.weekday IS NOT NULL`)
	if clashes != 0 {
		t.Errorf("%d pairs of released offerings book a teacher twice at the same time", clashes)
	}
	if overrides := scalar[int](t, pool, `SELECT count(*) FROM module_offerings WHERE override_reason IS NOT NULL`); overrides != 0 {
		t.Errorf("%d offerings were released with an override", overrides)
	}
}

// planOnEveryGrid gives a child a self module and an enrolment on two grids, the second town's too: everything that names a grid, which
// the nightly demo-reset must not break on. It returns the child and the epoch.
func planOnEveryGrid(t *testing.T, pool *pgxpool.Pool) (student, epoch string) {
	t.Helper()
	ctx := context.Background()
	student = scalar[string](t, pool, `SELECT student_id::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE c.name = '3./4. Klasse' LIMIT 1`)
	epoch = scalar[string](t, pool, `SELECT epoch_id::text FROM epochs WHERE year_released(academic_year_id) AND number = 3`)
	plan := scalar[string](t, pool, `
		INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 16, 18, now(), now()) RETURNING plan_id::text`, student, epoch)
	for _, grid := range []string{`(SELECT time_grid_id FROM time_grids WHERE name = 'Oberstufe Lernwil')`, `(SELECT time_grid_id FROM time_grids WHERE name = 'Mittelstufe Spielhausen')`} {
		if _, err := pool.Exec(ctx, `
			INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, state, submitted_at, created_at, updated_at, grid_id)
			VALUES ($1::uuid, $2::uuid, 'Eigenes Projekt', 1.0, 'PROPOSED', now(), now(), now(), `+grid+`)`, student, epoch); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at)
			SELECT $1::uuid, (SELECT offering_id FROM module_offerings WHERE epoch_id = $2::uuid AND grid_id = `+grid+`
			                  AND status = 'RELEASED' AND offering_id NOT IN (SELECT offering_id FROM enrolments WHERE plan_id = $1::uuid) LIMIT 1),
			       'CONFIRMED', now(), now()`, plan, epoch); err != nil {
			t.Fatal(err)
		}
	}
	if n := scalar[int](t, pool, `SELECT count(*) FROM self_modules WHERE grid_id IN (SELECT time_grid_id FROM time_grids WHERE name = 'Mittelstufe Spielhausen')`); n != 1 {
		t.Fatalf("%d self modules on the town grid", n)
	}
	return student, epoch
}

// Wish #166 (run by checkTowns): the demo has the levels Basisstufe, Mittelstufe and Oberstufe and, at both sites, a grid of the Basisstufe and of the
// Mittelstufe with six windows of 45 minutes (the first four on Wednesday and Friday).
func checkLevelsAndBlockGrids(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	levels := scalar[string](t, pool, `SELECT string_agg(name || ' ' || grade_from || '-' || grade_to, ', ' ORDER BY grade_from) FROM school_levels`)
	if want := "Basisstufe 0-4, Mittelstufe 5-8, Oberstufe 9-12"; levels != want {
		t.Errorf("levels %q, want %q", levels, want)
	}
	for _, g := range seed.BlockGrids {
		for day := 1; day <= 5; day++ {
			got := scalar[string](t, pool, `
				SELECT string_agg(to_char(w.starts_at, 'HH24:MI') || '-' || to_char(w.ends_at, 'HH24:MI'), ' ' ORDER BY w.position)
				FROM time_windows w JOIN time_grids tg ON tg.time_grid_id = w.grid_id
				JOIN sites s ON s.site_id = tg.site_id JOIN school_levels l ON l.level_id = tg.level_id
				WHERE tg.name = $1 AND s.name = $2 AND l.name = $3 AND w.weekday = $4`, g.Name, g.Site, g.Level, day)
			want := ""
			for _, w := range seed.BlockWindows(g.Site, day) {
				if want != "" {
					want += " "
				}
				want += w.Start + "-" + w.End
			}
			if got != want {
				t.Errorf("%s, weekday %d: windows %q, want %q", g.Name, day, got, want)
			}
		}
	}
	if first := seed.BlockWindows(seed.GridSites[0], 1)[0]; first != (seed.GridWindow{Start: "08:25", End: "09:10"}) {
		t.Errorf("Lernwil starts with %v", first)
	}
	if n := len(seed.BlockWindows(seed.GridSites[1], 3)); n != 4 {
		t.Errorf("%d windows on Wednesday, want 4", n)
	}
}
