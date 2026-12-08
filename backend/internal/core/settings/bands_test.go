package settings_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The workload bands (slice 2A.1, UJ-17.E26): stored in tenths, read back as written; a band whose
// from is above its to is refused by number.
func TestBands_saveAndRead(t *testing.T) {
	pool := testfx.NewPool(t)
	if got := read(t, pool).Bands; len(got) != 3 || got[0] != settings.DefaultBands[0] || got[2] != settings.DefaultBands[2] {
		t.Fatalf("the default: %v", got)
	}
	want := []settings.Band{{155, 180}, {220, 240}, {999, 999}}
	if err := in(t, pool, func(tx pgx.Tx) error { return settings.SaveBands(context.Background(), tx, want) }); err != nil {
		t.Fatal(err)
	}
	if got := read(t, pool).Bands; got[0] != want[0] || got[2] != want[2] {
		t.Errorf("read back: %v", got)
	}
	err := in(t, pool, func(tx pgx.Tx) error {
		return settings.SaveBands(context.Background(), tx, []settings.Band{{160, 180}, {240, 220}, {280, 280}})
	})
	if !errors.Is(err, settings.ErrInvalid) || err.Error() != "settings: invalid: workload_bands:2" {
		t.Errorf("24–22: %v", err)
	}
	if got := settings.BandsJSON(want); got != `[["15.5","18.0"],["22.0","24.0"],["99.9","99.9"]]` {
		t.Errorf("the audit form: %s", got)
	}
}
