package httpapi

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// UJ-11.S7: a saved theme changes /theme.css and its ETag at once, and the logo is a public PNG with an ETag of its own.
func TestTheme_aSavedThemeAndLogoAreServed(t *testing.T) {
	s := newSite(t)
	before := s.do("GET", "/theme.css", "", nil).Header.Get("ETag")
	if res := s.do("GET", "/logo.png", "", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("a school without a logo: %d", res.StatusCode)
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewNRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	logo, err := settings.CleanLogo(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	theme := settings.DefaultTheme()
	theme.Hue = 155
	if _, _, _, err := settings.SaveTheme(context.Background(), s.pool, s.clock.Now(), 0, theme, settings.LogoChange{New: logo}); err != nil {
		t.Fatal(err)
	}
	res := s.do("GET", "/theme.css", "", nil, "If-None-Match", before)
	if css := text(t, res); res.StatusCode != 200 || css != settings.CSSOf(theme) || res.Header.Get("ETag") == before {
		t.Fatalf("GET /theme.css: %d %q %s", res.StatusCode, css, res.Header.Get("ETag"))
	}
	// The address the clients use after a change names the version; it is the same file.
	res = s.do("GET", "/logo.png?v=1", "", nil)
	if body := text(t, res); res.StatusCode != 200 || body != string(logo) || res.Header.Get("Content-Type") != "image/png" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("GET /logo.png: %d %v", res.StatusCode, res.Header)
	}
	if again := s.do("GET", "/logo.png", "", nil, "If-None-Match", res.Header.Get("ETag")); again.StatusCode != http.StatusNotModified {
		t.Errorf("revalidating the logo: %d", again.StatusCode)
	}
	if got := decode[map[string]any](t, s.do("GET", "/school.json", "", nil)); got["theme_version"] != 1.0 || got["logo"] != true {
		t.Errorf("school.json: %v", got)
	}
}
