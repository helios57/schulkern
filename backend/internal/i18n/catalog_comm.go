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

func init() {
	for locale, texts := range commCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var commCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicAnnouncement:    "Mitteilungen der Schule",
		NoticeAnnouncementNew:      "Neue Mitteilung: «{title}»",
		NoticeAnnouncementReminder: "Erinnerung: «{title}» ist noch nicht gelesen.",
		NoticeEventNew:             "Neuer Anlass am {day}: «{title}»",
		NoticeEventRegister:        "Neuer Anlass am {day}: «{title}». Anmelden bis {until}.",
		NoticeEventChanged:         "{student}: «{title}» wurde geändert. {changes}",
		NoticeEventCancelled:       "{student}: «{title}» ist abgesagt.",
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
