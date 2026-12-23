package settings_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-COMM-020: a site and a level at which somebody works stay: without them she would see every date.
func TestSaveSitesAndLevels_somebodyWorksThere(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	for _, sql := range []string{`INSERT INTO sites (name) VALUES ('Ost')`, `INSERT INTO sites (name) VALUES ('West')`,
		`INSERT INTO staff_places (user_id, site_id, level_id) SELECT u.user_id, s.site_id, l.level_id FROM users u, sites s, school_levels l
			WHERE u.email = 'lukas.meier@example.ch' AND s.name = 'West' AND l.name = 'Kindergarten'`} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	all, err := settings.Read(ctx, pool, testfx.FixtureStart())
	if err != nil {
		t.Fatal(err)
	}
	var east []settings.Site
	for _, x := range all.Sites {
		if x.Name == "Ost" {
			east = append(east, x)
		}
	}
	var others []settings.Level
	for _, l := range all.Levels {
		if l.Name != "Kindergarten" {
			others = append(others, l)
		}
	}
	for want, save := range map[string]func(tx pgx.Tx) error{
		"site_in_use:West":        func(tx pgx.Tx) error { _, err := settings.SaveSites(ctx, tx, east, nil, nil); return err },
		"level_used:Kindergarten": func(tx pgx.Tx) error { _, err := settings.SaveLevels(ctx, tx, others); return err },
	} {
		if err := pgx.BeginFunc(ctx, pool, save); !invalidAs(err, want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
