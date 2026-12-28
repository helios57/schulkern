package settings

// The time grids per site and level (slice 2D.10; REQ-CUST-ACAD-038, REQ-CUST-GOV-028; UJ-17.S69, E44,
// E50; ADR-27, ADR-24). A grid has a name and an optional site and level (nil = all); one default grid
// (no site, no level) always exists and is never removed. One grid per site and level. A student uses
// the grid of her class's site and her level: the most specific match (site and level, else her site,
// else her level, else the default grid), the rule of the SQL function student_grid_id.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Grid is a time grid. SiteID and LevelID are "" for all. Uses is the number of offerings and self
// modules that name it (Usages.Fill); Classes are the classes of the current school year that use it.
type Grid struct {
	ID, Name        string
	SiteID, LevelID string
	Default         bool
	InUse           bool
	Uses            int
	Classes         []string
}

// GridFor is the grid a student of a site and a level uses; siteID and levelID are "" for none (a school
// without sites, a grade no level holds). It is the Go form of the SQL function student_grid_id.
func GridFor(grids []Grid, siteID, levelID string) string {
	best, rank, def := "", 0, ""
	for _, g := range grids {
		if g.Default {
			def = g.ID
		}
		if (g.SiteID != "" && g.SiteID != siteID) || (g.LevelID != "" && g.LevelID != levelID) {
			continue
		}
		r := 0
		switch {
		case g.SiteID != "" && g.LevelID != "":
			r = 3
		case g.SiteID != "":
			r = 2
		case g.LevelID != "":
			r = 1
		}
		if r > rank {
			best, rank = g.ID, r
		}
	}
	if best == "" {
		return def
	}
	return best
}

