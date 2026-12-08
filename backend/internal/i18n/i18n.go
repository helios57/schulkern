// Package i18n holds the texts the server writes itself: emails, later PDFs
// and notices (FRONTEND-AND-UX §4). The four locales of v1 are complete
// (ADR-15); a test holds the catalogs in parity. The browser's texts live in
// frontend/src/i18n.
package i18n

import "strings"

// Locale is one of the four locales of v1.
type Locale string

// The locales; de-CH is the default.
const (
	DeCH Locale = "de-CH"
	FrCH Locale = "fr-CH"
	ItCH Locale = "it-CH"
	En   Locale = "en"
)

// Locales lists every locale, the default first.
var Locales = []Locale{DeCH, FrCH, ItCH, En}

// Parse returns the locale of a stored tag (users.preferred_locale); an unknown tag is the default.
func Parse(tag string) Locale {
	for _, l := range Locales {
		if string(l) == tag {
			return l
		}
	}
	return DeCH
}

// Key names a text.
type Key string

// T returns the text of key in locale with every "{name}" filled from params.
// A key the catalog does not hold comes back as it is; the parity test keeps
// that from happening for any key of the default locale.
func T(locale Locale, key Key, params map[string]string) string {
	text, ok := catalogs[locale][key]
	if !ok {
		if text, ok = catalogs[DeCH][key]; !ok {
			return string(key)
		}
	}
	if len(params) == 0 {
		return text
	}
	pairs := make([]string, 0, 2*len(params))
	for name, value := range params {
		pairs = append(pairs, "{"+name+"}", value)
	}
	return strings.NewReplacer(pairs...).Replace(text)
}
