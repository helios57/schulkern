package printouts_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.E22 and UJ-11.S7 (Go): a printout is in the reader's language, which is the school's default one after hers was switched
// off, and carries the school's colour and logo as they are now.
func TestLoadContext_languageColourAndLogo(t *testing.T) {
	ctx, pool, now := context.Background(), testfx.NewPool(t), testfx.FixtureStart()
	var reader string
	if err := pool.QueryRow(ctx, `UPDATE users SET preferred_locale = 'it-CH' WHERE email = 'mirjam@example.ch' RETURNING user_id::text`).Scan(&reader); err != nil {
		t.Fatal(err)
	}
	load := func() printouts.Context {
		t.Helper()
		c, err := printouts.LoadContext(ctx, pool, reader, now)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	before := load()
	if before.Locale != i18n.ItCH || before.Logo != nil {
		t.Fatalf("before: %s, logo %v", before.Locale, before.Logo)
	}
	french := settings.Languages{Offered: []i18n.Locale{i18n.DeCH, i18n.FrCH}, Default: i18n.FrCH}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := settings.SaveLanguages(ctx, tx, now, french); err != nil {
			return err
		}
		return account.LanguagesChanged(ctx, tx, "", french, now)
	}); err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewNRGBA(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	theme := settings.DefaultTheme()
	theme.Hue = 40
	if _, _, _, err := settings.SaveTheme(ctx, pool, now, 0, theme, settings.LogoChange{New: raw.Bytes()}); err != nil {
		t.Fatal(err)
	}
	after := load()
	if after.Locale != i18n.FrCH {
		t.Errorf("the language: %s", after.Locale)
	}
	if printouts.Accent(after.ThemeCSS) == printouts.Accent(before.ThemeCSS) {
		t.Error("the colour did not follow the theme")
	}
	if after.Logo == nil || after.Logo.Bounds().Dx() != 40 {
		t.Error("the letterhead has no logo")
	}
	if _, err := pool.Exec(ctx, `UPDATE school_settings SET logo = '\x01'`); err != nil {
		t.Fatal(err)
	}
	if _, err := printouts.LoadContext(ctx, pool, reader, now); err == nil {
		t.Error("a logo that does not decode was not reported")
	}
}
