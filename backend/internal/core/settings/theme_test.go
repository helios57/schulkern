package settings_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func pngOf(t *testing.T, w, h int, at func(x, y int) color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, at(x, y))
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func green(int, int) color.Color { return color.NRGBA{R: 20, G: 120, B: 60, A: 255} }

// UJ-11.E16, ADR-26: the lightness of every colour role is fixed, so every hue (0–360) with every permitted intensity keeps text
// at 4.5:1 and controls at 3:1, in light and dark. The values are read from the stylesheet the app ships.
func TestTheme_everyColourKeepsItsContrast(t *testing.T) {
	raw, err := os.ReadFile("../../../../frontend/src/styles/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(raw)
	block := func(selector string) string {
		i := strings.Index(css, "\n"+selector)
		if i < 0 {
			t.Fatalf("tokens.css has no block %s", selector)
		}
		return css[i : i+strings.Index(css[i:], "\n}")]
	}
	token := regexp.MustCompile(`--sk-([a-z-]+):oklch\(([\d.]+) (?:(var\(--sk-c\))|calc\(var\(--sk-c\)\*([\d.]+)\)|([\d.]+)) (?:var\(--sk-(a?h)\)|([\d.]+))\)`)
	type role struct {
		light, factor, chroma float64
		hue                   string
	}
	number := func(s string) float64 { f, _ := strconv.ParseFloat(s, 64); return f }
	read := func(text string) map[string]role {
		out := map[string]role{}
		for _, m := range token.FindAllStringSubmatch(text, -1) {
			r := role{light: number(m[2]), factor: number(m[4]), chroma: number(m[5]), hue: m[6] + m[7]}
			if m[3] != "" {
				r.factor = 1
			}
			out[m[1]] = r
		}
		return out
	}
	// Later blocks win, as in the browser.
	over := func(blocks ...string) map[string]role {
		out := map[string]role{}
		for _, b := range blocks {
			maps.Copy(out, read(b))
		}
		return out
	}
	light, dark := block(":root,"), block(`:root[data-scheme="dark"],`)
	high, darkHigh := block(`:root[data-contrast="high"],`), block(`:root[data-scheme="dark"][data-contrast="high"],`)
	schemes := map[string]map[string]role{"light": over(light), "dark": over(light, dark),
		"light, high contrast": over(light, high), "dark, high contrast": over(light, dark, high, darkHigh)}
	text := [][2]string{{"on-primary", "primary"}, {"on-primary", "primary-hover"}, {"primary-text", "primary-soft"}, {"primary-text", "surface"},
		{"primary-text", "bg"}, {"primary-text", "sunken"}, {"text", "bg"}, {"text", "surface"}, {"muted", "bg"}, {"muted", "sunken"},
		{"muted", "primary-soft"}, {"on-accent", "accent"}, {"accent-text", "accent-soft"}, {"accent-text", "surface"}}
	controls := [][2]string{{"border-strong", "surface"}, {"border-strong", "bg"}, {"primary", "surface"}, {"primary", "bg"}, {"focus", "surface"}, {"focus", "bg"}}
	linear := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	for name, roles := range schemes {
		least := 4.5
		if strings.Contains(name, "high") {
			least = 7
		}
		luminance := func(what string, chroma, hue float64) float64 {
			r, ok := roles[what]
			if !ok {
				t.Fatalf("%s: tokens.css has no --sk-%s", name, what)
			}
			if r.hue != "h" && r.hue != "ah" {
				hue = number(r.hue)
			}
			red, g, b := settings.OKLCH(r.light, r.factor*chroma+r.chroma, hue)
			return 0.2126*linear(red) + 0.7152*linear(g) + 0.0722*linear(b)
		}
		for hue := 0.0; hue <= 360; hue++ {
			for chroma := 5; chroma <= 16; chroma++ {
				c := float64(chroma) / 100
				check := func(pairs [][2]string, least float64) {
					for _, p := range pairs {
						a, b := luminance(p[0], c, hue), luminance(p[1], c, hue)
						if ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05); ratio < least {
							t.Fatalf("%s, hue %.0f, intensity %d: %s on %s has %.2f:1, needs %.1f:1", name, hue, chroma, p[0], p[1], ratio, least)
						}
					}
				}
				check(text, least)
				check(controls, 3)
			}
		}
	}
}

