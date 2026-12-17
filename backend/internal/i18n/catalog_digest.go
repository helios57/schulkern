package i18n

// The texts of the choice how a topic is mailed (slice 2E.3; REQ-CUST-COMM-011): the topic's name on the account page and the
// daily summary. The summary is neutral like every notice email: it counts the notices and names their topics, never a child, a
// module or a person.
const (
	// NoticeCategoryEpochs is the name of the topic of the epochs feature on the account page.
	NoticeCategoryEpochs Key = "notice.category.epochs"
	// MailDigestSubject takes {school}; MailDigestBody {first_name}, {school}, {count}, {lines} (one "- topic" line per notice) and {link}.
	MailDigestSubject Key = "mail.digest.subject"
	MailDigestBody    Key = "mail.digest.body"
)

func init() {
	for locale, texts := range digestCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var digestCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeCategoryEpochs: "Module und Einschreibung",
		MailDigestSubject:    "Zusammenfassung von {school}",
		MailDigestBody: "Hallo {first_name}\n\n" +
			"Bei {school} gibt es seit der letzten Zusammenfassung neue Mitteilungen für dich ({count}):\n\n" +
			"{lines}\n\n" +
			"Du liest sie nach der Anmeldung hier:\n\n" +
			"{link}\n\n" +
			"Im Konto wählst du, wie du informiert wirst.\n\n" +
			"{school}\n",
	},
	FrCH: {
		NoticeCategoryEpochs: "Modules et inscription",
		MailDigestSubject:    "Résumé de {school}",
		MailDigestBody: "Bonjour {first_name}\n\n" +
			"Depuis le dernier résumé, {school} a de nouveaux messages pour toi ({count}) :\n\n" +
			"{lines}\n\n" +
			"Tu les lis après la connexion ici :\n\n" +
			"{link}\n\n" +
			"Dans ton compte, tu choisis comment être informé.\n\n" +
			"{school}\n",
	},
	ItCH: {
		NoticeCategoryEpochs: "Moduli e iscrizione",
		MailDigestSubject:    "Riepilogo di {school}",
		MailDigestBody: "Ciao {first_name}\n\n" +
			"Dall'ultimo riepilogo {school} ha nuovi messaggi per te ({count}):\n\n" +
			"{lines}\n\n" +
			"Li leggi dopo l'accesso qui:\n\n" +
			"{link}\n\n" +
			"Nel tuo account scegli come essere informato.\n\n" +
			"{school}\n",
	},
	En: {
		NoticeCategoryEpochs: "Modules and enrolment",
		MailDigestSubject:    "Summary from {school}",
		MailDigestBody: "Hello {first_name}\n\n" +
			"Since the last summary, {school} has new messages for you ({count}):\n\n" +
			"{lines}\n\n" +
			"You read them after signing in here:\n\n" +
			"{link}\n\n" +
			"In your account you choose how you are informed.\n\n" +
			"{school}\n",
	},
}
