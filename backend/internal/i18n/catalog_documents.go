package i18n

// The documents of the school (REQ-CUST-GOV-086 to -089): {student} is the child. No text names a kind of document.
const (
	NoticeTopicDocuments         Key = "notice.topic.documents"
	NoticeSchoolDocumentSent     Key = "notice.documents.sent"
	NoticeSchoolDocumentReturned Key = "notice.documents.returned"
	NoticeSchoolDocumentRemoved  Key = "notice.documents.removed"
	NoticeSchoolDocumentLetter   Key = "notice.documents.letter"
	NoticeSchoolDocumentReminder Key = "notice.documents.reminder"
	NoticeSchoolDocumentExpires  Key = "notice.documents.expires"
	NoticeSchoolDocumentDue      Key = "notice.documents.due"
	NoticeSchoolDocumentOverdue  Key = "notice.documents.overdue"
	NoticeSchoolDocumentEnding   Key = "notice.documents.ending"
	DocumentsTitle               Key = "documents.title"
	DocumentsFile                Key = "documents.file"
	DocumentsHeadName            Key = "documents.head.name"
	DocumentsHeadStatus          Key = "documents.head.status"
	DocumentsHeadClass           Key = "documents.head.class"
	DocumentsFoot                Key = "documents.foot"
	DocumentsNone                Key = "documents.none"
	DocumentsMissing             Key = "documents.missing"
	DocumentsWaiting             Key = "documents.waiting"
	DocumentsFiled               Key = "documents.filed"
	DocumentsNotNeeded           Key = "documents.not_needed"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func documentCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicDocuments:         "Dokumente",
			NoticeSchoolDocumentSent:     "Die Familie von {student} hat ein Dokument geschickt. Bitte prüfen.",
			NoticeSchoolDocumentReturned: "Ein Dokument von {student} ist zurück. Bei den Dokumenten steht, was fehlt.",
			NoticeSchoolDocumentRemoved:  "Die Schule hat ein Dokument gelöscht, das du für {student} geschickt hast.",
			NoticeSchoolDocumentLetter:   "Die Schule braucht ein Dokument für {student}.",
			NoticeSchoolDocumentReminder: "Für {student} fehlt noch ein Dokument.",
			NoticeSchoolDocumentExpires:  "Ein Dokument von {student} läuft bald ab. Bitte schickt der Schule ein neues.",
			NoticeSchoolDocumentDue:      "Heute ist ein Schreiben zu einem Dokument fällig. Ein Klick verschickt es an alle, bei denen es fehlt.",
			NoticeSchoolDocumentOverdue:  "Die Frist für ein Dokument ist vorbei. Die Liste zeigt, wo es noch fehlt.",
			NoticeSchoolDocumentEnding:   "Dokumente laufen bald ab. Die Liste zeigt, welche.",
			DocumentsTitle:               "Was fehlt noch?",
			DocumentsFile:                "dokumente",
			DocumentsHeadName:            "Name",
			DocumentsHeadStatus:          "Dokumente",
			DocumentsHeadClass:           "Klasse",
			DocumentsFoot:                "Vertraulich. Nur für die Schulleitung und das Sekretariat.",
			DocumentsNone:                "nicht vorhanden",
			DocumentsMissing:             "fehlt noch",
			DocumentsWaiting:             "wartet auf Prüfung",
			DocumentsFiled:               "abgegeben",
			DocumentsNotNeeded:           "nicht nötig",
		},
		FrCH: {
			NoticeTopicDocuments:         "Documents",
			NoticeSchoolDocumentSent:     "La famille de {student} a envoyé un document. Merci de le vérifier.",
			NoticeSchoolDocumentReturned: "Un document de {student} vous est renvoyé. La page des documents indique ce qui manque.",
			NoticeSchoolDocumentRemoved:  "L'école a supprimé un document que tu avais envoyé pour {student}.",
			NoticeSchoolDocumentLetter:   "L'école a besoin d'un document pour {student}.",
			NoticeSchoolDocumentReminder: "Il manque encore un document pour {student}.",
			NoticeSchoolDocumentExpires:  "Un document de {student} arrive bientôt à échéance. Merci d'en envoyer un nouveau à l'école.",
			NoticeSchoolDocumentDue:      "Une lettre concernant un document est à envoyer aujourd'hui. Un clic l'envoie à tous ceux pour qui il manque.",
			NoticeSchoolDocumentOverdue:  "Le délai pour un document est écoulé. La liste montre où il manque encore.",
			NoticeSchoolDocumentEnding:   "Des documents arrivent bientôt à échéance. La liste montre lesquels.",
			DocumentsTitle:               "Que manque-t-il encore?",
			DocumentsFile:                "documents",
			DocumentsHeadName:            "Nom",
			DocumentsHeadStatus:          "Documents",
			DocumentsHeadClass:           "Classe",
			DocumentsFoot:                "Confidentiel. Réservé à la direction et au secrétariat.",
			DocumentsNone:                "pas de document",
			DocumentsMissing:             "manque encore",
			DocumentsWaiting:             "à vérifier",
			DocumentsFiled:               "remis",
			DocumentsNotNeeded:           "pas nécessaire",
		},
		ItCH: {
			NoticeTopicDocuments:         "Documenti",
			NoticeSchoolDocumentSent:     "La famiglia di {student} ha inviato un documento. Da verificare.",
			NoticeSchoolDocumentReturned: "Un documento di {student} è stato rinviato. Nella pagina dei documenti è indicato che cosa manca.",
			NoticeSchoolDocumentRemoved:  "La scuola ha eliminato un documento che avevi inviato per {student}.",
			NoticeSchoolDocumentLetter:   "La scuola ha bisogno di un documento per {student}.",
			NoticeSchoolDocumentReminder: "Manca ancora un documento per {student}.",
			NoticeSchoolDocumentExpires:  "Un documento di {student} sta per scadere. Inviatene uno nuovo alla scuola.",
			NoticeSchoolDocumentDue:      "Oggi va inviata una lettera su un documento. Un clic la invia a tutti coloro ai quali manca.",
			NoticeSchoolDocumentOverdue:  "Il termine per un documento è scaduto. L'elenco mostra dove manca ancora.",
			NoticeSchoolDocumentEnding:   "Alcuni documenti stanno per scadere. L'elenco mostra quali.",
			DocumentsTitle:               "Che cosa manca ancora?",
			DocumentsFile:                "documenti",
			DocumentsHeadName:            "Nome",
			DocumentsHeadStatus:          "Documenti",
			DocumentsHeadClass:           "Classe",
			DocumentsFoot:                "Confidenziale. Solo per la direzione e il segretariato.",
			DocumentsNone:                "nessun documento",
			DocumentsMissing:             "manca ancora",
			DocumentsWaiting:             "da verificare",
			DocumentsFiled:               "consegnato",
			DocumentsNotNeeded:           "non necessario",
		},
		En: {
			NoticeTopicDocuments:         "Documents",
			NoticeSchoolDocumentSent:     "The family of {student} sent a document. Please check it.",
			NoticeSchoolDocumentReturned: "A document of {student} was sent back. The documents page says what is missing.",
			NoticeSchoolDocumentRemoved:  "The school deleted a document that you sent for {student}.",
			NoticeSchoolDocumentLetter:   "The school needs a document for {student}.",
			NoticeSchoolDocumentReminder: "A document is still missing for {student}.",
			NoticeSchoolDocumentExpires:  "A document of {student} runs out soon. Please send the school a new one.",
			NoticeSchoolDocumentDue:      "A letter about a document is due today. One click sends it to everybody it is missing from.",
			NoticeSchoolDocumentOverdue:  "The deadline for a document is over. The list shows where it is still missing.",
			NoticeSchoolDocumentEnding:   "Documents run out soon. The list shows which.",
			DocumentsTitle:               "What is still missing?",
			DocumentsFile:                "documents",
			DocumentsHeadName:            "Name",
			DocumentsHeadStatus:          "Documents",
			DocumentsHeadClass:           "Class",
			DocumentsFoot:                "Confidential. For the school leadership and the office only.",
			DocumentsNone:                "none",
			DocumentsMissing:             "still missing",
			DocumentsWaiting:             "waiting to be checked",
			DocumentsFiled:               "handed in",
			DocumentsNotNeeded:           "not needed",
		},
	}
}
