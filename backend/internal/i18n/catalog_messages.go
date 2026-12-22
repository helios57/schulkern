package i18n

// The texts of the messages between a family and the school (feature comm, slice 8A.3).
const (
	// NoticeTopicMessages is the topic a person chooses a way for; NoticeTopicMessage the one of a single notice and its neutral email.
	NoticeTopicMessages   Key = "notice.topic.messages"
	NoticeTopicMessage    Key = "notice.topic.message"
	NoticeTopicUrgent     Key = "notice.topic.message_urgent"
	NoticeTopicQuietHours Key = "notice.topic.quiet_hours"
	// NoticeMessageAbout takes {student}; NoticeMessage names nobody.
	NoticeMessage       Key = "notice.message"
	NoticeMessageAbout  Key = "notice.message.about"
	NoticeMessageUrgent Key = "notice.message.urgent"
	// NoticeMessageUndelivered takes {student} and {teacher}; the student herself reads NoticeMessageUndeliveredOwn.
	NoticeMessageUndelivered    Key = "notice.message.undelivered"
	NoticeMessageUndeliveredOwn Key = "notice.message.undelivered_own"
	// NoticeMessageTaken takes {student}, {teacher} and {names}; the student herself reads NoticeMessageTakenOwn.
	NoticeMessageTaken    Key = "notice.message.taken"
	NoticeMessageTakenOwn Key = "notice.message.taken_own"
	// NoticeQuietHours takes {before} and {after}, written by one of the others, of which QuietNights and QuietBoth take {hours}.
	NoticeQuietHours Key = "notice.quiet_hours"
	QuietNone        Key = "quiet.none"
	QuietNights      Key = "quiet.nights"
	QuietWeekend     Key = "quiet.weekend"
	QuietBoth        Key = "quiet.both"
)

func init() {
	for locale, texts := range messageCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var messageCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicMessages: "Nachrichten", NoticeTopicMessage: "Neue Nachricht", NoticeTopicUrgent: "Dringende Nachricht", NoticeTopicQuietHours: "Ruhezeit",
		NoticeMessage: "Du hast eine neue Nachricht.", NoticeMessageAbout: "Neue Nachricht zu {student}.",
		NoticeMessageUrgent:         "Eine dringende Nachricht an deinen Dienst.",
		NoticeMessageUndelivered:    "Deine Nachricht zu {student} ist nicht angekommen: {teacher} ist nicht mehr zuständig. Bitte schreib jemand anderem.",
		NoticeMessageUndeliveredOwn: "Deine Nachricht ist nicht angekommen: Die Lehrperson ist nicht mehr zuständig. Bitte schreib jemand anderem.",
		NoticeMessageTaken:          "Deine Nachricht zu {student}: {teacher} ist nicht mehr zuständig. {names} liest das Gespräch weiterhin.",
		NoticeMessageTakenOwn:       "Deine Nachricht: {teacher} ist nicht mehr zuständig. {names} liest das Gespräch weiterhin.",
		NoticeQuietHours:            "Die Schule hat die Ruhezeit geändert: {before} → {after}. Sie gilt für dich, solange du im Konto keine eigene wählst.",
		QuietNone:                   "keine Ruhezeit", QuietNights: "jeden Tag {hours}", QuietWeekend: "das ganze Wochenende", QuietBoth: "Mo–Fr {hours} und das ganze Wochenende",
	},
	FrCH: {
		NoticeTopicMessages: "Messages", NoticeTopicMessage: "Nouveau message", NoticeTopicUrgent: "Message urgent", NoticeTopicQuietHours: "Heures de repos",
		NoticeMessage: "Tu as un nouveau message.", NoticeMessageAbout: "Nouveau message au sujet de {student}.",
		NoticeMessageUrgent:         "Un message urgent pour ton service.",
		NoticeMessageUndelivered:    "Ton message au sujet de {student} n'est pas arrivé : {teacher} n'est plus responsable. Écris à quelqu'un d'autre.",
		NoticeMessageUndeliveredOwn: "Ton message n'est pas arrivé : l'enseignant·e n'est plus responsable. Écris à quelqu'un d'autre.",
		NoticeMessageTaken:          "Ton message au sujet de {student} : {teacher} n'est plus responsable. {names} lit toujours la conversation.",
		NoticeMessageTakenOwn:       "Ton message : {teacher} n'est plus responsable. {names} lit toujours la conversation.",
		NoticeQuietHours:            "L'école a changé les heures de repos : {before} → {after}. Elles valent pour toi tant que tu n'en choisis pas d'autres dans ton compte.",
		QuietNone:                   "pas d'heures de repos", QuietNights: "chaque jour {hours}", QuietWeekend: "tout le week-end", QuietBoth: "lu–ve {hours} et tout le week-end",
	},
	ItCH: {
		NoticeTopicMessages: "Messaggi", NoticeTopicMessage: "Nuovo messaggio", NoticeTopicUrgent: "Messaggio urgente", NoticeTopicQuietHours: "Ore di riposo",
		NoticeMessage: "Hai un nuovo messaggio.", NoticeMessageAbout: "Nuovo messaggio su {student}.",
		NoticeMessageUrgent:         "Un messaggio urgente per il tuo servizio.",
		NoticeMessageUndelivered:    "Il tuo messaggio su {student} non è arrivato: {teacher} non è più responsabile. Scrivi a qualcun altro.",
		NoticeMessageUndeliveredOwn: "Il tuo messaggio non è arrivato: l'insegnante non è più responsabile. Scrivi a qualcun altro.",
		NoticeMessageTaken:          "Il tuo messaggio su {student}: {teacher} non è più responsabile. {names} legge ancora la conversazione.",
		NoticeMessageTakenOwn:       "Il tuo messaggio: {teacher} non è più responsabile. {names} legge ancora la conversazione.",
		NoticeQuietHours:            "La scuola ha cambiato le ore di riposo: {before} → {after}. Valgono per te finché non ne scegli di tue nel conto.",
		QuietNone:                   "nessuna ora di riposo", QuietNights: "ogni giorno {hours}", QuietWeekend: "tutto il fine settimana", QuietBoth: "lu–ve {hours} e tutto il fine settimana",
	},
	En: {
		NoticeTopicMessages: "Messages", NoticeTopicMessage: "New message", NoticeTopicUrgent: "Urgent message", NoticeTopicQuietHours: "Quiet hours",
		NoticeMessage: "You have a new message.", NoticeMessageAbout: "New message about {student}.",
		NoticeMessageUrgent:         "An urgent message for your duty.",
		NoticeMessageUndelivered:    "Your message about {student} did not arrive: {teacher} is no longer responsible. Please write to somebody else.",
		NoticeMessageUndeliveredOwn: "Your message did not arrive: the teacher is no longer responsible. Please write to somebody else.",
		NoticeMessageTaken:          "Your message about {student}: {teacher} is no longer responsible. {names} still reads the conversation.",
		NoticeMessageTakenOwn:       "Your message: {teacher} is no longer responsible. {names} still reads the conversation.",
		NoticeQuietHours:            "The school changed the quiet hours: {before} → {after}. They hold for you until you choose your own in the account.",
		QuietNone:                   "no quiet hours", QuietNights: "every day {hours}", QuietWeekend: "the whole weekend", QuietBoth: "Mon–Fri {hours} and the whole weekend",
	},
}
