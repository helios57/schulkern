package i18n

// The texts of the notices of the feature health and of the alarms about sealed data and the access log (milestone 6A; REQ-CUST-GOV-004, REQ-TECH-OPS-005).
const (
	// NoticeTopicImportant is all that an email about an emergency or a to-do says.
	NoticeTopicImportant Key = "notice.topic.important"
	NoticeTopicHealth    Key = "notice.topic.health"
	// NoticeFlagOpened takes {student}, NoticeFlagClosed {first_name}, NoticeEmergency {time}, NoticeEmergencyFamily {first_name} and {time}.
	NoticeFlagOpened Key = "notice.health.flag_opened"
	NoticeFlagClosed Key = "notice.health.flag_closed"
	// NoticeConsentGiven, NoticeConsentRevoked and NoticeConsentAsked tell a student what a guardian did about the consent to her health data.
	NoticeConsentGiven   Key = "notice.health.consent_given"
	NoticeConsentRevoked Key = "notice.health.consent_revoked"
	NoticeConsentAsked   Key = "notice.health.consent_asked"
	// NoticeStudentDecides and NoticeParentsDecide tell a student and her guardians whether she decides about her health data too,
	// after the school changed the grade.
	NoticeStudentDecides  Key = "notice.health.student_decides"
	NoticeParentsDecide   Key = "notice.health.parents_decide"
	NoticeEmergency       Key = "notice.health.emergency"
	NoticeEmergencyFamily Key = "notice.health.emergency_family"
	// NoticeImportantChanged and NoticeImportantReported take {student}, NoticeImportantDeclined {first_name}: never what the information says.
	NoticeImportantChanged  Key = "notice.health.important_changed"
	NoticeImportantReported Key = "notice.health.important_reported"
	NoticeImportantDeclined Key = "notice.health.important_declined"
	// NoticeDiagnosisChanged and NoticeDocumentRemoved take {first_name}, NoticeDocumentSent {student}: never that it is about a diagnosis.
	NoticeDiagnosisChanged Key = "notice.health.diagnosis_changed"
	NoticeDocumentSent     Key = "notice.health.document_sent"
	NoticeDocumentRemoved  Key = "notice.health.document_removed"
	// The printed list of the diagnoses: DiagnosesTitleAt takes {places}, DiagnosesWithout {names}, DiagnosesFoot {date}.
	DiagnosesTitle      Key = "health.diagnoses.title"
	DiagnosesTitleAt    Key = "health.diagnoses.title_at"
	DiagnosesFile       Key = "health.diagnoses.file"
	DiagnosesName       Key = "health.diagnoses.name"
	DiagnosesText       Key = "health.diagnoses.text"
	DiagnosesHandedIn   Key = "health.diagnoses.handed_in"
	DiagnosesYes        Key = "health.diagnoses.yes"
	DiagnosesNo         Key = "health.diagnoses.no"
	DiagnosesUnreadable Key = "health.diagnoses.unreadable"
	DiagnosesWithout    Key = "health.diagnoses.without"
	DiagnosesFoot       Key = "health.diagnoses.foot"
	// MailAlertSubject and MailAlertBody are the alarm for the data protection officer; they take {first_name}, {problem} and {entry}, the sentence of MailAlertEntry or nothing.
	MailAlertSubject Key = "mail.alert.subject"
	MailAlertBody    Key = "mail.alert.body"
	// MailAlertEntry says where the entry of the access log stands; it takes {entry} and is left out for an alarm without one.
	MailAlertEntry Key = "mail.alert.entry"
	// AlertValue, AlertKey and AlertChain are the {problem}.
	AlertValue Key = "alert.value"
	AlertKey   Key = "alert.key"
	AlertChain Key = "alert.chain"
	// AlertSettled is the {problem} of an incident that the operator closed.
	AlertSettled Key = "alert.settled"
	// AlertRestored is the {problem} of a log that came back from a backup; a line with who, which backup and which numbers follows.
	AlertRestored Key = "alert.restored"
	// AlertLog is the {problem} of a log that is gone.
	AlertLog Key = "alert.log"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func healthCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeImportantChanged:  "Die wichtigen Infos von {student} wurden geändert",
			NoticeImportantReported: "Zu den wichtigen Infos von {student} ist eine Änderung gemeldet. Bitte prüfen",
			NoticeImportantDeclined: "Die Schule hat deine Änderung bei den wichtigen Infos von {first_name} nicht übernommen. Bitte ruf im Sekretariat an",
			NoticeDiagnosisChanged:  "Bei {first_name} wurde eine Angabe geändert. Bitte hier ansehen",
			NoticeDocumentSent:      "Zu {student} ist ein Dokument eingetroffen. Bitte prüfen",
			NoticeDocumentRemoved:   "Die Schule hat ein Dokument gelöscht, das du zu {first_name} hochgeladen hast",
			DiagnosesTitle:          "Diagnosen Schüler:innen",
			DiagnosesTitleAt:        "Diagnosen Schüler:innen – {places}",
			DiagnosesFile:           "diagnosen",
			DiagnosesName:           "Name",
			DiagnosesText:           "Diagnosen",
			DiagnosesHandedIn:       "Dokumente abgegeben",
			DiagnosesYes:            "Ja",
			DiagnosesNo:             "Nein",
			DiagnosesUnreadable:     "Der Text lässt sich zurzeit nicht öffnen.",
			DiagnosesWithout:        "Nicht auf dieser Liste: {names}, weil du über das eigene Kind hier nichts liest.",
			DiagnosesFoot:           "Vertraulich: Gesundheitsdaten. Nicht liegen lassen, nicht aufhängen. Gedruckt am {date}.",
			MailAlertEntry:          "Du findest es unter «Zugriffe», Eintrag {entry}.",
			AlertRestored:           "Der Betrieb hat das Zugriffsprotokoll aus einer Sicherung zurückgeholt. Was nach der Sicherung eingetragen wurde, fehlt. Wer es war, die Sicherung und die fehlenden Einträge:",
			AlertSettled:            "Der Betrieb hat einen Vorfall am Zugriffsprotokoll abgeschlossen. Der Eintrag nennt die betroffenen Einträge, wer es war und warum.",
			NoticeStudentDecides:    "{student} darf jetzt über die eigenen Gesundheitsangaben selbst entscheiden. Die Eltern können sie weiterhin ändern",
			NoticeParentsDecide:     "Über die Gesundheitsangaben von {student} entscheiden jetzt nur noch die Eltern. {first_name} kann sie weiterhin lesen",
			AlertLog:                "Das Zugriffsprotokoll fehlt in der Datenbank. Die Sicherungen enthalten es.",
			NoticeConsentGiven:      "Die Einwilligung für deine Gesundheitsangaben ist erteilt", NoticeConsentRevoked: "Die Einwilligung für deine Gesundheitsangaben ist zurückgezogen",
			NoticeConsentAsked:   "Bitte gib die Einwilligung für deine Gesundheitsangaben wieder",
			NoticeTopicImportant: "Wichtige Mitteilung", NoticeTopicHealth: "Gesundheit und Notfall",
			NoticeFlagOpened:      "Bitte mit den Eltern von {student} sprechen",
			NoticeFlagClosed:      "Der Hinweis zu {first_name} ist nach dem Gespräch mit der Schulleitung entfernt",
			NoticeEmergency:       "Um {time} wurde im Notfall eine Notfallkarte geöffnet. Bitte nachfragen",
			NoticeEmergencyFamily: "Für {first_name} wurde um {time} die Notfallkarte geöffnet. Die Schule ruft dich an",
			MailAlertSubject:      "Schulkern: Alarm des Zugriffsprotokolls",
			MailAlertBody: "Guten Tag {first_name}\n\n{problem}\n\n{entry}Der Betrieb der Schule hat dieselbe Mitteilung. " +
				"Diese E-Mail nennt kein Kind und keine Gesundheitsangabe.\n",
			AlertValue: "Eine gespeicherte Angabe gehört nicht zu der Person oder dem Feld, bei der oder dem sie steht, oder sie ist beschädigt. Sie wurde nicht angezeigt.",
			AlertKey:   "Der Schlüssel einer gespeicherten Angabe fehlt auf dem Server. Sie ist nicht gelöscht und wieder lesbar, sobald der Betrieb den Schlüssel einträgt.",
			AlertChain: "Die Prüfkette des Zugriffsprotokolls ist gebrochen: Ein Eintrag wurde ausserhalb der App verändert oder entfernt.",
		},
		FrCH: {
			NoticeImportantChanged:  "Les informations importantes de {student} ont été modifiées",
			NoticeImportantReported: "Une modification des informations importantes de {student} a été annoncée. À vérifier",
			NoticeImportantDeclined: "L'école n'a pas repris ta modification des informations importantes de {first_name}. Appelle le secrétariat",
			NoticeDiagnosisChanged:  "Une indication concernant {first_name} a été modifiée. À consulter ici",
			NoticeDocumentSent:      "Un document concernant {student} est arrivé. À vérifier",
			NoticeDocumentRemoved:   "L'école a supprimé un document que tu as envoyé pour {first_name}",
			DiagnosesTitle:          "Diagnostics des élèves",
			DiagnosesTitleAt:        "Diagnostics des élèves – {places}",
			DiagnosesFile:           "diagnostics",
			DiagnosesName:           "Nom",
			DiagnosesText:           "Diagnostics",
			DiagnosesHandedIn:       "Documents remis",
			DiagnosesYes:            "Oui",
			DiagnosesNo:             "Non",
			DiagnosesUnreadable:     "Le texte ne peut pas être ouvert pour le moment.",
			DiagnosesWithout:        "Pas sur cette liste : {names}, car tu ne lis rien ici sur ton propre enfant.",
			DiagnosesFoot:           "Confidentiel : données de santé. Ne pas laisser traîner, ne pas afficher. Imprimé le {date}.",
			MailAlertEntry:          "Tu le trouves sous « Accès », entrée {entry}.",
			AlertRestored:           "L'exploitation a repris le journal des accès d'une sauvegarde. Ce qui a été inscrit après la sauvegarde manque. Qui l'a fait, la sauvegarde et les entrées manquantes :",
			AlertSettled:            "L'exploitation a clos un incident du journal des accès. L'entrée indique les entrées concernées, qui l'a fait et pourquoi.",
			NoticeStudentDecides:    "{student} peut désormais décider de ses propres données de santé. Les parents peuvent toujours les modifier",
			NoticeParentsDecide:     "Seuls les parents décident désormais des données de santé de {student}. {first_name} peut toujours les lire",
			AlertLog:                "Le journal des accès manque dans la base de données. Les sauvegardes le contiennent.",
			NoticeConsentGiven:      "Le consentement pour tes données de santé est donné", NoticeConsentRevoked: "Le consentement pour tes données de santé est retiré",
			NoticeConsentAsked:   "Merci de redonner le consentement pour tes données de santé",
			NoticeTopicImportant: "Message important", NoticeTopicHealth: "Santé et urgence",
			NoticeFlagOpened:      "Veuillez parler avec les parents de {student}",
			NoticeFlagClosed:      "L'indication concernant {first_name} est retirée après l'entretien avec la direction",
			NoticeEmergency:       "À {time}, une fiche d'urgence a été ouverte lors d'une urgence. Veuillez vous renseigner",
			NoticeEmergencyFamily: "La fiche d'urgence de {first_name} a été ouverte à {time}. L'école t'appelle",
			MailAlertSubject:      "Schulkern : alerte du journal des accès",
			MailAlertBody: "Bonjour {first_name}\n\n{problem}\n\n{entry}L'exploitation de l'école a reçu le même message. " +
				"Cet e-mail ne nomme aucun enfant ni aucune donnée de santé.\n",
			AlertValue: "Une donnée enregistrée n'appartient pas à la personne ou au champ où elle se trouve, ou elle est endommagée. Elle n'a pas été affichée.",
			AlertKey:   "La clé d'une donnée enregistrée manque sur le serveur. La donnée n'est pas effacée et sera de nouveau lisible dès que l'exploitation aura remis la clé.",
			AlertChain: "La chaîne de contrôle du journal des accès est rompue : une entrée a été modifiée ou supprimée en dehors de l'application.",
		},
		ItCH: {
			NoticeImportantChanged:  "Le informazioni importanti di {student} sono state modificate",
			NoticeImportantReported: "È stata segnalata una modifica delle informazioni importanti di {student}. Da verificare",
			NoticeImportantDeclined: "La scuola non ha ripreso la tua modifica delle informazioni importanti di {first_name}. Chiama la segreteria",
			NoticeDiagnosisChanged:  "Un'indicazione su {first_name} è stata modificata. Da vedere qui",
			NoticeDocumentSent:      "È arrivato un documento su {student}. Da verificare",
			NoticeDocumentRemoved:   "La scuola ha eliminato un documento che hai caricato per {first_name}",
			DiagnosesTitle:          "Diagnosi degli allievi",
			DiagnosesTitleAt:        "Diagnosi degli allievi – {places}",
			DiagnosesFile:           "diagnosi",
			DiagnosesName:           "Nome",
			DiagnosesText:           "Diagnosi",
			DiagnosesHandedIn:       "Documenti consegnati",
			DiagnosesYes:            "Sì",
			DiagnosesNo:             "No",
			DiagnosesUnreadable:     "Al momento il testo non si apre.",
			DiagnosesWithout:        "Non in questo elenco: {names}, perché qui non leggi nulla sul tuo bambino.",
			DiagnosesFoot:           "Riservato: dati sanitari. Non lasciare in giro, non appendere. Stampato il {date}.",
			MailAlertEntry:          "Lo trovi in «Accessi», voce {entry}.",
			AlertRestored:           "La gestione tecnica ha ripreso il registro degli accessi da un backup. Ciò che è stato registrato dopo il backup manca. Chi è stato, il backup e le voci mancanti:",
			AlertSettled:            "La gestione tecnica ha chiuso un incidente del registro degli accessi. La voce indica le voci interessate, chi è stato e perché.",
			NoticeStudentDecides:    "{student} ora può decidere sui propri dati sulla salute. I genitori possono ancora modificarli",
			NoticeParentsDecide:     "Sui dati sulla salute di {student} ora decidono solo i genitori. {first_name} può ancora leggerli",
			AlertLog:                "Il registro degli accessi manca nella banca dati. I backup lo contengono.",
			NoticeConsentGiven:      "Il consenso per i tuoi dati sulla salute è dato", NoticeConsentRevoked: "Il consenso per i tuoi dati sulla salute è ritirato",
			NoticeConsentAsked:   "Per favore ridai il consenso per i tuoi dati sulla salute",
			NoticeTopicImportant: "Messaggio importante", NoticeTopicHealth: "Salute ed emergenza",
			NoticeFlagOpened:      "Si prega di parlare con i genitori di {student}",
			NoticeFlagClosed:      "L'indicazione su {first_name} è stata tolta dopo il colloquio con la direzione",
			NoticeEmergency:       "Alle {time} è stata aperta una scheda d'emergenza durante un'emergenza. Si prega di informarsi",
			NoticeEmergencyFamily: "La scheda d'emergenza di {first_name} è stata aperta alle {time}. La scuola ti chiama",
			MailAlertSubject:      "Schulkern: allarme del registro degli accessi",
			MailAlertBody: "Buongiorno {first_name}\n\n{problem}\n\n{entry}La gestione tecnica della scuola ha ricevuto lo stesso messaggio. " +
				"Questa e-mail non nomina nessun bambino e nessun dato sulla salute.\n",
			AlertValue: "Un dato salvato non appartiene alla persona o al campo in cui si trova, oppure è danneggiato. Non è stato mostrato.",
			AlertKey:   "La chiave di un dato salvato manca sul server. Il dato non è cancellato e sarà di nuovo leggibile appena la gestione tecnica rimette la chiave.",
			AlertChain: "La catena di controllo del registro degli accessi è interrotta: una voce è stata modificata o tolta al di fuori dell'app.",
		},
		En: {
			NoticeImportantChanged:  "The important information about {student} was changed",
			NoticeImportantReported: "A change of the important information about {student} was reported. Please check it",
			NoticeImportantDeclined: "The school did not take over your change of the important information about {first_name}. Please call the office",
			NoticeDiagnosisChanged:  "Something about {first_name} was changed. Please look at it here",
			NoticeDocumentSent:      "A document about {student} has arrived. Please check it",
			NoticeDocumentRemoved:   "The school deleted a document that you uploaded about {first_name}",
			DiagnosesTitle:          "Diagnoses of the students",
			DiagnosesTitleAt:        "Diagnoses of the students – {places}",
			DiagnosesFile:           "diagnoses",
			DiagnosesName:           "Name",
			DiagnosesText:           "Diagnoses",
			DiagnosesHandedIn:       "Documents handed in",
			DiagnosesYes:            "Yes",
			DiagnosesNo:             "No",
			DiagnosesUnreadable:     "The text cannot be opened right now.",
			DiagnosesWithout:        "Not on this list: {names}, because you read nothing here about your own child.",
			DiagnosesFoot:           "Confidential: health data. Do not leave it lying around, do not hang it up. Printed on {date}.",
			MailAlertEntry:          "You find it under \"Accesses\", entry {entry}.",
			AlertRestored:           "The operator brought the access log back from a backup. What was written after the backup is missing. Who did it, the backup and the missing entries:",
			AlertSettled:            "The operator closed an incident of the access log. The entry names the entries concerned, who did it and why.",
			NoticeStudentDecides:    "{student} may now decide about the own health details. The parents can still change them",
			NoticeParentsDecide:     "Only the parents now decide about the health details of {student}. {first_name} can still read them",
			AlertLog:                "The access log is missing from the database. The backups hold it.",
			NoticeConsentGiven:      "The consent for your health details is given", NoticeConsentRevoked: "The consent for your health details is withdrawn",
			NoticeConsentAsked:   "Please give the consent for your health details again",
			NoticeTopicImportant: "Important message", NoticeTopicHealth: "Health and emergency",
			NoticeFlagOpened:      "Please talk to the parents of {student}",
			NoticeFlagClosed:      "The hint about {first_name} was removed after the talk with the school's leadership",
			NoticeEmergency:       "At {time} an emergency card was opened in an emergency. Please ask",
			NoticeEmergencyFamily: "The emergency card of {first_name} was opened at {time}. The school is calling you",
			MailAlertSubject:      "Schulkern: alarm of the access log",
			MailAlertBody: "Hello {first_name}\n\n{problem}\n\n{entry}The school's operator got the same message. " +
				"This email names no child and no health detail.\n",
			AlertValue: "A stored value does not belong to the person or the field it stands in, or it is damaged. It was not shown.",
			AlertKey:   "The key of a stored value is missing on the server. The value is not deleted and can be read again once the operator puts the key back.",
			AlertChain: "The hash chain of the access log is broken: an entry was changed or removed outside the app.",
		},
	}
}
