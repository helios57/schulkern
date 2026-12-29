package settings_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

func TestBandsJSON(t *testing.T) {
	if got := settings.BandsJSON([]settings.Band{{155, 180}, {220, 240}, {999, 999}}); got != `[["15.5","18.0"],["22.0","24.0"],["99.9","99.9"]]` {
		t.Errorf("the audit form: %s", got)
	}
}
