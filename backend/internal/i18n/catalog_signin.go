package i18n

// The texts of a language or a sign-in method that the school switched off (slice 5A.3; UJ-17.E22, UJ-01.E11).
const (
	// NoticeTopicLanguage is the topic of the notice and the neutral email of a language switched off.
	NoticeTopicLanguage Key = "notice.topic.language"
	// NoticeLanguageOff takes {before} and {after}: the names of the languages, each in its own language.
	NoticeLanguageOff Key = "notice.language_off"
	// NoticeTopicProvider takes {provider}: the topic of the notice of a sign-in method switched off.
	NoticeTopicProvider Key = "notice.topic.provider"
	NoticeProviderOff   Key = "notice.provider_off"
	// MailProviderOffSubject takes {provider}; MailProviderOffBody {first_name}, {school}, {provider} and {link} (the
	// login page).
	MailProviderOffSubject Key = "mail.provider_off.subject"
	MailProviderOffBody    Key = "mail.provider_off.body"
)

// LanguageNames are the languages as each calls itself; the same in every catalog.
var LanguageNames = map[Locale]string{DeCH: "Deutsch", FrCH: "Français", ItCH: "Italiano", En: "English"}

func init() {
	for locale, texts := range signInCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var signInCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicLanguage:    "Sprache",
		NoticeLanguageOff:      "{before} wird nicht mehr angeboten. Deine Sprache ist jetzt {after}.",
		NoticeTopicProvider:    "Anmeldung mit {provider}",
		NoticeProviderOff:      "Ist ausgeschaltet. Melde dich mit dem Anmeldelink per E-Mail an.",
		MailProviderOffSubject: "Die Anmeldung mit {provider} ist ausgeschaltet",
		MailProviderOffBody: "Hallo {first_name}\n\n" +
			"{school} hat die Anmeldung mit {provider} ausgeschaltet. Dein Konto bleibt, wie es ist.\n\n" +
			"Melde dich ab jetzt mit dem Anmeldelink an: Gib auf der Anmeldeseite diese E-Mail-Adresse ein, dann bekommst du den Link.\n\n{link}\n",
	},
	FrCH: {
		NoticeTopicLanguage:    "Langue",
		NoticeLanguageOff:      "{before} n’est plus proposé. Ta langue est maintenant {after}.",
		NoticeTopicProvider:    "Connexion avec {provider}",
		NoticeProviderOff:      "Est désactivée. Connecte-toi avec le lien de connexion par e-mail.",
		MailProviderOffSubject: "La connexion avec {provider} est désactivée",
		MailProviderOffBody: "Bonjour {first_name}\n\n" +
			"{school} a désactivé la connexion avec {provider}. Ton compte reste tel quel.\n\n" +
			"Connecte-toi désormais avec le lien de connexion: saisis cette adresse e-mail sur la page de connexion et tu recevras le lien.\n\n{link}\n",
	},
	ItCH: {
		NoticeTopicLanguage:    "Lingua",
		NoticeLanguageOff:      "{before} non è più disponibile. La tua lingua ora è {after}.",
		NoticeTopicProvider:    "Accesso con {provider}",
		NoticeProviderOff:      "È disattivato. Accedi con il link di accesso via e-mail.",
		MailProviderOffSubject: "L’accesso con {provider} è disattivato",
		MailProviderOffBody: "Ciao {first_name}\n\n" +
			"{school} ha disattivato l’accesso con {provider}. Il tuo account resta com’è.\n\n" +
			"D’ora in poi accedi con il link di accesso: inserisci questo indirizzo e-mail nella pagina di accesso e riceverai il link.\n\n{link}\n",
	},
	En: {
		NoticeTopicLanguage:    "Language",
		NoticeLanguageOff:      "{before} is no longer offered. Your language is now {after}.",
		NoticeTopicProvider:    "Sign-in with {provider}",
		NoticeProviderOff:      "Is switched off. Sign in with the sign-in link by email.",
		MailProviderOffSubject: "The sign-in with {provider} is switched off",
		MailProviderOffBody: "Hello {first_name}\n\n" +
			"{school} switched off the sign-in with {provider}. Your account stays as it is.\n\n" +
			"From now on, sign in with the sign-in link: enter this email address on the sign-in page and you will get the link.\n\n{link}\n",
	},
}
