package seed_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-ACAD-049, REQ-TECH-QA-012: the public demo has two towns; each has its own classes, its own time grid with other start times
// and released offerings in every epoch, and a demo profile whose class sits there, so the default of the level and site choice differs.
func TestReset_theDemoHasTwoTowns(t *testing.T) {
	pool := testfx.NewPool(t)
	now := time.Date(2026, 10, 5, 10, 0, 0, 0, clock.Zurich)
	resetAt(t, pool, now)
	ctx := context.Background()
	if len(seed.GridSites) != 2 || len(seed.TownGrids) != 2 {
		t.Fatalf("the demo has two towns: %v %d", seed.GridSites, len(seed.TownGrids))
	}
	first := map[string]string{}
	for _, town := range seed.GridSites {
		var classes, windows int
		var firstStart string
		if err := pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM classes c JOIN sites s ON s.site_id = coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))
			        WHERE s.name = $1),
			       (SELECT count(*) FROM time_windows w JOIN time_grids g ON g.time_grid_id = w.grid_id JOIN sites s ON s.site_id = g.site_id WHERE s.name = $1),
			       (SELECT min(w.starts_at)::text FROM time_windows w JOIN time_grids g ON g.time_grid_id = w.grid_id JOIN sites s ON s.site_id = g.site_id
			        WHERE s.name = $1 AND w.weekday = 1)`, town).Scan(&classes, &windows, &firstStart); err != nil {
			t.Fatal(err)
		}
		if classes < 1 || windows < 5 || firstStart == "" {
			t.Errorf("%s: %d classes, %d windows of its grid, first start %q", town, classes, windows, firstStart)
		}
		first[town] = firstStart
		// Released offerings of its grid in every epoch of the school year (so also in the one that is open and the one that runs).
		rows, err := pool.Query(ctx, `
			SELECT e.number, count(o.offering_id) FILTER (WHERE o.status = 'RELEASED')
			FROM epochs e
			LEFT JOIN (module_offerings o JOIN time_grids g ON g.time_grid_id = o.grid_id JOIN sites s ON s.site_id = g.site_id AND s.name = $1)
			       ON o.epoch_id = e.epoch_id
			GROUP BY e.number ORDER BY e.number`, town)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for rows.Next() {
			var number, released int
			if err := rows.Scan(&number, &released); err != nil {
				t.Fatal(err)
			}
			n++
			if released < 2 {
				t.Errorf("%s, epoch %d: %d released offerings, want at least 2", town, number, released)
			}
		}
		rows.Close()
		if n == 0 {
			t.Errorf("%s: no epochs", town)
		}
	}
	if first[seed.GridSites[0]] == first[seed.GridSites[1]] {
		t.Errorf("both towns start at %s: the grids differ in their start times", first[seed.GridSites[0]])
	}
	// The class teachers of the two demo teachers sit in different towns.
	town := func(persona string) string {
		var name string
		if err := pool.QueryRow(ctx, `
			SELECT s.name FROM classes c JOIN demo_personas d ON d.user_id = c.class_teacher_user_id
			JOIN sites s ON s.site_id = coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))
			WHERE d.persona = $1`, persona).Scan(&name); err != nil {
			t.Fatalf("%s: %v", persona, err)
		}
		return name
	}
	if a, b := town(seed.Lukas.Persona), town(seed.DanielRyser.Persona); a == b || a != seed.GridSites[1] || b != seed.GridSites[0] {
		t.Errorf("Lukas Meier's class is in %s, Daniel Ryser's in %s", a, b)
	}
}
