package settings

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The school theme (slice 5A.1; REQ-CUST-GOV-022, REQ-TECH-RPC-012, ADR-26): five values and the scheme of new accounts,
// stored as Protobuf in school_settings.theme (NULL for the default theme), and the logo as PNG. GET /theme.css, the login
// page, the emails and the printouts all read them here.

// The limits of a logo: the size of the file and the pixels of a side. The pixels are read from the header before anything
// is decoded, so a small file never unpacks to a huge picture. A logo is written again before it is stored, which can make it larger
// than the file (Go writes some kinds of pixels less densely): MaxStoredLogoBytes is the room for that, the same as the CHECK of the
// column (migration 0201).
const (
	MaxLogoBytes       = 200 << 10
	MaxStoredLogoBytes = 1 << 20
	MaxLogoSide        = 1024
)

// The range of the intensity (OKLCH chroma in hundredths): from subtle to strong (design/README §3).
const (
	minChroma = 5
	maxChroma = 16
)

// DefaultTheme is the preset "Aare", the theme of a school that has not chosen one; the same values as tokens.css.
func DefaultTheme() *corev1.SchoolTheme {
	return &corev1.SchoolTheme{Hue: 220, Chroma: 11, AccentHue: 70, Corners: corev1.ThemeCorners_THEME_CORNERS_SOFT,
		Font: corev1.ThemeFont_THEME_FONT_INTER, DefaultScheme: corev1.ThemeScheme_THEME_SCHEME_DEVICE}
}

const systemFonts = `system-ui,-apple-system,"Segoe UI",Roboto,sans-serif`

var (
	cornerPx = map[corev1.ThemeCorners]int{
		corev1.ThemeCorners_THEME_CORNERS_SHARP: 3, corev1.ThemeCorners_THEME_CORNERS_SOFT: 10, corev1.ThemeCorners_THEME_CORNERS_ROUND: 18,
	}
	fontStack = map[corev1.ThemeFont]string{
		corev1.ThemeFont_THEME_FONT_INTER:    `"Inter",` + systemFonts,
		corev1.ThemeFont_THEME_FONT_SYSTEM:   systemFonts,
		corev1.ThemeFont_THEME_FONT_ATKINSON: `"Atkinson Hyperlegible Next",` + systemFonts,
	}
)

// CleanTheme checks the values of a theme and returns a copy with only the fields this version knows.
func CleanTheme(t *corev1.SchoolTheme) (*corev1.SchoolTheme, error) {
	switch {
	case t.GetHue() < 0 || t.GetHue() > 360:
		return nil, invalid("hue")
	case t.GetChroma() < minChroma || t.GetChroma() > maxChroma:
		return nil, invalid("chroma")
	case t.GetAccentHue() < 0 || t.GetAccentHue() > 360:
		return nil, invalid("accent_hue")
	case cornerPx[t.GetCorners()] == 0:
		return nil, invalid("corners")
	case fontStack[t.GetFont()] == "":
		return nil, invalid("font")
	}
	switch t.GetDefaultScheme() {
	case corev1.ThemeScheme_THEME_SCHEME_DEVICE, corev1.ThemeScheme_THEME_SCHEME_LIGHT, corev1.ThemeScheme_THEME_SCHEME_DARK:
	default:
		return nil, invalid("default_scheme")
	}
	return &corev1.SchoolTheme{Hue: t.GetHue(), Chroma: t.GetChroma(), AccentHue: t.GetAccentHue(), Corners: t.GetCorners(),
		Font: t.GetFont(), DefaultScheme: t.GetDefaultScheme()}, nil
}

// CSSOf is the stylesheet of a theme (GET /theme.css): the five values on :root. It is unlayered, so it wins over the
// layered defaults of tokens.css whatever the order of the two links (FRONTEND-AND-UX §3).
func CSSOf(t *corev1.SchoolTheme) string {
	return fmt.Sprintf(":root{--sk-h:%d;--sk-c:.%02d;--sk-ah:%d;--sk-r:%dpx;--sk-font:%s}\n",
		t.GetHue(), t.GetChroma(), t.GetAccentHue(), cornerPx[t.GetCorners()], fontStack[t.GetFont()])
}

// ReadTheme returns the school's theme with whether it has a logo; the default theme while none is stored, also before
// `schulkern init`, and for a stored theme this version does not know (written by a later one): a page always has a theme.
func ReadTheme(ctx context.Context, db DB) (*corev1.ThemeState, error) {
	var stored []byte
	st := &corev1.ThemeState{Theme: DefaultTheme()}
	err := db.QueryRow(ctx, `SELECT theme, logo IS NOT NULL, theme_version FROM school_settings`).Scan(&stored, &st.HasLogo, &st.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return nil, fmt.Errorf("settings: reading the theme: %w", err)
	}
	t := &corev1.SchoolTheme{}
	if stored == nil || proto.Unmarshal(stored, t) != nil {
		return st, nil
	}
	if t, err := CleanTheme(t); err == nil {
		st.Theme = t
	}
	return st, nil
}

// ThemeCSS returns the stylesheet of the school theme (GET /theme.css).
func ThemeCSS(ctx context.Context, db DB) (string, error) {
	st, err := ReadTheme(ctx, db)
	if err != nil {
		return "", err
	}
	return CSSOf(st.GetTheme()), nil
}

// ReadLogo returns the school's logo as PNG, or nil without one.
func ReadLogo(ctx context.Context, db DB) ([]byte, error) {
	var logo []byte
	err := db.QueryRow(ctx, `SELECT logo FROM school_settings`).Scan(&logo)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("settings: reading the logo: %w", err)
	}
	return logo, nil
}

