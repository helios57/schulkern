package settings

import (
	"regexp"
	"strconv"
	"strings"
)

// Initials are the first letters of the first two words of the school's short name: the mark of a printout until the school has a logo.
func Initials(s School) string {
	var out []rune
	for _, w := range strings.Fields(s.ShortName) {
		if r := []rune(w); len(out) < 2 {
			out = append(out, r[0])
		}
	}
	return strings.ToUpper(string(out))
}

var (
	hueRe    = regexp.MustCompile(`--sk-h:\s*([0-9.]+)`)
	chromaRe = regexp.MustCompile(`--sk-c:\s*([0-9.]+)`)
)

// PrimaryRGB is the primary colour of a theme (ThemeCSS) for a printout: OKLCH lightness .5, the theme's chroma and hue, as sRGB.
func PrimaryRGB(css string) (r, g, b float64) {
	h, c := 220.0, 0.11
	if m := hueRe.FindStringSubmatch(css); m != nil {
		h, _ = strconv.ParseFloat(m[1], 64)
	}
	if m := chromaRe.FindStringSubmatch(css); m != nil {
		c, _ = strconv.ParseFloat(m[1], 64)
	}
	return OKLCH(0.5, c, h)
}
