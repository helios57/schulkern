package settings_test

import (
	"math"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// The mark and the colour of a printout: two initials of the short name, and the primary colour of the theme, the default one without a theme.
func TestLetterhead(t *testing.T) {
	for short, want := range map[string]string{"Spiel-Schule": "S", "schule am bach": "SA", " ": ""} {
		if got := settings.Initials(settings.School{ShortName: short}); got != want {
			t.Errorf("%q: %q, want %q", short, got, want)
		}
	}
	near := func(css string, wr, wg, wb float64) {
		t.Helper()
		r, g, b := settings.PrimaryRGB(css)
		if math.Abs(r-wr)+math.Abs(g-wg)+math.Abs(b-wb) > 1e-9 {
			t.Errorf("%q: %v %v %v", css, r, g, b)
		}
	}
	r, g, b := settings.OKLCH(.5, .11, 220)
	near("", r, g, b)
	r, g, b = settings.OKLCH(.5, .05, 30)
	near(":root { --sk-h: 30; --sk-c: 0.05; }", r, g, b)
}
