package i18n

// The texts of the epochs feature's notices (slice 2A.6; PROFILES §3, "Changes and who is informed"):
// a teacher added to or removed from an offering, and an offering cancelled. Each takes {module}, the
// module's title; the list names who made the change.
const (
	NoticeTopicOfferings    Key = "notice.topic.offerings"
	NoticeTeacherAdded      Key = "notice.teacher_added"
	NoticeTeacherRemoved    Key = "notice.teacher_removed"
	NoticeOfferingCancelled Key = "notice.offering_cancelled"
	// A personal offering is released (slice 2B.4): {module}.
	NoticePersonalOffering Key = "notice.personal_offering"
	// The office made offerings for a teacher (slice 2A.7): {n} offerings, for a copy from Epoch {epoch}.
	NoticeOfferingCreated  Key = "notice.offering_created"
	NoticeOfferingsCreated Key = "notice.offerings_created"
	NoticeOfferingCopied   Key = "notice.offering_copied"
	NoticeOfferingsCopied  Key = "notice.offerings_copied"
	// The enrolment window of an epoch opens (slice 2B.1; UJ-15.S24): the topic of the neutral email and
	// the notice, which takes {epoch} and {until}.
	NoticeTopicEnrolmentOpen Key = "notice.topic.enrolment_open"
	NoticeEnrolmentOpen      Key = "notice.enrolment_open"
	// The result of the draw (slice 2B.5; UJ-02.S16): the topic and the notices to the student herself
	// ("Own") and to her guardians, which take {student}, {module} and, when she was moved, {alt}; the
	// coach is told of a student without a place.
	NoticeTopicDraw         Key = "notice.topic.draw"
	NoticeDrawConfirmedOwn  Key = "notice.draw_confirmed_own"
	NoticeDrawConfirmed     Key = "notice.draw_confirmed"
	NoticeDrawWaitlistedOwn Key = "notice.draw_waitlisted_own"
	NoticeDrawWaitlisted    Key = "notice.draw_waitlisted"
	NoticeDrawMovedOwn      Key = "notice.draw_moved_own"
	NoticeDrawMoved         Key = "notice.draw_moved"
	NoticeDrawUnplaced      Key = "notice.draw_unplaced"
)