func TestTheme_valuesOutsideTheRangeAreNamed(t *testing.T) {
	for field, change := range map[string]func(*corev1.SchoolTheme){
		"hue":            func(x *corev1.SchoolTheme) { x.Hue = 361 },
		"chroma":         func(x *corev1.SchoolTheme) { x.Chroma = 17 },
		"accent_hue":     func(x *corev1.SchoolTheme) { x.AccentHue = -1 },
		"corners":        func(x *corev1.SchoolTheme) { x.Corners = 0 },
		"font":           func(x *corev1.SchoolTheme) { x.Font = 9 },
		"default_scheme": func(x *corev1.SchoolTheme) { x.DefaultScheme = 0 },
	} {
		x := settings.DefaultTheme()
		change(x)
		if _, err := settings.CleanTheme(x); !errors.Is(err, settings.ErrInvalid) || !strings.HasSuffix(err.Error(), ": "+field) {
			t.Errorf("%s: %v", field, err)
		}
	}
	if _, err := settings.CleanTheme(nil); !errors.Is(err, settings.ErrInvalid) {
		t.Errorf("no theme: %v", err)
	}
	for _, hue := range []int32{0, 360} {
		x := settings.DefaultTheme()
		x.Hue, x.AccentHue = hue, hue
		if _, err := settings.CleanTheme(x); err != nil {
			t.Errorf("hue %d: %v", hue, err)
		}
	}
}

func TestTheme_theStylesheetOfATheme(t *testing.T) {
	x := &corev1.SchoolTheme{Hue: 300, Chroma: 5, AccentHue: 200, Corners: corev1.ThemeCorners_THEME_CORNERS_SHARP,
		Font: corev1.ThemeFont_THEME_FONT_ATKINSON, DefaultScheme: corev1.ThemeScheme_THEME_SCHEME_DARK}
	want := `:root{--sk-h:300;--sk-c:.05;--sk-ah:200;--sk-r:3px;--sk-font:"Atkinson Hyperlegible Next",system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}` + "\n"
	if got := settings.CSSOf(x); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if got := settings.PrimaryHex(settings.DefaultTheme()); got != "#00708e" {
		t.Errorf("the main colour of Aare: %s", got)
	}
}

// greyPNG is a square PNG of random greys, each with its (full) opacity: Go writes such a picture again with three colours a pixel, much
// larger than the file.
func greyPNG(t *testing.T, side int) []byte {
	t.Helper()
	noise := rand.New(rand.NewPCG(3, 4))
	var data bytes.Buffer
	z := zlib.NewWriter(&data)
	for range side {
		row := []byte{0}
		for range side {
			row = append(row, uint8(noise.Uint32()), 255)
		}
		if _, err := z.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	out := []byte("\x89PNG\r\n\x1a\n")
	chunk := func(name string, content []byte) {
		out = binary.BigEndian.AppendUint32(out, uint32(len(content)))
		body := append([]byte(name), content...)
		out = binary.BigEndian.AppendUint32(append(out, body...), crc32.ChecksumIEEE(body))
	}
	header := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, uint32(side)), uint32(side))
	chunk("IHDR", append(header, 8, 4, 0, 0, 0)) // 8 bits, grey with opacity
	chunk("IDAT", data.Bytes())
	chunk("IEND", nil)
	return out
}

