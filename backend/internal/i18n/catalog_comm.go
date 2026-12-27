package i18n

// The texts of the communication (feature comm, milestone 8A): the notices, the calendar entries and the list of registrations.
const (
	// NoticeTopicAnnouncement is the topic of the feature: the neutral email, the list and the account page.
	NoticeTopicAnnouncement Key = "notice.topic.announcement"
	// NoticeAnnouncementNew takes {title}, NoticeEventNew also {day}, NoticeEventRegister also {until}.
	NoticeAnnouncementNew Key = "notice.announcement.new"
	NoticeEventNew        Key = "notice.event.new"
	NoticeEventRegister   Key = "notice.event.register"
	// NoticeAnnouncementReminder takes {title}.
	NoticeAnnouncementReminder Key = "notice.announcement.reminder"
	// NoticeEventChanged takes {student}, {title} and {changes}; NoticeEventCancelled {student} and {title}.
	NoticeEventChanged   Key = "notice.event.changed"
	NoticeEventCancelled Key = "notice.event.cancelled"
	// NoticeLateAsked takes {requester}, {student} and {title}, NoticeLateAskedMessage also {message}.
	NoticeLateAsked        Key = "notice.event.late_asked"
	NoticeLateAskedMessage Key = "notice.event.late_asked_message"
	// NoticeLateApproved and NoticeLateDeclined take {decider}, {student}, {title} and {reason}.
	NoticeLateApproved Key = "notice.event.late_approved"
	NoticeLateDeclined Key = "notice.event.late_declined"

	// NoticeTopicConsent is the topic of the consents. The others take {student}, {child}, {audience} or {title}, {name} and {until}.
	NoticeTopicConsent       Key = "notice.topic.consent"
	NoticePhotoOffClass      Key = "notice.consent.off.class"
	NoticePhotoOffSchool     Key = "notice.consent.off.school"
	NoticePhotoOffSchoolOnly Key = "notice.consent.off.school_only"
	NoticePhotoOffPublic     Key = "notice.consent.off.public"
	NoticePhotoYes           Key = "notice.consent.photo.yes"
	NoticePhotoNo            Key = "notice.consent.photo.no"
	NoticePhotoAsk           Key = "notice.consent.photo.ask"
	// NoticePhoneEntry*: an entry of the phone list of the parents, for a child ({student}).
	NoticeTopicPhones       Key = "notice.topic.phones"
	NoticePhoneEntryNew     Key = "notice.phone_entry.new"
	NoticePhoneEntryChanged Key = "notice.phone_entry.changed"
	NoticePhoneEntryGone    Key = "notice.phone_entry.gone"
	NoticePhoneEntryStopped Key = "notice.phone_entry.stopped"
	NoticeFormYes           Key = "notice.consent.form.yes"
	NoticeFormNo            Key = "notice.consent.form.no"
	NoticeFormAgain         Key = "notice.consent.form.again"
	NoticeFormLate          Key = "notice.consent.form.late"
	NoticeFormWithdrawn     Key = "notice.consent.form.withdrawn"
	NoticeFormReminder      Key = "notice.consent.form.reminder"
	NoticeTakedown          Key = "notice.consent.takedown"
	// NoticeConsentNew takes {title} and {until}.
	NoticeConsentNew Key = "notice.consent.new"
	// The questions of a list of children to the parents take {title}, {until} and, for its owner, {n}.
	NoticeRequestNew       Key = "notice.request.new"
	NoticeRequestReminder  Key = "notice.request.reminder"
	NoticeRequestDeadline  Key = "notice.request.deadline"
	NoticeRequestFilled    Key = "notice.request.filled"
	NoticeRequestCancelled Key = "notice.request.cancelled"
	NoticeRequestHint      Key = "notice.request.hint"
	NoticeRequestHintPlain Key = "notice.request.hint_plain"
	NoticeTopicRequestHint Key = "notice.topic.request_hint"
	// NoticeTopicConference is the topic of the conferences with parents; their notices take {student}, {when} and {teacher}.
	NoticeTopicConference  Key = "notice.topic.conference"
	NoticeConferencesOpen  Key = "notice.conference.open"
	NoticeConferenceBooked Key = "notice.conference.booked"
	NoticeConferenceJoined Key = "notice.conference.joined"
	NoticeConferenceLeft   Key = "notice.conference.left"
	// NoticeConferenceMoved takes {student}, {teacher}, {before} and {after}.
	NoticeConferenceMoved Key = "notice.conference.moved"
	NoticeConferenceOff   Key = "notice.conference.off"
	// NoticeConferenceDayOff takes {teacher}, {when} and {which}; NoticeLateClosedLeft and -Right take {student} and {title}.
	NoticeConferenceDayOff  Key = "notice.conference.day_off"
	NoticeLateClosedLeft    Key = "notice.late.closed_left"
	NoticeLateClosedRight   Key = "notice.late.closed_right"
	NoticeConferenceEntered Key = "notice.conference.entered"

	// The columns and values of the list of registrations.
	RegistrationsFile    Key = "comm.registrations.file"
	RegistrationsName    Key = "comm.registrations.name"
	RegistrationsClass   Key = "comm.registrations.class"
	RegistrationsState   Key = "comm.registrations.state"
	RegistrationsBy      Key = "comm.registrations.by"
	RegistrationsAt      Key = "comm.registrations.at"
	RegistrationsReason  Key = "comm.registrations.reason"
	RegistrationsYes     Key = "comm.registrations.yes"
	RegistrationsNo      Key = "comm.registrations.no"
	RegistrationsComing  Key = "comm.registrations.coming"
	RegistrationsNot     Key = "comm.registrations.not_coming"
	RegistrationsOpen    Key = "comm.registrations.open"
	RegistrationsRequest Key = "comm.registrations.request"
)