func init() {
	for locale, texts := range epochsCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var epochsCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicOfferings:     "Module",
		NoticeTeacherAdded:       "Du unterrichtest jetzt auch «{module}».",
		NoticeTeacherRemoved:     "Du unterrichtest «{module}» nicht mehr.",
		NoticeOfferingCancelled:  "Das Angebot «{module}» ist abgesagt.",
		NoticePersonalOffering:   "Ein persönliches Angebot ist freigegeben: «{module}».",
		NoticeOfferingCreated:    "1 Angebot für dich erstellt.",
		NoticeOfferingsCreated:   "{n} Angebote für dich erstellt.",
		NoticeOfferingCopied:     "1 Angebot aus Epoche {epoch} für dich kopiert.",
		NoticeOfferingsCopied:    "{n} Angebote aus Epoche {epoch} für dich kopiert.",
		NoticeTopicEnrolmentOpen: "Einschreibung offen",
		NoticeEnrolmentOpen:      "Die Einschreibung für Epoche {epoch} ist offen bis {until}.",
		NoticeTopicDraw:          "Ergebnis der Ziehung",
		NoticeDrawConfirmedOwn:   "Du hast bei der Ziehung einen Platz in «{module}» bekommen.",
		NoticeDrawConfirmed:      "{student} hat bei der Ziehung einen Platz in «{module}» bekommen.",
		NoticeDrawWaitlistedOwn:  "Du bist bei der Ziehung auf der Warteliste von «{module}».",
		NoticeDrawWaitlisted:     "{student} ist bei der Ziehung auf der Warteliste von «{module}».",
		NoticeDrawMovedOwn:       "Du bist bei der Ziehung auf der Warteliste von «{module}» und stattdessen in «{alt}» eingeschrieben.",
		NoticeDrawMoved:          "{student} ist bei der Ziehung auf der Warteliste von «{module}» und stattdessen in «{alt}» eingeschrieben.",
		NoticeDrawUnplaced:       "{student} hat bei der Ziehung keinen Platz in «{module}» bekommen und keinen Ersatz.",
	},
	FrCH: {
		NoticeTopicOfferings:     "Modules",
		NoticeTeacherAdded:       "Tu enseignes maintenant aussi « {module} ».",
		NoticeTeacherRemoved:     "Tu n'enseignes plus « {module} ».",
		NoticeOfferingCancelled:  "L'offre « {module} » est annulée.",
		NoticePersonalOffering:   "Une offre personnelle est publiée : « {module} ».",
		NoticeOfferingCreated:    "1 offre créée pour toi.",
		NoticeOfferingsCreated:   "{n} offres créées pour toi.",
		NoticeOfferingCopied:     "1 offre copiée pour toi depuis l'époque {epoch}.",
		NoticeOfferingsCopied:    "{n} offres copiées pour toi depuis l'époque {epoch}.",
		NoticeTopicEnrolmentOpen: "Inscription ouverte",
		NoticeEnrolmentOpen:      "L'inscription pour l'époque {epoch} est ouverte jusqu'au {until}.",
		NoticeTopicDraw:          "Résultat du tirage",
		NoticeDrawConfirmedOwn:   "Tu as obtenu une place dans « {module} » lors du tirage.",
		NoticeDrawConfirmed:      "{student} a obtenu une place dans « {module} » lors du tirage.",
		NoticeDrawWaitlistedOwn:  "Tu es sur la liste d'attente de « {module} » après le tirage.",
		NoticeDrawWaitlisted:     "{student} est sur la liste d'attente de « {module} » après le tirage.",
		NoticeDrawMovedOwn:       "Tu es sur la liste d'attente de « {module} » et inscrit à « {alt} » à la place.",
		NoticeDrawMoved:          "{student} est sur la liste d'attente de « {module} » et inscrit à « {alt} » à la place.",
		NoticeDrawUnplaced:       "{student} n'a pas obtenu de place dans « {module} » lors du tirage et n'a pas de remplacement.",
	},
	ItCH: {
		NoticeTopicOfferings:     "Moduli",
		NoticeTeacherAdded:       "Ora insegni anche «{module}».",
		NoticeTeacherRemoved:     "Non insegni più «{module}».",
		NoticeOfferingCancelled:  "L'offerta «{module}» è annullata.",
		NoticePersonalOffering:   "Un'offerta personale è pubblicata: «{module}».",
		NoticeOfferingCreated:    "1 offerta creata per te.",
		NoticeOfferingsCreated:   "{n} offerte create per te.",
		NoticeOfferingCopied:     "1 offerta copiata per te dall'epoca {epoch}.",
		NoticeOfferingsCopied:    "{n} offerte copiate per te dall'epoca {epoch}.",
		NoticeTopicEnrolmentOpen: "Iscrizione aperta",
		NoticeEnrolmentOpen:      "L'iscrizione all'epoca {epoch} è aperta fino al {until}.",
		NoticeTopicDraw:          "Risultato del sorteggio",
		NoticeDrawConfirmedOwn:   "Hai ottenuto un posto in «{module}» al sorteggio.",
		NoticeDrawConfirmed:      "{student} ha ottenuto un posto in «{module}» al sorteggio.",
		NoticeDrawWaitlistedOwn:  "Sei in lista d'attesa per «{module}» dopo il sorteggio.",
		NoticeDrawWaitlisted:     "{student} è in lista d'attesa per «{module}» dopo il sorteggio.",
		NoticeDrawMovedOwn:       "Sei in lista d'attesa per «{module}» e iscritto a «{alt}» al suo posto.",
		NoticeDrawMoved:          "{student} è in lista d'attesa per «{module}» e iscritto a «{alt}» al suo posto.",
		NoticeDrawUnplaced:       "{student} non ha ottenuto un posto in «{module}» al sorteggio e non ha un sostituto.",
	},
	En: {
		NoticeTopicOfferings:     "Modules",
		NoticeTeacherAdded:       "You now also teach “{module}”.",
		NoticeTeacherRemoved:     "You no longer teach “{module}”.",
		NoticeOfferingCancelled:  "The offering “{module}” is cancelled.",
		NoticePersonalOffering:   "A personal offering is released: “{module}”.",
		NoticeOfferingCreated:    "1 offering created for you.",
		NoticeOfferingsCreated:   "{n} offerings created for you.",
		NoticeOfferingCopied:     "1 offering copied for you from epoch {epoch}.",
		NoticeOfferingsCopied:    "{n} offerings copied for you from epoch {epoch}.",
		NoticeTopicEnrolmentOpen: "Enrolment open",
		NoticeEnrolmentOpen:      "The enrolment for epoch {epoch} is open until {until}.",
		NoticeTopicDraw:          "Draw result",
		NoticeDrawConfirmedOwn:   "You got a place in “{module}” in the draw.",
		NoticeDrawConfirmed:      "{student} got a place in “{module}” in the draw.",
		NoticeDrawWaitlistedOwn:  "You are on the waitlist of “{module}” after the draw.",
		NoticeDrawWaitlisted:     "{student} is on the waitlist of “{module}” after the draw.",
		NoticeDrawMovedOwn:       "You are on the waitlist of “{module}” and enrolled in “{alt}” instead.",
		NoticeDrawMoved:          "{student} is on the waitlist of “{module}” and enrolled in “{alt}” instead.",
		NoticeDrawUnplaced:       "{student} got no place in “{module}” in the draw and has no alternative.",
	},
}