// A logo under the limit is kept also when the server's own writing of its pixels is larger than the limit (UJ-11.S7).
func TestLogo_largerWhenWrittenAgain(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	raw := greyPNG(t, 400)
	logo, err := settings.CleanLogo(raw)
	if err != nil || len(raw) > settings.MaxLogoBytes || len(logo) <= settings.MaxLogoBytes {
		t.Fatalf("a file of %d bytes, written again %d: %v", len(raw), len(logo), err)
	}
	if _, _, _, err := settings.SaveTheme(ctx, pool, testfx.FixtureStart(), 0, settings.DefaultTheme(), settings.LogoChange{New: logo}); err != nil {
		t.Fatal(err)
	}
	if got, err := settings.ReadLogo(ctx, pool); err != nil || !bytes.Equal(got, logo) {
		t.Errorf("the stored logo: %d bytes, %v", len(got), err)
	}
}

// The logo is judged by its content: only a PNG of at most 200 KB and 1024 pixels a side, written again without anything but pixels.
func TestLogo_onlyPixelsOfASmallPNG(t *testing.T) {
	good := pngOf(t, 120, 80, green)
	// A text chunk with a script and bytes after the end are not kept.
	withTail := append(bytes.Clone(good), []byte("<script>alert(1)</script>")...)
	out, err := settings.CleanLogo(withTail)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("script")) {
		t.Error("bytes after the picture are kept")
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(out)); err != nil || cfg.Width != 120 || cfg.Height != 80 {
		t.Errorf("the stored logo: %+v, %v", cfg, err)
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewNRGBA(image.Rect(0, 0, 10, 10)), nil); err != nil {
		t.Fatal(err)
	}
	noise := rand.New(rand.NewPCG(1, 2))
	random := func(int, int) color.Color {
		v := noise.Uint32()
		return color.NRGBA{R: uint8(v), G: uint8(v >> 8), B: uint8(v >> 16), A: 255}
	}
	for name, c := range map[string]struct {
		raw   []byte
		field string
	}{
		"an SVG":               {[]byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), "logo_type"},
		"a JPEG":               {jpg.Bytes(), "logo_type"},
		"a cut PNG":            {good[:len(good)/2], "logo_type"},
		"too wide":             {pngOf(t, 1025, 1, green), "logo_dimensions"},
		"too high":             {pngOf(t, 1, 1025, green), "logo_dimensions"},
		"a file over 200 KB":   {pngOf(t, 300, 300, random), "logo_size"},
		"one byte over 200 KB": {append(bytes.Clone(good), make([]byte, settings.MaxLogoBytes+1-len(good))...), "logo_size"},
	} {
		if _, err := settings.CleanLogo(c.raw); !errors.Is(err, settings.ErrInvalid) || !strings.HasSuffix(err.Error(), ": "+c.field) {
			t.Errorf("%s: %v, want %s", name, err, c.field)
		}
	}
	if _, err := settings.CleanLogo(pngOf(t, 1024, 1024, green)); err != nil {
		t.Errorf("1024 pixels a side: %v", err)
	}
	if _, err := settings.CleanLogo(append(bytes.Clone(good), make([]byte, settings.MaxLogoBytes-len(good))...)); err != nil {
		t.Errorf("exactly 200 KB: %v", err)
	}
}

