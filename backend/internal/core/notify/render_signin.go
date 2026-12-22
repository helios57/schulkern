package notify

import "github.com/helios57/schulkern/backend/internal/i18n"

// renderLanguageOff: "Italiano wird nicht mehr angeboten. Deine Sprache ist jetzt Deutsch.", with the way to *Darstellung*
// (slice 5A.3, UJ-17.E22).
func renderLanguageOff(l i18n.Locale, v View) Text {
	return Text{Topic: i18n.T(l, i18n.NoticeTopicLanguage, nil), Link: "/account/appearance",
		What: i18n.T(l, i18n.NoticeLanguageOff, map[string]string{
			"before": i18n.LanguageNames[i18n.Locale(v.Params.Before)], "after": i18n.LanguageNames[i18n.Locale(v.Params.After)]})}
}

// renderProviderOff: "Anmeldung mit Google" · "Ist ausgeschaltet. Melde dich mit dem Anmeldelink per E-Mail an." (slice 5A.3,
// UJ-01.E11).
func renderProviderOff(l i18n.Locale, v View) Text {
	return Text{Topic: i18n.T(l, i18n.NoticeTopicProvider, map[string]string{"provider": v.Params.Subject}), Link: "/account",
		What: i18n.T(l, i18n.NoticeProviderOff, nil)}
}
