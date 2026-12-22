package i18n

// The emails of the passkeys (slice 5C.1, UJ-11.S18).
const (
	// MailPasskeyAddedSubject takes nothing; MailPasskeyAddedBody {first_name}, {school} and {link} (the login
	// page): a passkey now signs the person in. The passkey's own name is not in it.
	MailPasskeyAddedSubject Key = "mail.passkey_added.subject"
	MailPasskeyAddedBody    Key = "mail.passkey_added.body"
	// MailPasskeyRemovedSubject takes nothing; MailPasskeyRemovedBody {first_name}, {school} and {link}: a
	// passkey was removed from the account, and the other devices were signed out.
	MailPasskeyRemovedSubject Key = "mail.passkey_removed.subject"
	MailPasskeyRemovedBody    Key = "mail.passkey_removed.body"
)

func init() {
	for locale, texts := range passkeyCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var passkeyCatalogs = map[Locale]map[Key]string{
	DeCH: {
		MailPasskeyAddedSubject: "Neue Anmeldemethode: Passkey",
		MailPasskeyAddedBody: "Hallo {first_name}\n\n" +
			"Für dein Konto bei {school} ist jetzt ein Passkey gespeichert. Damit meldest du dich auf der Anmeldeseite an, ohne Passwort und Code:\n\n" +
			"{link}\n\n" +
			"Warst du das nicht? Melde dich an, entferne den Passkey unter «Konto» und melde es dem Schulbüro.\n\n" +
			"{school}\n",
		MailPasskeyRemovedSubject: "Anmeldemethode entfernt: Passkey",
		MailPasskeyRemovedBody: "Hallo {first_name}\n\n" +
			"Aus deinem Konto bei {school} wurde ein Passkey entfernt. Er gilt nicht mehr, und deine anderen Geräte sind abgemeldet. Mit dem Anmeldelink per E-Mail kommst du weiterhin hinein:\n\n" +
			"{link}\n\n" +
			"Warst du das nicht? Melde es sofort dem Schulbüro.\n\n" +
			"{school}\n",
	},
	FrCH: {
		MailPasskeyAddedSubject: "Nouvelle méthode de connexion : clé d’accès",
		MailPasskeyAddedBody: "Bonjour {first_name}\n\n" +
			"Une clé d’accès est maintenant enregistrée pour ton compte auprès de {school}. Elle te permet de te connecter sur la page de connexion, sans mot de passe ni code :\n\n" +
			"{link}\n\n" +
			"Ce n’était pas toi ? Connecte-toi, supprime la clé d’accès sous « Compte » et informe le secrétariat.\n\n" +
			"{school}\n",
		MailPasskeyRemovedSubject: "Méthode de connexion supprimée : clé d’accès",
		MailPasskeyRemovedBody: "Bonjour {first_name}\n\n" +
			"Une clé d’accès a été supprimée de ton compte auprès de {school}. Elle n’est plus valable, et tes autres appareils ont été déconnectés. Le lien de connexion par e-mail fonctionne toujours :\n\n" +
			"{link}\n\n" +
			"Ce n’était pas toi ? Informe tout de suite le secrétariat.\n\n" +
			"{school}\n",
	},
	ItCH: {
		MailPasskeyAddedSubject: "Nuovo metodo di accesso: passkey",
		MailPasskeyAddedBody: "Ciao {first_name}\n\n" +
			"Per il tuo conto presso {school} è ora salvata una passkey. Con essa accedi dalla pagina di accesso, senza password né codice:\n\n" +
			"{link}\n\n" +
			"Non sei stato tu? Accedi, rimuovi la passkey sotto «Conto» e avvisa la segreteria.\n\n" +
			"{school}\n",
		MailPasskeyRemovedSubject: "Metodo di accesso rimosso: passkey",
		MailPasskeyRemovedBody: "Ciao {first_name}\n\n" +
			"Una passkey è stata rimossa dal tuo conto presso {school}. Non è più valida e gli altri tuoi dispositivi sono stati disconnessi. Il link di accesso via e-mail funziona ancora:\n\n" +
			"{link}\n\n" +
			"Non sei stato tu? Avvisa subito la segreteria.\n\n" +
			"{school}\n",
	},
	En: {
		MailPasskeyAddedSubject: "New sign-in method: passkey",
		MailPasskeyAddedBody: "Hello {first_name}\n\n" +
			"A passkey is now saved for your account at {school}. With it you sign in on the sign-in page without a password or a code:\n\n" +
			"{link}\n\n" +
			"Was this not you? Sign in, remove the passkey under “Account” and tell the school office.\n\n" +
			"{school}\n",
		MailPasskeyRemovedSubject: "Sign-in method removed: passkey",
		MailPasskeyRemovedBody: "Hello {first_name}\n\n" +
			"A passkey was removed from your account at {school}. It no longer works, and your other devices have been signed out. The sign-in link by email still works:\n\n" +
			"{link}\n\n" +
			"Was this not you? Tell the school office right away.\n\n" +
			"{school}\n",
	},
}
