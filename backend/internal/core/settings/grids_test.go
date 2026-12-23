package settings_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.S69, REQ-CUST-ACAD-038, ADR-27: the grid of a student is the most specific match of her site and level.
func TestGridFor_mostSpecificMatch(t *testing.T) {
	grids := []settings.Grid{
		{ID: "default", Default: true},
		{ID: "site-a", SiteID: "A"},
		{ID: "level-m", LevelID: "M"},
		{ID: "a-m", SiteID: "A", LevelID: "M"},
	}
	for _, c := range []struct{ site, level, want string }{
		{"A", "M", "a-m"}, {"A", "O", "site-a"}, {"A", "", "site-a"}, {"B", "M", "level-m"}, {"B", "O", "default"}, {"", "", "default"}, {"", "M", "level-m"},
	} {
		if got := settings.GridFor(grids, c.site, c.level); got != c.want {
			t.Errorf("site %q level %q: %s, want %s", c.site, c.level, got, c.want)
		}
	}
	if got := settings.GridFor(nil, "A", "M"); got != "" {
		t.Errorf("no grids: %q", got)
	}
}

// UJ-17.S69, E44, E50: a grid is written with its scope; one per site and level; in use and the default
// grid stay; a level a grid names stays; the SQL function and GridFor agree on every student.
func TestGrids_writeRefuseAndResolve(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	run := func(f func(pgx.Tx) error) error { return in(t, pool, f) }
	day := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)

	var site, level string
	if err := run(func(tx pgx.Tx) error {
		if _, err := settings.SaveLevels(ctx, tx, testfx.FixtureStart(), []settings.Level{{Name: "Mittelstufe", From: 5, To: 8}}); err != nil {
			return err
		}
		if _, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{{Name: "Spielhausen"}, {Name: "Lernwil"}}, nil, nil); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a := read(t, pool)
	for _, s := range a.Sites {
		if s.Name == "Spielhausen" {
			site = s.ID
		}
	}
	level = a.Levels[0].ID
	if len(a.Grids) != 1 || !a.Grids[0].Default || a.Grids[0].Name != "Standardraster" {
		t.Fatalf("only the default grid exists: %+v", a.Grids)
	}

	var id string
	var changes []settings.Change
	if err := run(func(tx pgx.Tx) (err error) {
		id, changes, err = settings.SaveGrid(ctx, tx, settings.Grid{Name: "  Mittelstufe  Spielhausen ", SiteID: site, LevelID: level})
		return
	}); err != nil || id == "" || len(changes) != 1 || changes[0].Field != "time_grid" || changes[0].Before != "" {
		t.Fatalf("a new grid: %q %v %v", id, changes, err)
	}
	a = read(t, pool)
	if len(a.Grids) != 2 || a.Grids[1].Name != "Mittelstufe Spielhausen" || a.Grids[1].SiteID != site || a.Grids[1].LevelID != level {
		t.Fatalf("read back: %+v", a.Grids)
	}
	// An unchanged save reports nothing; a rename is one change.
	if err := run(func(tx pgx.Tx) (err error) {
		_, changes, err = settings.SaveGrid(ctx, tx, settings.Grid{ID: id, Name: "Mittelstufe Spielhausen", SiteID: site, LevelID: level})
		return
	}); err != nil || changes != nil {
		t.Errorf("unchanged: %v %v", changes, err)
	}
	if err := run(func(tx pgx.Tx) (err error) {
		_, changes, err = settings.SaveGrid(ctx, tx, settings.Grid{ID: id, Name: "Mittel Spielhausen", SiteID: site, LevelID: level})
		return
	}); err != nil || len(changes) != 1 {
		t.Errorf("renamed: %v %v", changes, err)
	}
	// Refusals: the same site and level, the same name, no scope, no name, unknown site, unknown grid.
	for want, g := range map[string]settings.Grid{
		"grid_overlap:Mittel Spielhausen":   {Name: "Spielhausen Blockzeit", SiteID: site, LevelID: level},
		"grid_duplicate:mittel spielhausen": {Name: "mittel spielhausen", SiteID: site},
		"grid_scope":                        {Name: "Nirgends"},
		"grid_name":                         {Name: "  ", SiteID: site},
		"grid_unknown":                      {Name: "X", SiteID: "00000000-0000-0000-0000-000000000000"},
	} {
		if err := run(func(tx pgx.Tx) error { _, _, err := settings.SaveGrid(ctx, tx, g); return err }); !invalidAs(err, want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if err := run(func(tx pgx.Tx) error {
		_, _, err := settings.SaveGrid(ctx, tx, settings.Grid{ID: "00000000-0000-0000-0000-000000000000", Name: "X", SiteID: site})
		return err
	}); !errors.Is(err, settings.ErrStale) {
		t.Errorf("an unknown grid: %v", err)
	}
	// "All sites" and "all levels" count as equal: a second default-like grid has no scope.
	// The default grid keeps no scope even when one is sent, and can be renamed.
	if err := run(func(tx pgx.Tx) (err error) {
		_, changes, err = settings.SaveGrid(ctx, tx, settings.Grid{ID: a.Grids[0].ID, Name: "Alle", SiteID: site})
		return
	}); err != nil || len(changes) != 1 || read(t, pool).Grids[0].SiteID != "" {
		t.Errorf("rename the default grid: %v %v", changes, err)
	}

	// The windows of the new grid are its own; the default grid keeps its windows.
	was := len(read(t, pool).Windows)
	mod := func(day int, start, end string) settings.TimeWindow {
		return settings.TimeWindow{Weekday: day, Start: start, End: end, Kind: settings.WindowModule}
	}
	if err := run(func(tx pgx.Tx) error {
		_, _, err := settings.SaveWindows(ctx, tx, id, []settings.TimeWindow{mod(1, "08:15", "09:45"), mod(1, "10:15", "11:45")}, settings.Uses{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	a = read(t, pool)
	if len(a.Windows) != was+2 {
		t.Fatalf("windows: %d, want %d", len(a.Windows), was+2)
	}
	for _, w := range a.Windows {
		if w.GridID == "" {
			t.Fatalf("a window without a grid: %+v", w)
		}
	}
	if err := run(func(tx pgx.Tx) error {
		_, _, err := settings.SaveWindows(ctx, tx, "00000000-0000-0000-0000-000000000000", nil, settings.Uses{})
		return err
	}); !errors.Is(err, settings.ErrStale) {
		t.Errorf("windows of an unknown grid: %v", err)
	}
	// A site and a level a grid names stay.
	if err := run(func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{{ID: a.Sites[0].ID, Name: a.Sites[0].Name}}, nil, nil)
		return err
	}); err != nil && !invalidAs(err, "site_in_use:Spielhausen") && !invalidAs(err, "site_in_use:Lernwil") {
		t.Errorf("site in use: %v", err)
	}
	if err := run(func(tx pgx.Tx) error { _, err := settings.SaveLevels(ctx, tx, testfx.FixtureStart(), nil); return err }); !invalidAs(err, "level_in_use:Mittelstufe:1:0") {
		t.Errorf("level in use: %v", err)
	}

	// SQL and Go agree on the grid of every student of the school.
	rows, err := pool.Query(ctx, `
		SELECT st.student_id::text, student_grid_id(st.student_id, $1::date)::text,
		       coalesce(coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, ''),
		       coalesce((SELECT l.level_id::text FROM school_levels l WHERE se.grade BETWEEN l.grade_from AND l.grade_to), '')
		FROM students st JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $1::date
		JOIN classes c ON c.class_id = se.class_id`, day.Format(time.DateOnly))
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ Student, Grid, Site, Level string }
	students, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil || len(students) == 0 {
		t.Fatalf("students: %d %v", len(students), err)
	}
	for _, s := range students {
		if got := settings.GridFor(a.Grids, s.Site, s.Level); got != s.Grid {
			t.Errorf("student %s: Go %s, SQL %s", s.Student, got, s.Grid)
		}
	}
	// A student without an enrolment on the day has the default grid.
	var none bool
	if err := pool.QueryRow(ctx, `SELECT student_grid_id(gen_random_uuid(), $1::date) = default_time_grid_id()`, day).Scan(&none); err != nil || !none {
		t.Fatalf("a student without an enrolment: %v %v", none, err)
	}

	// Removing: the default grid never, an unused grid with its windows, an unknown one is stale; the
	// counts of a feature or the foreign keys keep a grid in use.
	if err := run(func(tx pgx.Tx) error {
		_, err := settings.DeleteGrid(ctx, tx, a.Grids[0].ID, settings.Uses{})
		return err
	}); !invalidAs(err, "grid_default") {
		t.Errorf("the default grid: %v", err)
	}
	var inUse *settings.GridInUseError
	if err := run(func(tx pgx.Tx) error {
		_, err := settings.DeleteGrid(ctx, tx, id, settings.Uses{Grids: map[string]int{id: 2}})
		return err
	}); !errors.As(err, &inUse) || inUse.Count != 2 || inUse.Error() == "" {
		t.Errorf("counted use: %v", err)
	}
	if err := run(func(tx pgx.Tx) error {
		_, err := settings.DeleteGrid(ctx, tx, "00000000-0000-0000-0000-000000000000", settings.Uses{})
		return err
	}); !errors.Is(err, settings.ErrStale) {
		t.Errorf("an unknown grid: %v", err)
	}
	if err := run(func(tx pgx.Tx) (err error) { changes, err = settings.DeleteGrid(ctx, tx, id, settings.Uses{}); return }); err != nil || len(changes) != 1 || changes[0].After != "" {
		t.Fatalf("removing an unused grid: %v %v", changes, err)
	}
	if got := read(t, pool); len(got.Grids) != 1 || len(got.Windows) != was {
		t.Errorf("after the removal: %d grids, %d windows", len(got.Grids), len(got.Windows))
	}
	if err := run(func(tx pgx.Tx) error { _, err := settings.SaveLevels(ctx, tx, testfx.FixtureStart(), nil); return err }); err != nil {
		t.Errorf("the level is free again: %v", err)
	}
}
