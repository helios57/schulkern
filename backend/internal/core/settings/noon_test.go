package settings_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func TestNoon(t *testing.T) {
	for at, want := range map[string]string{"12:00": "12:00", "9:30": "09:30", "16:00": "16:00", "08:59": "", "16:01": "", "": "", "Mittag": ""} {
		if got, err := settings.CleanNoon(at); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", at, got, err)
		}
	}
	pool, ctx := testfx.NewPool(t), context.Background()
	if at, err := settings.ReadNoon(ctx, pool); err != nil || at != "12:00" {
		t.Errorf("by default: %q, %v", at, err)
	}
	if err := settings.SaveParts(ctx, pool, time.Time{}, settings.Parts{Noon: "11:35"}); err != nil {
		t.Fatal(err)
	}
	if all, err := settings.Read(ctx, pool, time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)); err != nil || all.Noon != "11:35" {
		t.Errorf("saved: %q, %v", all.Noon, err)
	}
	if err := settings.SaveParts(ctx, pool, time.Time{}, settings.Parts{Noon: "03:00"}); err == nil {
		t.Error("the night is no noon")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM school_settings`); err != nil {
		t.Fatal(err)
	}
	if at, err := settings.ReadNoon(ctx, pool); err != nil || at != "12:00" {
		t.Errorf("before the installation has its row: %q, %v", at, err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := settings.ReadNoon(gone, pool); err == nil {
		t.Error("a call that was given up knows the time")
	}
}