func TestSaveTheme_storesTheValuesAndTheLogo(t *testing.T) {
	ctx, pool, now := context.Background(), testfx.NewPool(t), testfx.FixtureStart()
	st, err := settings.ReadTheme(ctx, pool)
	if err != nil || !proto.Equal(st.GetTheme(), settings.DefaultTheme()) || st.GetHasLogo() || st.GetVersion() != 0 {
		t.Fatalf("a school that has not chosen: %v, %v", st, err)
	}
	logo, err := settings.CleanLogo(pngOf(t, 64, 64, green))
	if err != nil {
		t.Fatal(err)
	}
	wald := &corev1.SchoolTheme{Hue: 155, Chroma: 10, AccentHue: 60, Corners: corev1.ThemeCorners_THEME_CORNERS_ROUND,
		Font: corev1.ThemeFont_THEME_FONT_INTER, DefaultScheme: corev1.ThemeScheme_THEME_SCHEME_DEVICE}
	save := func(expected int64, x *corev1.SchoolTheme, l settings.LogoChange) (before, after settings.ThemeRecord, changed bool, err error) {
		return settings.SaveTheme(ctx, pool, now, expected, x, l)
	}
	before, after, changed, err := save(0, wald, settings.LogoChange{New: logo})
	if err != nil || !changed || before.LogoBytes != 0 || after.LogoBytes != len(logo) || !after.NewLogo || after.State.GetVersion() != 1 {
		t.Fatalf("saving: %+v %+v %v %v", before, after, changed, err)
	}
	if st, err = settings.ReadTheme(ctx, pool); err != nil || !proto.Equal(st.GetTheme(), wald) || !st.GetHasLogo() || st.GetVersion() != 1 {
		t.Fatalf("read back: %v, %v", st, err)
	}
	if got, err := settings.ReadLogo(ctx, pool); err != nil || !bytes.Equal(got, logo) {
		t.Fatalf("the logo: %d bytes, %v", len(got), err)
	}
	if img, err := settings.LogoImage(ctx, pool); err != nil || img.Bounds().Dx() != 64 {
		t.Fatalf("the logo of a printout: %v", err)
	}
	// The same again, also with the same logo, changes nothing.
	if _, after, changed, err = save(1, wald, settings.LogoChange{New: logo}); err != nil || changed || after.State.GetVersion() != 1 {
		t.Fatalf("the same theme: %v %v", changed, err)
	}
	// A form that opened with another version is told.
	if _, _, _, err := save(0, wald, settings.LogoChange{}); !errors.Is(err, settings.ErrStale) {
		t.Fatalf("an old version: %v", err)
	}
	// Keeping and removing the logo.
	if _, after, _, err = save(1, settings.DefaultTheme(), settings.LogoChange{}); err != nil || !after.State.GetHasLogo() || after.NewLogo {
		t.Fatalf("keeping the logo: %+v %v", after, err)
	}
	if _, after, _, err = save(2, settings.DefaultTheme(), settings.LogoChange{Remove: true}); err != nil || after.State.GetHasLogo() {
		t.Fatalf("removing the logo: %+v %v", after, err)
	}
	if got, err := settings.ReadLogo(ctx, pool); err != nil || got != nil {
		t.Fatalf("after removing it: %d bytes, %v", len(got), err)
	}
	if img, err := settings.LogoImage(ctx, pool); err != nil || img != nil {
		t.Fatalf("a printout without a logo: %v %v", img, err)
	}
	// A theme this version cannot read, as a later version may have written it: the page keeps the default theme.
	for _, stored := range [][]byte{{0xff}, {0x28, 0x63}} {
		if _, err := pool.Exec(ctx, `UPDATE school_settings SET theme = $1`, stored); err != nil {
			t.Fatal(err)
		}
		if css, err := settings.ThemeCSS(ctx, pool); err != nil || css != settings.CSSOf(settings.DefaultTheme()) {
			t.Errorf("an unknown theme: %q, %v", css, err)
		}
	}
	// Before `schulkern init` there is nothing to save, and the default theme shows.
	if _, err := pool.Exec(ctx, `DELETE FROM school_settings`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := save(0, wald, settings.LogoChange{}); !errors.Is(err, settings.ErrNotInitialised) {
		t.Errorf("without a school: %v", err)
	}
	if st, err := settings.ReadTheme(ctx, pool); err != nil || !proto.Equal(st.GetTheme(), settings.DefaultTheme()) {
		t.Errorf("without a school: %v, %v", st, err)
	}
	if got, err := settings.ReadLogo(ctx, pool); err != nil || got != nil {
		t.Errorf("without a school: %d bytes, %v", len(got), err)
	}
	// Without the table every reader reports it.
	if _, err := pool.Exec(ctx, `ALTER TABLE school_settings RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.ReadTheme(ctx, pool); err == nil {
		t.Error("ReadTheme without the table")
	}
	if _, err := settings.LogoImage(ctx, pool); err == nil {
		t.Error("LogoImage without the table")
	}
	if _, _, _, err := save(0, wald, settings.LogoChange{}); err == nil {
		t.Error("SaveTheme without the table")
	}
}
