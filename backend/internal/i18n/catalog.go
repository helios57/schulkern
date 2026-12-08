package i18n

// The keys of the emails.
const (
	// MailMagicLinkSubject takes {school}.
	MailMagicLinkSubject Key = "mail.magic_link.subject"
	// MailMagicLinkBody takes {first_name}, {school} and {link}.
	MailMagicLinkBody Key = "mail.magic_link.body"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var catalogs = map[Locale]map[Key]string{
	DeCH: {
		MailMagicLinkSubject: "Dein Anmeldelink für {school}",
		MailMagicLinkBody: "Hallo {first_name}\n\n" +
			"Mit diesem Link meldest du dich bei {school} an:\n\n" +
			"{link}\n\n" +
			"Der Link ist 10 Minuten gültig und funktioniert einmal. Angemeldet wird das Gerät, auf dem du ihn öffnest.\n\n" +
			"Hast du keinen Link angefordert? Dann lösche diese E-Mail. Ohne deinen Klick passiert nichts.\n\n" +
			"{school}\n",
	},
	FrCH: {
		MailMagicLinkSubject: "Ton lien de connexion pour {school}",
		MailMagicLinkBody: "Bonjour {first_name}\n\n" +
			"Avec ce lien, tu te connectes à {school} :\n\n" +
			"{link}\n\n" +
			"Le lien est valable 10 minutes et ne fonctionne qu’une fois. C’est l’appareil sur lequel tu l’ouvres qui est connecté.\n\n" +
			"Tu n’as pas demandé de lien ? Supprime cet e-mail. Sans ton clic, rien ne se passe.\n\n" +
			"{school}\n",
	},
	ItCH: {
		MailMagicLinkSubject: "Il tuo link di accesso per {school}",
		MailMagicLinkBody: "Ciao {first_name}\n\n" +
			"Con questo link accedi a {school}:\n\n" +
			"{link}\n\n" +
			"Il link è valido 10 minuti e funziona una sola volta. Viene connesso il dispositivo su cui lo apri.\n\n" +
			"Non hai richiesto un link? Elimina questa e-mail. Senza il tuo clic non succede nulla.\n\n" +
			"{school}\n",
	},
	En: {
		MailMagicLinkSubject: "Your sign-in link for {school}",
		MailMagicLinkBody: "Hello {first_name}\n\n" +
			"Use this link to sign in to {school}:\n\n" +
			"{link}\n\n" +
			"The link is valid for 10 minutes and works once. The device on which you open it is signed in.\n\n" +
			"Did you not ask for a link? Delete this email. Nothing happens without your click.\n\n" +
			"{school}\n",
	},
}