// CleanLogo checks an uploaded logo by its content and writes it again, so that only pixels are stored: no metadata, no
// trailing bytes, never a format a browser could run.
func CleanLogo(raw []byte) ([]byte, error) {
	if len(raw) > MaxLogoBytes {
		return nil, invalid("logo_size")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, invalid("logo_type")
	}
	if cfg.Width > MaxLogoSide || cfg.Height > MaxLogoSide {
		return nil, invalid("logo_dimensions")
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, invalid("logo_type")
	}
	// The usual level of compression: the highest takes five times as long, on a small server so long that the save is felt, and makes a
	// logo a few KB smaller.
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("settings: writing the logo: %w", err)
	}
	if out.Len() > MaxStoredLogoBytes {
		return nil, invalid("logo_size")
	}
	return out.Bytes(), nil
}

// LogoChange is what a save does with the logo: a new one (PNG, CleanLogo first), none any more, or (zero) nothing.
type LogoChange struct {
	New    []byte
	Remove bool
}

// SaveTheme writes the theme (CleanTheme first) and the change of the logo, and returns the theme before and after with the
// logos' sizes. changed is false when nothing differs; then nothing is written. The row is locked from its first read on, so
// two saves run one after the other; a theme that is not at the expected version is ErrStale.
func SaveTheme(ctx context.Context, tx DB, now time.Time, expected int64, t *corev1.SchoolTheme, logo LogoChange) (before, after ThemeRecord, changed bool, err error) {
	var held []byte
	err = tx.QueryRow(ctx, `SELECT logo FROM school_settings FOR UPDATE`).Scan(&held)
	if errors.Is(err, pgx.ErrNoRows) {
		return before, after, false, ErrNotInitialised
	}
	if err != nil {
		return before, after, false, fmt.Errorf("settings: locking: %w", err)
	}
	st, err := ReadTheme(ctx, tx)
	if err != nil {
		return before, after, false, err
	}
	if st.GetVersion() != expected {
		return before, after, false, ErrStale
	}
	next := held
	switch {
	case logo.Remove:
		next = nil
	case logo.New != nil:
		next = logo.New
	}
	before = ThemeRecord{State: st, LogoBytes: len(held)}
	if proto.Equal(st.GetTheme(), t) && bytes.Equal(held, next) {
		return before, before, false, nil
	}
	stored, err := proto.MarshalOptions{Deterministic: true}.Marshal(t)
	if err != nil {
		return before, after, false, fmt.Errorf("settings: writing the theme: %w", err)
	}
	is := &corev1.ThemeState{Theme: t, HasLogo: next != nil}
	if err := tx.QueryRow(ctx, `
		UPDATE school_settings SET theme = $1, logo = $2, theme_version = theme_version + 1, updated_at = $3 RETURNING theme_version`,
		stored, next, now).Scan(&is.Version); err != nil {
		return before, after, false, fmt.Errorf("settings: writing the theme: %w", err)
	}
	return before, ThemeRecord{State: is, LogoBytes: len(next), NewLogo: !bytes.Equal(held, next) && next != nil}, true, nil
}

// ThemeRecord is a theme with the size of its logo (0 for none), as the audit trail tells it. NewLogo is true after a save
// that brought another logo.
type ThemeRecord struct {
	State     *corev1.ThemeState
	LogoBytes int
	NewLogo   bool
}

// PrimaryHex is the theme's main colour (light scheme) as "#rrggbb" for the emails, which know no oklch().
func PrimaryHex(t *corev1.SchoolTheme) string {
	r, g, b := OKLCH(primaryLightness, float64(t.GetChroma())/100, float64(t.GetHue()))
	to8 := func(x float64) int { return int(math.Round(x * 255)) }
	return fmt.Sprintf("#%02x%02x%02x", to8(r), to8(g), to8(b))
}

// primaryLightness is the lightness of --sk-primary in the light scheme (design/project/sk.css).
const primaryLightness = 0.5

// OKLCH converts an OKLCH colour (hue in degrees) to sRGB, each channel clamped to 0–1.
func OKLCH(lightness, chroma, hue float64) (r, g, b float64) {
	lr, lg, lb := linear(lightness, chroma, hue)
	gamma := func(x float64) float64 {
		if x <= 0.0031308 {
			return 12.92 * x
		}
		return 1.055*math.Pow(x, 1/2.4) - 0.055
	}
	return gamma(lr), gamma(lg), gamma(lb)
}

// linear converts an OKLCH colour to linear sRGB, each channel clamped to 0–1.
func linear(lightness, chroma, hue float64) (r, g, b float64) {
	x, y := chroma*math.Cos(hue*math.Pi/180), chroma*math.Sin(hue*math.Pi/180)
	l := math.Pow(lightness+0.3963377774*x+0.2158037573*y, 3)
	m := math.Pow(lightness-0.1055613458*x-0.0638541728*y, 3)
	s := math.Pow(lightness-0.0894841775*x-1.2914855480*y, 3)
	clamp := func(v float64) float64 { return max(0, min(1, v)) }
	return clamp(4.0767416621*l - 3.3077115913*m + 0.2309699292*s),
		clamp(-1.2684380046*l + 2.6097574011*m - 0.3413193965*s),
		clamp(-0.0041960863*l - 0.7034186147*m + 1.7076147010*s)
}

// LogoImage decodes the stored logo for a printout; nil without one.
func LogoImage(ctx context.Context, db DB) (image.Image, error) {
	raw, err := ReadLogo(ctx, db)
	if err != nil {
		return nil, err
	}
	return DecodeLogo(raw)
}

// DecodeLogo decodes a logo that ReadLogo gave; nil without one.
func DecodeLogo(raw []byte) (image.Image, error) {
	if raw == nil {
		return nil, nil
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("settings: the stored logo does not decode: %w", err)
	}
	return img, nil
}
