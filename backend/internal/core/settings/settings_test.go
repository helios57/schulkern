package settings_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var now = time.Date(2027, 1, 11, 8, 0, 0, 0, clock.Zurich)

func TestSchool_seededRenamedAndMissing(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)

	got, err := settings.ReadSchool(ctx, pool)
	if err != nil || got != (settings.School{Name: seed.SchoolName, ShortName: seed.SchoolShortName}) {
		t.Fatalf("seeded school: %+v, %v", got, err)
	}

	if err := settings.SetSchool(ctx, pool, now.Add(time.Hour), settings.School{Name: " Schule am See ", ShortName: "See"}); err != nil {
		t.Fatal(err)
	}
	got, err = settings.ReadSchool(ctx, pool)
	if err != nil || got != (settings.School{Name: "Schule am See", ShortName: "See"}) {
		t.Fatalf("renamed school: %+v, %v", got, err)
	}
	var rows int
	var updated time.Time
	if err := pool.QueryRow(ctx, `SELECT count(*), max(updated_at) FROM school_settings`).Scan(&rows, &updated); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || !updated.Equal(now.Add(time.Hour)) {
		t.Fatalf("school_settings: %d rows, updated at %s; want one row updated at the clock's instant", rows, updated)
	}

	for _, bad := range []settings.School{{Name: "", ShortName: "See"}, {Name: "Schule", ShortName: "  "}} {
		if err := settings.SetSchool(ctx, pool, now, bad); err == nil {
			t.Errorf("SetSchool(%+v) must be refused", bad)
		}
	}

	// Before the installation is initialised there is no row.
	if _, err := pool.Exec(ctx, `DELETE FROM school_settings`); err != nil {
		t.Fatal(err)
	}
	if got, err := settings.ReadSchool(ctx, pool); err != nil || got != settings.Uninitialised {
		t.Fatalf("without a row: %+v, %v", got, err)
	}
	if css, err := settings.ThemeCSS(ctx, pool); err != nil || css != settings.DefaultThemeCSS {
		t.Fatalf("theme without a row: %q, %v", css, err)
	}
}

// `schulkern init` writes the row once; a second run finds it and changes nothing.
func TestInitialise_writesTheRowOnce(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	if _, err := pool.Exec(ctx, `DELETE FROM school_settings`); err != nil {
		t.Fatal(err)
	}
	if err := settings.Initialise(ctx, pool, now, settings.School{Name: "  ", ShortName: "See"}); err == nil || errors.Is(err, settings.ErrInitialised) {
		t.Fatalf("a school without a name: %v", err)
	}
	if err := settings.Initialise(ctx, pool, now, settings.School{Name: " Schule am See ", ShortName: "See"}); err != nil {
		t.Fatal(err)
	}
	err := settings.Initialise(ctx, pool, now.Add(time.Hour), settings.School{Name: "Andere Schule", ShortName: "Andere"})
	if !errors.Is(err, settings.ErrInitialised) {
		t.Fatalf("second run: %v; want ErrInitialised", err)
	}
	got, err := settings.ReadSchool(ctx, pool)
	if err != nil || got != (settings.School{Name: "Schule am See", ShortName: "See"}) {
		t.Fatalf("after the second run: %+v, %v", got, err)
	}
}

func TestThemeCSS_defaultSetsTheFiveValuesUnlayered(t *testing.T) {
	css, err := settings.ThemeCSS(context.Background(), testfx.NewPool(t))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(css, ":root{") || strings.Contains(css, "@layer") {
		t.Fatalf("the theme must be an unlayered :root rule: %q", css)
	}
	for _, value := range []string{"--sk-h:220;", "--sk-c:.11;", "--sk-ah:70;", "--sk-r:10px;", "--sk-font:"} {
		if !strings.Contains(css, value) {
			t.Errorf("the default theme lacks %s", value)
		}
	}
}

func TestSettings_databaseErrorsAreReported(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := settings.ReadSchool(ctx, pool); err == nil {
		t.Error("ReadSchool on a cancelled context must fail")
	}
	if _, err := settings.ThemeCSS(ctx, pool); err == nil {
		t.Error("ThemeCSS on a cancelled context must fail")
	}
	if err := settings.SetSchool(ctx, pool, now, settings.School{Name: "Schule", ShortName: "S"}); err == nil {
		t.Error("SetSchool on a cancelled context must fail")
	}
}