// AnnouncementField is the name of a field of an announcement that was changed ("starts_at").
func AnnouncementField(field string) Key { return Key("comm.field." + field) }

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func commCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicAnnouncement:    "Mitteilungen der Schule",
			NoticeAnnouncementNew:      "Neue Mitteilung: «{title}»",
			NoticeAnnouncementReminder: "Erinnerung: «{title}» ist noch nicht gelesen.",
			NoticeEventNew:             "Neuer Anlass am {day}: «{title}»",
			NoticeEventRegister:        "Neuer Anlass am {day}: «{title}». Anmelden bis {until}.",
			NoticeEventChanged:         "{student}: «{title}» wurde geändert. {changes}",
			NoticeEventCancelled:       "{student}: «{title}» ist abgesagt.",
			NoticeTopicConsent:         "Einwilligung",
			NoticeConsentNew:           "Einwilligung nötig: «{title}», Antwort bis {until}.",
			NoticeRequestNew:           "Die Schule bittet um deine Antwort: «{title}», bis {until}.",
			NoticeRequestReminder:      "Erinnerung: Deine Antwort zu «{title}» fehlt noch. Bitte antworte bis {until}.",
			NoticeRequestDeadline:      "«{title}»: Du kannst neu bis {until} antworten. Deine Antwort fehlt noch.",
			NoticeRequestFilled:        "Die Schule hat zu «{title}» eine Antwort für euch eingetragen.",
			NoticeRequestCancelled:     "«{title}» ist zurückgezogen. Es braucht keine Antwort mehr.",
			NoticeRequestHint:          "«{title}»: Bis {until} fehlen noch Antworten ({n}).",
			NoticeRequestHintPlain:     "«{title}»: Bis {until} fehlen noch Antworten.",
			NoticeTopicRequestHint:     "Eigene Listen",
			NoticePhotoOffClass:        "Foto-Einwilligung für {student} («{audience}») gilt nicht: Fotos mit {student} in Mitteilungen an die Klasse sind in Schulkern ausgeblendet.",
			NoticePhotoOffSchool:       "Foto-Einwilligung für {student} («{audience}») gilt nicht: Fotos mit {student} in Mitteilungen an die Schule sind in Schulkern ausgeblendet.",
			NoticePhotoOffSchoolOnly:   "Foto-Einwilligung für {student} («{audience}») gilt nicht: Fotos mit {student} in Mitteilungen an die Schule sind in Schulkern ausgeblendet. Fotos in Mitteilungen an die Klasse bleiben, bis du auch diese Einwilligung widerrufst.",
			NoticePhotoOffPublic:       "Foto-Einwilligung für {student} («{audience}») gilt nicht: Die Schule veröffentlicht keine neuen Fotos und nimmt weg, was sie ausserhalb von Schulkern wegnehmen kann.",
			NoticePhotoYes:             "{name} hat für {student} in Fotos eingewilligt («{audience}»).",
			NoticePhotoNo:              "{name} hat für {student} nicht in Fotos eingewilligt («{audience}»). Das gilt, bis {name} es ändert.",
			NoticePhotoAsk:             "Die Schule hat geändert, wofür die Foto-Einwilligung gilt. Bitte entscheide für {student} neu.",
			NoticeTopicPhones:          "Telefonnummern zum Abmachen",
			NoticePhoneEntryNew:        "Für {student} steht eine neue Telefonnummer auf der Liste zum Abmachen. Du kannst sie jederzeit zurückziehen.",
			NoticePhoneEntryChanged:    "Eine Telefonnummer von {student} auf der Liste zum Abmachen wurde geändert.",
			NoticePhoneEntryGone:       "Eine Telefonnummer von {student} steht nicht mehr auf der Liste zum Abmachen.",
			NoticePhoneEntryStopped:    "Die Schule hat die Liste zum Abmachen geändert. Die Nummern von {student} stehen nicht mehr darauf. Gibt es die Liste noch, kannst du sie neu freigeben.",
			NoticeFormYes:              "{name} hat für {student} eingewilligt: «{title}».",
			NoticeFormNo:               "{name} hat für {student} nicht eingewilligt: «{title}». Das gilt, bis {name} es ändert.",
			NoticeFormAgain:            "«{title}» wurde geändert. Bitte antworte nochmals bis {until}: Die bisherige Antwort galt für die alte Fassung.",
			NoticeFormLate:             "{child}: Die Einwilligung zu «{title}» gilt nach der Frist nicht mehr.",
			NoticeTakedown:             "{child}: «Öffentlich» widerrufen. Bitte prüfe Website, Flyer und Zeitung.",
			NoticeFormWithdrawn:        "«{title}» ist zurückgezogen. Es braucht keine Antwort mehr.",
			NoticeFormReminder:         "Erinnerung: Deine Antwort zu «{title}» fehlt noch. Bitte antworte bis {until}.",
			NoticeTopicConference:      "Elterngespräch",
			NoticeConferencesOpen:      "Elterngespräche mit {teacher} am {when}: Die Termine sind aufgeschaltet.",
			NoticeConferenceBooked:     "Gespräch zu {student} am {when}: gebucht.",
			NoticeConferenceJoined:     "Gespräch zu {student} am {when}: Der andere Elternteil kommt auch.",
			NoticeConferenceLeft:       "Gespräch zu {student} am {when}: Ein Elternteil kommt nicht mehr, das Gespräch bleibt.",
			NoticeConferenceMoved:      "Gespräch zu {student} mit {teacher}: neu am {after} statt am {before}.",
			NoticeConferenceOff:        "Gespräch zu {student} mit {teacher} am {when}: abgesagt.",
			NoticeConferenceDayOff:     "Gespräche mit {teacher} am {when}: abgesagt ({which}).",
			NoticeLateClosedLeft:       "Deine Anfrage zu «{title}» ist geschlossen: {student} gehört nicht mehr zu den Empfängern.",
			NoticeLateClosedRight:      "Deine Anfrage zu «{title}» ist geschlossen: Du kannst {student} nicht mehr anmelden oder abmelden.",
			NoticeConferenceEntered:    "Gespräch zu {student} mit {teacher} am {when}: für dich eingetragen.",
			NoticeLateAsked:            "{requester} fragt nach der Anmeldefrist an: {student}, «{title}».",
			NoticeLateAskedMessage:     "{requester} fragt nach der Anmeldefrist an: {student}, «{title}». Nachricht: «{message}»",
			NoticeLateApproved:         "{decider} hat die Anfrage für {student} zu «{title}» angenommen. Begründung: «{reason}»",
			NoticeLateDeclined:         "{decider} hat die Anfrage für {student} zu «{title}» zurückgewiesen. Begründung: «{reason}»",

			RegistrationsFile: "Anmeldungen", RegistrationsName: "Kind", RegistrationsClass: "Klasse", RegistrationsState: "Stand",
			RegistrationsBy: "Von", RegistrationsAt: "Am", RegistrationsReason: "Ausnahme nach der Frist",
			RegistrationsYes: "Ja", RegistrationsNo: "Nein", RegistrationsComing: "Angemeldet", RegistrationsNot: "Kommt nicht",
			RegistrationsOpen: "Keine Antwort", RegistrationsRequest: "Anfrage nach der Frist",

			"comm.field.title": "Titel", "comm.field.text": "Text", "comm.field.day": "Datum", "comm.field.starts_at": "Beginn", "comm.field.ends_at": "Ende",
			"comm.field.place": "Treffpunkt", "comm.field.register_until": "Anmelden bis", "comm.field.attachments": "Anhänge",
			"comm.field.questions": "Fragen", "comm.field.registration": "Anmeldung",
		},
		FrCH: {
			NoticeTopicAnnouncement:    "Communications de l'école",
			NoticeAnnouncementNew:      "Nouvelle communication : « {title} »",
			NoticeAnnouncementReminder: "Rappel : « {title} » n'est pas encore lu.",
			NoticeEventNew:             "Nouvel événement le {day} : « {title} »",
			NoticeEventRegister:        "Nouvel événement le {day} : « {title} ». Inscription jusqu'au {until}.",
			NoticeEventChanged:         "{student} : « {title} » a été modifié. {changes}",
			NoticeEventCancelled:       "{student} : « {title} » est annulé.",
			NoticeTopicConsent:         "Consentement",
			NoticeConsentNew:           "Consentement demandé : « {title} », réponse jusqu'au {until}.",
			NoticeRequestNew:           "L'école demande ta réponse : « {title} », jusqu'au {until}.",
			NoticeRequestReminder:      "Rappel : ta réponse à « {title} » manque encore. Réponds jusqu'au {until}.",
			NoticeRequestDeadline:      "« {title} » : tu peux désormais répondre jusqu'au {until}. Ta réponse manque encore.",
			NoticeRequestFilled:        "L'école a inscrit une réponse pour vous à « {title} ».",
			NoticeRequestCancelled:     "« {title} » est retiré. Il ne faut plus répondre.",
			NoticeRequestHint:          "« {title} » : des réponses manquent encore jusqu'au {until} ({n}).",
			NoticeRequestHintPlain:     "« {title} » : des réponses manquent encore jusqu'au {until}.",
			NoticeTopicRequestHint:     "Listes personnelles",
			NoticePhotoOffClass:        "Le consentement photo pour {student} (« {audience} ») n'est pas valable : les photos avec {student} dans les messages à la classe sont masquées dans Schulkern.",
			NoticePhotoOffSchool:       "Le consentement photo pour {student} (« {audience} ») n'est pas valable : les photos avec {student} dans les messages à l'école sont masquées dans Schulkern.",
			NoticePhotoOffSchoolOnly:   "Le consentement photo pour {student} (« {audience} ») n'est pas valable : les photos avec {student} dans les messages à l'école sont masquées dans Schulkern. Celles des messages à la classe restent tant que tu ne révoques pas aussi ce consentement.",
			NoticePhotoOffPublic:       "Le consentement photo pour {student} (« {audience} ») n'est pas valable : l'école ne publie plus de nouvelles photos et retire ce qu'elle peut retirer hors de Schulkern.",
			NoticePhotoYes:             "{name} a consenti aux photos pour {student} (« {audience} »).",
			NoticePhotoNo:              "{name} n'a pas consenti aux photos pour {student} (« {audience} »). Cela vaut jusqu'à ce que {name} le modifie.",
			NoticePhotoAsk:             "L'école a modifié ce que couvre le consentement photo. Décide à nouveau pour {student}.",
			NoticeTopicPhones:          "Numéros pour se donner rendez-vous",
			NoticePhoneEntryNew:        "Un nouveau numéro de téléphone figure sur la liste pour {student}. Tu peux le retirer en tout temps.",
			NoticePhoneEntryChanged:    "Un numéro de téléphone de {student} sur la liste a été modifié.",
			NoticePhoneEntryGone:       "Un numéro de téléphone de {student} ne figure plus sur la liste.",
			NoticePhoneEntryStopped:    "L'école a changé la liste des numéros. Ceux de {student} n'y figurent plus. Si la liste existe encore, tu peux les autoriser à nouveau.",
			NoticeFormYes:              "{name} a consenti pour {student} : « {title} ».",
			NoticeFormNo:               "{name} n'a pas consenti pour {student} : « {title} ». Cela vaut jusqu'à ce que {name} le modifie.",
			NoticeFormAgain:            "« {title} » a été modifié. Réponds encore une fois jusqu'au {until} : la réponse donnée valait pour l'ancienne version.",
			NoticeFormLate:             "{child} : le consentement à « {title} » n'est plus valable après le délai.",
			NoticeTakedown:             "{child} : consentement public révoqué. Vérifie le site web, les dépliants et le journal.",
			NoticeFormWithdrawn:        "« {title} » est retiré. Il ne faut plus répondre.",
			NoticeFormReminder:         "Rappel : ta réponse à « {title} » manque encore. Réponds jusqu'au {until}.",
			NoticeTopicConference:      "Entretien avec les parents",
			NoticeConferencesOpen:      "Entretiens avec {teacher} le {when} : les rendez-vous sont ouverts.",
			NoticeConferenceBooked:     "Entretien pour {student} le {when} : réservé.",
			NoticeConferenceJoined:     "Entretien pour {student} le {when} : l'autre parent vient aussi.",
			NoticeConferenceLeft:       "Entretien pour {student} le {when} : un parent ne vient plus, l'entretien a lieu.",
			NoticeConferenceMoved:      "Entretien pour {student} avec {teacher} : désormais le {after} au lieu du {before}.",
			NoticeConferenceOff:        "Entretien pour {student} avec {teacher} le {when} : annulé.",
			NoticeConferenceDayOff:     "Entretiens avec {teacher} le {when} : annulés ({which}).",
			NoticeLateClosedLeft:       "Ta demande pour « {title} » est close : {student} ne fait plus partie des destinataires.",
			NoticeLateClosedRight:      "Ta demande pour « {title} » est close : tu ne peux plus inscrire ou désinscrire {student}.",
			NoticeConferenceEntered:    "Entretien pour {student} avec {teacher} le {when} : inscrit pour toi.",
			NoticeLateAsked:            "{requester} fait une demande après le délai d'inscription : {student}, « {title} ».",
			NoticeLateAskedMessage:     "{requester} fait une demande après le délai d'inscription : {student}, « {title} ». Message : « {message} »",
			NoticeLateApproved:         "{decider} a accepté la demande pour {student} à « {title} ». Motif : « {reason} »",
			NoticeLateDeclined:         "{decider} a refusé la demande pour {student} à « {title} ». Motif : « {reason} »",

			RegistrationsFile: "Inscriptions", RegistrationsName: "Enfant", RegistrationsClass: "Classe", RegistrationsState: "État",
			RegistrationsBy: "Par", RegistrationsAt: "Le", RegistrationsReason: "Exception après le délai",
			RegistrationsYes: "Oui", RegistrationsNo: "Non", RegistrationsComing: "Inscrit·e", RegistrationsNot: "Ne vient pas",
			RegistrationsOpen: "Pas de réponse", RegistrationsRequest: "Demande après le délai",

			"comm.field.title": "Titre", "comm.field.text": "Texte", "comm.field.day": "Date", "comm.field.starts_at": "Début", "comm.field.ends_at": "Fin",
			"comm.field.place": "Lieu de rendez-vous", "comm.field.register_until": "Inscription jusqu'au", "comm.field.attachments": "Pièces jointes",
			"comm.field.questions": "Questions", "comm.field.registration": "Inscription",
		},
		ItCH: {
			NoticeTopicAnnouncement:    "Comunicazioni della scuola",
			NoticeAnnouncementNew:      "Nuova comunicazione: «{title}»",
			NoticeAnnouncementReminder: "Promemoria: «{title}» non è ancora stata letta.",
			NoticeEventNew:             "Nuovo evento il {day}: «{title}»",
			NoticeEventRegister:        "Nuovo evento il {day}: «{title}». Iscrizione fino al {until}.",
			NoticeEventChanged:         "{student}: «{title}» è stato modificato. {changes}",
			NoticeEventCancelled:       "{student}: «{title}» è annullato.",
			NoticeTopicConsent:         "Consenso",
			NoticeConsentNew:           "Consenso richiesto: «{title}», risposta entro il {until}.",
			NoticeRequestNew:           "La scuola chiede la tua risposta: «{title}», entro il {until}.",
			NoticeRequestReminder:      "Promemoria: manca ancora la tua risposta a «{title}». Rispondi entro il {until}.",
			NoticeRequestDeadline:      "«{title}»: ora puoi rispondere entro il {until}. La tua risposta manca ancora.",
			NoticeRequestFilled:        "La scuola ha inserito una risposta per voi a «{title}».",
			NoticeRequestCancelled:     "«{title}» è ritirato. Non serve più rispondere.",
			NoticeRequestHint:          "«{title}»: entro il {until} mancano ancora risposte ({n}).",
			NoticeRequestHintPlain:     "«{title}»: entro il {until} mancano ancora risposte.",
			NoticeTopicRequestHint:     "Liste proprie",
			NoticePhotoOffClass:        "Il consenso foto per {student} («{audience}») non vale: le foto con {student} nelle comunicazioni alla classe sono nascoste in Schulkern.",
			NoticePhotoOffSchool:       "Il consenso foto per {student} («{audience}») non vale: le foto con {student} nelle comunicazioni alla scuola sono nascoste in Schulkern.",
			NoticePhotoOffSchoolOnly:   "Il consenso foto per {student} («{audience}») non vale: le foto con {student} nelle comunicazioni alla scuola sono nascoste in Schulkern. Quelle nelle comunicazioni alla classe restano finché non revochi anche quel consenso.",
			NoticePhotoOffPublic:       "Il consenso foto per {student} («{audience}») non vale: la scuola non pubblica nuove foto e toglie ciò che può togliere fuori da Schulkern.",
			NoticePhotoYes:             "{name} ha acconsentito alle foto per {student} («{audience}»).",
			NoticePhotoNo:              "{name} non ha acconsentito alle foto per {student} («{audience}»). Vale finché {name} non lo cambia.",
			NoticePhotoAsk:             "La scuola ha cambiato ciò per cui vale il consenso foto. Decidi di nuovo per {student}.",
			NoticeTopicPhones:          "Numeri per mettersi d'accordo",
			NoticePhoneEntryNew:        "Un nuovo numero di telefono figura sull'elenco per {student}. Puoi ritirarlo in ogni momento.",
			NoticePhoneEntryChanged:    "Un numero di telefono di {student} sull'elenco è stato modificato.",
			NoticePhoneEntryGone:       "Un numero di telefono di {student} non figura più sull'elenco.",
			NoticePhoneEntryStopped:    "La scuola ha cambiato l'elenco dei numeri. Quelli di {student} non vi figurano più. Se l'elenco esiste ancora, puoi autorizzarli di nuovo.",
			NoticeFormYes:              "{name} ha acconsentito per {student}: «{title}».",
			NoticeFormNo:               "{name} non ha acconsentito per {student}: «{title}». Vale finché {name} non lo cambia.",
			NoticeFormAgain:            "«{title}» è stato modificato. Rispondi di nuovo entro il {until}: la risposta data valeva per la vecchia versione.",
			NoticeFormLate:             "{child}: il consenso a «{title}» non vale più dopo il termine.",
			NoticeTakedown:             "{child}: consenso pubblico revocato. Controlla sito web, volantini e giornale.",
			NoticeFormWithdrawn:        "«{title}» è ritirato. Non serve più rispondere.",
			NoticeFormReminder:         "Promemoria: manca ancora la tua risposta a «{title}». Rispondi entro il {until}.",
			NoticeTopicConference:      "Colloquio con i genitori",
			NoticeConferencesOpen:      "Colloqui con {teacher} il {when}: gli appuntamenti sono aperti.",
			NoticeConferenceBooked:     "Colloquio per {student} il {when}: prenotato.",
			NoticeConferenceJoined:     "Colloquio per {student} il {when}: viene anche l'altro genitore.",
			NoticeConferenceLeft:       "Colloquio per {student} il {when}: un genitore non viene più, il colloquio resta.",
			NoticeConferenceMoved:      "Colloquio per {student} con {teacher}: ora il {after} invece del {before}.",
			NoticeConferenceOff:        "Colloquio per {student} con {teacher} il {when}: annullato.",
			NoticeConferenceDayOff:     "Colloqui con {teacher} il {when}: annullati ({which}).",
			NoticeLateClosedLeft:       "La tua richiesta per «{title}» è chiusa: {student} non fa più parte dei destinatari.",
			NoticeLateClosedRight:      "La tua richiesta per «{title}» è chiusa: non puoi più iscrivere o disiscrivere {student}.",
			NoticeConferenceEntered:    "Colloquio per {student} con {teacher} il {when}: iscritto per te.",
			NoticeLateAsked:            "{requester} fa una richiesta dopo il termine d'iscrizione: {student}, «{title}».",
			NoticeLateAskedMessage:     "{requester} fa una richiesta dopo il termine d'iscrizione: {student}, «{title}». Messaggio: «{message}»",
			NoticeLateApproved:         "{decider} ha accettato la richiesta per {student} a «{title}». Motivo: «{reason}»",
			NoticeLateDeclined:         "{decider} ha respinto la richiesta per {student} a «{title}». Motivo: «{reason}»",

			RegistrationsFile: "Iscrizioni", RegistrationsName: "Bambino/a", RegistrationsClass: "Classe", RegistrationsState: "Stato",
			RegistrationsBy: "Da", RegistrationsAt: "Il", RegistrationsReason: "Eccezione dopo il termine",
			RegistrationsYes: "Sì", RegistrationsNo: "No", RegistrationsComing: "Iscritto/a", RegistrationsNot: "Non viene",
			RegistrationsOpen: "Nessuna risposta", RegistrationsRequest: "Richiesta dopo il termine",

			"comm.field.title": "Titolo", "comm.field.text": "Testo", "comm.field.day": "Data", "comm.field.starts_at": "Inizio", "comm.field.ends_at": "Fine",
			"comm.field.place": "Punto d'incontro", "comm.field.register_until": "Iscrizione fino al", "comm.field.attachments": "Allegati",
			"comm.field.questions": "Domande", "comm.field.registration": "Iscrizione",
		},
		En: {
			NoticeTopicAnnouncement:    "School announcements",
			NoticeAnnouncementNew:      "New announcement: “{title}”",
			NoticeAnnouncementReminder: "Reminder: “{title}” has not been read yet.",
			NoticeEventNew:             "New event on {day}: “{title}”",
			NoticeEventRegister:        "New event on {day}: “{title}”. Register until {until}.",
			NoticeEventChanged:         "{student}: “{title}” was changed. {changes}",
			NoticeEventCancelled:       "{student}: “{title}” is cancelled.",
			NoticeTopicConsent:         "Consent",
			NoticeConsentNew:           "Consent needed: “{title}”, answer by {until}.",
			NoticeRequestNew:           "The school asks for your answer: “{title}”, by {until}.",
			NoticeRequestReminder:      "Reminder: your answer to “{title}” is still missing. Please answer by {until}.",
			NoticeRequestDeadline:      "“{title}”: you can now answer until {until}. Your answer is still missing.",
			NoticeRequestFilled:        "The school has entered an answer for you to “{title}”.",
			NoticeRequestCancelled:     "“{title}” is withdrawn. No answer is needed any more.",
			NoticeRequestHint:          "“{title}”: answers are still missing until {until} ({n}).",
			NoticeRequestHintPlain:     "“{title}”: answers are still missing until {until}.",
			NoticeTopicRequestHint:     "Own lists",
			NoticePhotoOffClass:        "The photo consent for {student} (“{audience}”) does not hold: photos with {student} in messages to the class are hidden in Schulkern.",
			NoticePhotoOffSchool:       "The photo consent for {student} (“{audience}”) does not hold: photos with {student} in messages to the school are hidden in Schulkern.",
			NoticePhotoOffSchoolOnly:   "The photo consent for {student} (“{audience}”) does not hold: photos with {student} in messages to the school are hidden in Schulkern. Those in messages to the class stay until you revoke that consent too.",
			NoticePhotoOffPublic:       "The photo consent for {student} (“{audience}”) does not hold: the school publishes no new photos and takes down what it can outside Schulkern.",
			NoticePhotoYes:             "{name} agreed to photos of {student} (“{audience}”).",
			NoticePhotoNo:              "{name} did not agree to photos of {student} (“{audience}”). This holds until {name} changes it.",
			NoticePhotoAsk:             "The school changed what the photo consent is for. Please decide for {student} again.",
			NoticeTopicPhones:          "Phone numbers to arrange to meet",
			NoticePhoneEntryNew:        "A new phone number is on the list for {student}. You can withdraw it at any time.",
			NoticePhoneEntryChanged:    "A phone number of {student} on the list was changed.",
			NoticePhoneEntryGone:       "A phone number of {student} is no longer on the list.",
			NoticePhoneEntryStopped:    "The school changed the list of phone numbers. Those of {student} are no longer on it. If there still is a list, you can release them again.",
			NoticeFormYes:              "{name} agreed for {student}: “{title}”.",
			NoticeFormNo:               "{name} did not agree for {student}: “{title}”. This holds until {name} changes it.",
			NoticeFormAgain:            "“{title}” was changed. Please answer again by {until}: the answer so far was for the old version.",
			NoticeFormLate:             "{child}: the consent to “{title}” does not hold any more after the deadline.",
			NoticeTakedown:             "{child}: public consent revoked. Please check the website, flyers and the newspaper.",
			NoticeFormWithdrawn:        "“{title}” is withdrawn. No answer is needed any more.",
			NoticeFormReminder:         "Reminder: your answer to “{title}” is still missing. Please answer by {until}.",
			NoticeTopicConference:      "Conference with parents",
			NoticeConferencesOpen:      "Conferences with {teacher} on {when}: the slots are open.",
			NoticeConferenceBooked:     "Conference about {student} on {when}: booked.",
			NoticeConferenceJoined:     "Conference about {student} on {when}: the other parent comes too.",
			NoticeConferenceLeft:       "Conference about {student} on {when}: one parent does not come any more, the conference stays.",
			NoticeConferenceMoved:      "Conference about {student} with {teacher}: now on {after} instead of {before}.",
			NoticeConferenceOff:        "Conference about {student} with {teacher} on {when}: cancelled.",
			NoticeConferenceDayOff:     "Conferences with {teacher} on {when}: cancelled ({which}).",
			NoticeLateClosedLeft:       "Your request about “{title}” is closed: {student} is no longer among the recipients.",
			NoticeLateClosedRight:      "Your request about “{title}” is closed: you can no longer register {student} or sign {student} off.",
			NoticeConferenceEntered:    "Conference about {student} with {teacher} on {when}: entered for you.",
			NoticeLateAsked:            "{requester} sends a request after the registration deadline: {student}, “{title}”.",
			NoticeLateAskedMessage:     "{requester} sends a request after the registration deadline: {student}, “{title}”. Message: “{message}”",
			NoticeLateApproved:         "{decider} accepted the request for {student} for “{title}”. Reason: “{reason}”",
			NoticeLateDeclined:         "{decider} declined the request for {student} for “{title}”. Reason: “{reason}”",

			RegistrationsFile: "Registrations", RegistrationsName: "Child", RegistrationsClass: "Class", RegistrationsState: "State",
			RegistrationsBy: "By", RegistrationsAt: "On", RegistrationsReason: "Exception after the deadline",
			RegistrationsYes: "Yes", RegistrationsNo: "No", RegistrationsComing: "Registered", RegistrationsNot: "Not coming",
			RegistrationsOpen: "No answer", RegistrationsRequest: "Request after the deadline",

			"comm.field.title": "Title", "comm.field.text": "Text", "comm.field.day": "Date", "comm.field.starts_at": "Start", "comm.field.ends_at": "End",
			"comm.field.place": "Meeting point", "comm.field.register_until": "Register until", "comm.field.attachments": "Attachments",
			"comm.field.questions": "Questions", "comm.field.registration": "Registration",
		},
	}
}