// ReadGrids lists the grids (the default grid first, then by name) with the classes of the school year
// that holds today that use each; levels are the school's levels.
func ReadGrids(ctx context.Context, db Querier, today time.Time, levels []Level) ([]Grid, error) {
	grids, err := collect[Grid](ctx, db, "time grids", `
		SELECT time_grid_id::text, name, coalesce(site_id::text, ''), coalesce(level_id::text, ''), is_default, false, 0, '{}'::text[]
		FROM time_grids ORDER BY is_default DESC, name COLLATE "und-x-icu", time_grid_id`)
	if err != nil {
		return nil, err
	}
	type class struct {
		ID, Name, Site string
		Grades         []int32
	}
	classes, err := collect[class](ctx, db, "classes of the grids", `
		SELECT c.class_id::text, c.name, coalesce(coalesce(c.site_id, `+defaultSite+`)::text, ''),
		       coalesce((SELECT array_agg(DISTINCT e.grade::int ORDER BY e.grade::int) FROM student_enrollments e
		                 WHERE e.class_id = c.class_id AND e.active_period @> $1::date), '{}')
		FROM classes c JOIN released_years y USING (academic_year_id)
		WHERE y.period @> $1::date AND c.archived_at IS NULL
		ORDER BY c.name COLLATE "und-x-icu", c.class_id`, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	hand, err := HandOfClasses(ctx, db, today)
	if err != nil {
		return nil, err
	}
	at := map[string]int{}
	for i, g := range grids {
		at[g.ID] = i
	}
	for _, c := range classes {
		reached := map[string]bool{}
		grades, byHand := c.Grades, []string(nil)
		if h, ok := hand[c.ID]; ok {
			grades, byHand = h.Grades, h.Levels
		}
		if len(grades) == 0 && len(byHand) == 0 {
			grades = []int32{-1} // a class without students: the grid its site has without a level
		}
		for _, grade := range grades {
			reached[GridFor(grids, c.Site, LevelIDOf(levels, int(grade)))] = true
		}
		for _, level := range byHand {
			reached[GridFor(grids, c.Site, level)] = true
		}
		for id := range reached {
			grids[at[id]].Classes = append(grids[at[id]].Classes, c.Name)
		}
	}
	return grids, nil
}

// resolveGrid is the ID of the grid a request names: "" is the default grid, an unknown one ErrStale (it
// was removed meanwhile).
func resolveGrid(ctx context.Context, db DB, id string) (string, error) {
	var out string
	var err error
	if id == "" {
		err = db.QueryRow(ctx, `SELECT time_grid_id::text FROM time_grids WHERE is_default`).Scan(&out)
	} else {
		err = db.QueryRow(ctx, `SELECT time_grid_id::text FROM time_grids WHERE time_grid_id = $1::uuid FOR SHARE`, id).Scan(&out)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrStale
	}
	if err != nil {
		return "", fmt.Errorf("settings: finding a time grid: %w", err)
	}
	return out, nil
}

// gridJSON is a grid as the audit trail stores it: the name and the names of its site and level.
func gridJSON(ctx context.Context, db DB, id string) (string, error) {
	var name string
	var site, level *string
	err := db.QueryRow(ctx, `
		SELECT g.name, s.name, l.name FROM time_grids g
		LEFT JOIN sites s ON s.site_id = g.site_id LEFT JOIN school_levels l ON l.level_id = g.level_id
		WHERE g.time_grid_id = $1::uuid`, id).Scan(&name, &site, &level)
	if err != nil {
		return "", fmt.Errorf("settings: reading a time grid: %w", err)
	}
	b, _ := json.Marshal(struct {
		Name  string `json:"name"`
		Site  string `json:"site,omitempty"`
		Level string `json:"level,omitempty"`
	}{name, deref(site), deref(level)})
	return string(b), nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// SaveGrid creates a grid (g.ID empty) or changes one: the name, and for a grid other than the default
// the site and level (at least one of them). It returns the grid's ID and the audit change. Errors:
// INVALID_ARGUMENT "grid_name", "grid_scope" (neither a site nor a level), "grid_duplicate:<name>" (the
// name is taken), "grid_overlap:<name>" (the grid of that name has the same site and level; "all" counts
// as equal), "grid_unknown" (a site or level that does not exist); ErrStale for a grid removed meanwhile.
func SaveGrid(ctx context.Context, tx Querier, g Grid) (string, []Change, error) {
	name, ok := cleanName(g.Name, maxListName)
	if !ok {
		return "", nil, invalid("grid_name")
	}
	var was string
	var def bool
	if g.ID != "" {
		err := tx.QueryRow(ctx, `SELECT is_default FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, g.ID).Scan(&def)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, ErrStale
		}
		if err != nil {
			return "", nil, fmt.Errorf("settings: locking a time grid: %w", err)
		}
		if was, err = gridJSON(ctx, tx, g.ID); err != nil {
			return "", nil, err
		}
	}
	site, level := nilIf(g.SiteID), nilIf(g.LevelID)
	if def {
		site, level = nil, nil
	} else if site == nil && level == nil {
		return "", nil, invalid("grid_scope")
	}
	for _, ref := range []struct {
		table, key string
		id         *string
	}{{"sites", "site_id", site}, {"school_levels", "level_id", level}} {
		if ref.id == nil {
			continue
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+ref.table+` WHERE `+ref.key+` = $1::uuid)`, *ref.id).Scan(&exists); err != nil {
			return "", nil, fmt.Errorf("settings: checking a grid's scope: %w", err)
		}
		if !exists {
			return "", nil, invalid("grid_unknown")
		}
	}
	// The grid that already has this site and level, for the message next to the field.
	var other string
	err := tx.QueryRow(ctx, `
		SELECT name FROM time_grids WHERE site_id IS NOT DISTINCT FROM $1::uuid AND level_id IS NOT DISTINCT FROM $2::uuid
		  AND ($3 = '' OR time_grid_id <> $3::uuid)`, site, level, g.ID).Scan(&other)
	switch {
	case err == nil:
		return "", nil, invalid("grid_overlap:" + other)
	case !errors.Is(err, pgx.ErrNoRows):
		return "", nil, fmt.Errorf("settings: checking a grid's scope: %w", err)
	}
	id := g.ID
	if id == "" {
		err = tx.QueryRow(ctx, `INSERT INTO time_grids (name, site_id, level_id) VALUES ($1, $2::uuid, $3::uuid) RETURNING time_grid_id::text`,
			name, site, level).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE time_grids SET name = $2, site_id = $3::uuid, level_id = $4::uuid WHERE time_grid_id = $1::uuid`, id, name, site, level)
	}
	if isUnique(err) {
		return "", nil, invalid("grid_duplicate:" + name)
	}
	if err != nil {
		return "", nil, fmt.Errorf("settings: writing a time grid: %w", err)
	}
	is, err := gridJSON(ctx, tx, id)
	if err != nil {
		return "", nil, err
	}
	if was == is {
		return id, nil, nil
	}
	return id, []Change{{Field: "time_grid", Before: was, After: is}}, nil
}

func nilIf(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

// DeleteGrid removes a grid and its windows. The default grid never goes (INVALID_ARGUMENT
// "grid_default"); a grid that offerings or self modules name stays (FAILED_PRECONDITION is the
// caller's: ErrGridInUse with the count), counted by uses and, when no feature counts them (epochs is
// off, the data stays), by the foreign keys that refuse the removal.
func DeleteGrid(ctx context.Context, tx Querier, id string, uses Uses) ([]Change, error) {
	var def bool
	err := tx.QueryRow(ctx, `SELECT is_default FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, id).Scan(&def)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrStale
	}
	if err != nil {
		return nil, fmt.Errorf("settings: locking a time grid: %w", err)
	}
	if def {
		return nil, invalid("grid_default")
	}
	was, err := gridJSON(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if n := uses.Grids[id]; n > 0 {
		return nil, &GridInUseError{Count: n}
	}
	if uses.All {
		return nil, ErrSomeoneElse
	}
	var n int
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM module_offerings WHERE grid_id = $1::uuid)
		     + (SELECT count(*) FROM self_modules WHERE grid_id = $1::uuid)`, id).Scan(&n); err != nil {
		return nil, fmt.Errorf("settings: counting the uses of a time grid: %w", err)
	}
	if n > 0 {
		return nil, &GridInUseError{Count: n}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM time_windows WHERE grid_id = $1::uuid`, id); err != nil {
		return nil, fmt.Errorf("settings: removing the windows of a time grid: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM time_grids WHERE time_grid_id = $1::uuid`, id); err != nil {
		return nil, fmt.Errorf("settings: removing a time grid: %w", err)
	}
	return []Change{{Field: "time_grid", Before: was}}, nil
}

// GridInUseError is a removal of a grid that offerings or self modules name (FAILED_PRECONDITION
// "grid_in_use:<count>").
type GridInUseError struct{ Count int }

func (e *GridInUseError) Error() string {
	return fmt.Sprintf("settings: the time grid is in use by %d", e.Count)
}

// levelInUse refuses the removal of a level that a time grid names or that a student holds by hand in any school
// year (INVALID_ARGUMENT "level_in_use:<name>:<grids>:<students>"): the levels of before that are not in keep. The children
// of kept are not counted, and with one of them nothing is removed (ErrSomeoneElse).
func levelInUse(ctx context.Context, db Querier, before []Level, keep map[string]bool, kept []string) error {
	for _, l := range before {
		if keep[l.ID] {
			continue
		}
		var grids, students int
		if err := db.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM time_grids WHERE level_id = $1::uuid),
			       (SELECT count(*) FROM (SELECT student_id, academic_year_id FROM student_levels WHERE level_id = $1::uuid
			                              UNION SELECT student_id, academic_year_id FROM student_level_history WHERE level_id = $1::uuid) h WHERE h.student_id <> ALL($2::uuid[]))`, l.ID, append([]string{}, kept...)).Scan(&grids, &students); err != nil {
			return fmt.Errorf("settings: checking a level: %w", err)
		}
		if grids+students > 0 {
			return invalid(fmt.Sprintf("level_in_use:%s:%d:%d", l.Name, grids, students))
		}
		if len(kept) > 0 {
			return ErrSomeoneElse
		}
	}
	return nil
}
