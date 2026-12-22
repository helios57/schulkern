package i18n

// The emails of account security (slice 1C.3).
const (
	// MailSessionEndedSubject takes {school}; MailSessionEndedBody {first_name} and {school}: one of
	// her devices was signed out from the account page (UJ-11.S1).
	MailSessionEndedSubject Key = "mail.session_ended.subject"
	MailSessionEndedBody    Key = "mail.session_ended.body"
	// MailRecoveryLinkSubject takes {school}; MailRecoveryLinkBody {first_name}, {school} and {link}:
	// the recovery link of `schulkern recover-admin` (UJ-11.S16).
	MailRecoveryLinkSubject Key = "mail.recovery_link.subject"
	MailRecoveryLinkBody    Key = "mail.recovery_link.body"
	// MailAdminRecoveredSubject takes {school}; MailAdminRecoveredBody {first_name}, {school} and
	// {admin}: the DPO's email about an operator's recovery (UJ-11.S16).
	MailAdminRecoveredSubject Key = "mail.admin_recovered.subject"
	MailAdminRecoveredBody    Key = "mail.admin_recovered.body"
)

func init() {
	for locale, texts := range accountCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var accountCatalogs = map[Locale]map[Key]string{
	DeCH: {
		MailSessionEndedSubject: "Ein Gerät wurde abgemeldet",
		MailSessionEndedBody: "Hallo {first_name}\n\n" +
			"Auf deiner Kontoseite bei {school} wurde ein Gerät abgemeldet. Seine Sitzung ist beendet.\n\n" +
			"Warst du das nicht? Melde dich an und wähle unter Konto «Überall abmelden».\n\n" +
			"{school}\n",
		MailRecoveryLinkSubject: "Dein Konto bei {school} wiederherstellen",
		MailRecoveryLinkBody: "Hallo {first_name}\n\n" +
			"Dein Zugang zu {school} wurde zurückgesetzt: Alle Geräte sind abgemeldet, und dein zweiter Faktor gilt nicht mehr.\n\n" +
			"Mit diesem Link meldest du dich an:\n\n" +
			"{link}\n\n" +
			"Der Link ist 15 Minuten gültig und funktioniert einmal. Danach richtest du einen neuen zweiten Faktor ein; vorher funktioniert nichts.\n\n" +
			"Warst du das nicht? Melde es sofort dem Schulbüro.\n\n" +
			"{school}\n",
		MailAdminRecoveredSubject: "Konto der Schulleitung wiederhergestellt",
		MailAdminRecoveredBody: "Hallo {first_name}\n\n" +
			"Der Betrieb hat das Konto von {admin} bei {school} wiederhergestellt: Sitzungen und zweiter Faktor wurden widerrufen, ein Wiederherstellungslink ging an ihre Adresse.\n\n" +
			"Der Eintrag steht im Änderungsprotokoll.\n\n" +
			"{school}\n",
	},
	FrCH: {
		MailSessionEndedSubject: "Un appareil a été déconnecté",
		MailSessionEndedBody: "Bonjour {first_name}\n\n" +
			"Un appareil a été déconnecté depuis ta page de compte chez {school}. Sa session est terminée.\n\n" +
			"Ce n’était pas toi ? Connecte-toi et choisis « Se déconnecter partout » sous Compte.\n\n" +
			"{school}\n",
		MailRecoveryLinkSubject: "Récupérer ton compte chez {school}",
		MailRecoveryLinkBody: "Bonjour {first_name}\n\n" +
			"Ton accès à {school} a été réinitialisé : tous les appareils sont déconnectés et ton deuxième facteur n’est plus valable.\n\n" +
			"Avec ce lien, tu te connectes :\n\n" +
			"{link}\n\n" +
			"Le lien est valable 15 minutes et ne fonctionne qu’une fois. Ensuite, tu configures un nouveau deuxième facteur ; avant cela, rien ne fonctionne.\n\n" +
			"Ce n’était pas toi ? Préviens tout de suite le secrétariat.\n\n" +
			"{school}\n",
		MailAdminRecoveredSubject: "Compte de la direction récupéré",
		MailAdminRecoveredBody: "Bonjour {first_name}\n\n" +
			"L’exploitation a récupéré le compte de {admin} chez {school} : les sessions et le deuxième facteur ont été révoqués, un lien de récupération a été envoyé à son adresse.\n\n" +
			"L’entrée figure dans le journal des modifications.\n\n" +
			"{school}\n",
	},
	ItCH: {
		MailSessionEndedSubject: "Un dispositivo è stato disconnesso",
		MailSessionEndedBody: "Ciao {first_name}\n\n" +
			"Dalla tua pagina dell’account presso {school} è stato disconnesso un dispositivo. La sua sessione è terminata.\n\n" +
			"Non sei stata/o tu? Accedi e scegli «Esci ovunque» sotto Account.\n\n" +
			"{school}\n",
		MailRecoveryLinkSubject: "Ripristina il tuo account presso {school}",
		MailRecoveryLinkBody: "Ciao {first_name}\n\n" +
			"Il tuo accesso a {school} è stato reimpostato: tutti i dispositivi sono disconnessi e il tuo secondo fattore non vale più.\n\n" +
			"Con questo link accedi:\n\n" +
			"{link}\n\n" +
			"Il link è valido 15 minuti e funziona una sola volta. Poi configuri un nuovo secondo fattore; prima non funziona nulla.\n\n" +
			"Non eri tu? Avvisa subito la segreteria.\n\n" +
			"{school}\n",
		MailAdminRecoveredSubject: "Account della direzione ripristinato",
		MailAdminRecoveredBody: "Ciao {first_name}\n\n" +
			"L’esercizio ha ripristinato l’account di {admin} presso {school}: sessioni e secondo fattore sono stati revocati, un link di ripristino è stato inviato al suo indirizzo.\n\n" +
			"La voce si trova nel registro delle modifiche.\n\n" +
			"{school}\n",
	},
	En: {
		MailSessionEndedSubject: "A device was signed out",
		MailSessionEndedBody: "Hello {first_name}\n\n" +
			"A device was signed out from your account page at {school}. Its session has ended.\n\n" +
			"Was this not you? Sign in and choose “Sign out everywhere” under Account.\n\n" +
			"{school}\n",
		MailRecoveryLinkSubject: "Recover your account at {school}",
		MailRecoveryLinkBody: "Hello {first_name}\n\n" +
			"Your access to {school} was reset: every device is signed out and your second factor no longer works.\n\n" +
			"Sign in with this link:\n\n" +
			"{link}\n\n" +
			"The link works for 15 minutes and only once. Then you set up a new second factor; nothing works before that.\n\n" +
			"Was that not you? Tell the school office right away.\n\n" +
			"{school}\n",
		MailAdminRecoveredSubject: "School leadership account recovered",
		MailAdminRecoveredBody: "Hello {first_name}\n\n" +
			"Operations recovered the account of {admin} at {school}: the sessions and the second factor were revoked, and a recovery link went to her address.\n\n" +
			"The entry is in the audit trail.\n\n" +
			"{school}\n",
	},
}
