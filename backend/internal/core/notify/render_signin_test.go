package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of a language and of a sign-in method that the school switched off (slice 5A.3; UJ-17.E22, UJ-01.E11): each is
// about the reader's own account, in her new language, and leads to the page where she changes it.
func TestRenderSwitchedOff(t *testing.T) {
	r := NewRegistry()
	for name, c := range map[string]struct {
		kind   string
		params Params
		locale i18n.Locale
		want   Text
	}{
		"Italian, German now": {KindLanguageOff, Params{Before: "it-CH", After: "de-CH"}, i18n.DeCH,
			Text{Topic: "Sprache", What: "Italiano wird nicht mehr angeboten. Deine Sprache ist jetzt Deutsch.", Link: "/account/appearance"}},
		"German, French now": {KindLanguageOff, Params{Before: "de-CH", After: "fr-CH"}, i18n.FrCH,
			Text{Topic: "Langue", What: "Deutsch n’est plus proposé. Ta langue est maintenant Français.", Link: "/account/appearance"}},
		"Google": {KindProviderOff, Params{Subject: "Google"}, i18n.DeCH,
			Text{Topic: "Anmeldung mit Google", What: "Ist ausgeschaltet. Melde dich mit dem Anmeldelink per E-Mail an.", Link: "/account"}},
	} {
		renderer, ok := r.lookup(c.kind)
		if !ok || renderer.AboutStudent {
			t.Fatalf("%s: %+v %v", name, renderer, ok)
		}
		if got := renderer.Render(c.locale, View{Params: c.params}); got != c.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for _, l := range i18n.Locales {
		if i18n.LanguageNames[l] == "" {
			t.Errorf("%s has no name", l)
		}
	}
}
