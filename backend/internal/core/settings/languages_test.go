package settings_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.E9: at least one known language, and the default is always one of them.
func TestLanguages_theChoice(t *testing.T) {
	l, err := settings.CleanLanguages([]string{"en", "fr-CH"}, "fr-CH")
	if err != nil || !slices.Equal(l.Offered, []i18n.Locale{i18n.FrCH, i18n.En}) || l.Default != i18n.FrCH {
		t.Fatalf("the order of the page: %+v, %v", l, err)
	}
	if l.Offers(i18n.ItCH) || l.Or(i18n.ItCH) != i18n.FrCH || l.Or("") != i18n.FrCH || l.Or(i18n.En) != i18n.En {
		t.Errorf("a new person: %+v", l)
	}
	for name, c := range map[string]struct {
		offered []string
		def     string
		field   string
	}{
		"none":                       {nil, "de-CH", "languages"},
		"an unknown one":             {[]string{"de-CH", "rm"}, "de-CH", "languages"},
		"a default that is not kept": {[]string{"de-CH"}, "it-CH", "default_language"},
		"no default":                 {[]string{"de-CH"}, "", "default_language"},
	} {
		if _, err := settings.CleanLanguages(c.offered, c.def); !errors.Is(err, settings.ErrInvalid) || !strings.HasSuffix(err.Error(), ": "+c.field) {
			t.Errorf("%s: %v, want %s", name, err, c.field)
		}
	}
}

func TestLanguages_areStoredAndHeld(t *testing.T) {
	ctx, pool, now := context.Background(), testfx.NewPool(t), testfx.FixtureStart()
	l, err := settings.ReadLanguages(ctx, pool)
	if err != nil || len(l.Offered) != 4 || l.Default != i18n.DeCH {
		t.Fatalf("a new installation: %+v, %v", l, err)
	}
	want := settings.Languages{Offered: []i18n.Locale{i18n.DeCH, i18n.FrCH}, Default: i18n.FrCH}
	if err := settings.SaveLanguages(ctx, pool, now, want); err != nil {
		t.Fatal(err)
	}
	if l, err = settings.HoldLanguages(ctx, pool); err != nil || !slices.Equal(l.Offered, want.Offered) || l.Default != want.Default {
		t.Fatalf("read back: %+v, %v", l, err)
	}
	// The database refuses what CleanLanguages refuses.
	if err := settings.SaveLanguages(ctx, pool, now, settings.Languages{Default: i18n.DeCH}); err == nil {
		t.Error("no language was stored")
	}
	if err := settings.SaveLanguages(ctx, pool, now, settings.Languages{Offered: []i18n.Locale{i18n.En}, Default: i18n.DeCH}); err == nil {
		t.Error("a default that is not offered was stored")
	}
	r, err := settings.ReadReach(ctx, pool)
	if err != nil || r.Languages[i18n.DeCH] == 0 || r.Google != 0 || r.Microsoft != 0 {
		t.Fatalf("reach: %+v, %v", r, err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE school_settings RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.ReadLanguages(ctx, pool); err == nil {
		t.Error("ReadLanguages without the table")
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE auth_oauth_links RENAME TO gone_too`); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.ReadReach(ctx, pool); err == nil {
		t.Error("ReadReach without the connected accounts")
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE users RENAME TO gone_three`); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.ReadReach(ctx, pool); err == nil {
		t.Error("ReadReach without the accounts")
	}
}
