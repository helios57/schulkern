package i18n

// The notices of milestone 5C about staff members: a recovery with two people (slice 5C.2).
const (
	// NoticeTopicRecovery is the topic of the neutral email of the notices.
	NoticeTopicRecovery Key = "notice.topic.recovery"
	// NoticeRecoveryOpened: a school admin reads it; NoticeRecoveryApproved, NoticeRecoveryDeclined and
	// NoticeRecoveryReplaced the opener. All take {name}, the staff member.
	NoticeRecoveryOpened   Key = "notice.recovery_opened"
	NoticeRecoveryApproved Key = "notice.recovery_approved"
	NoticeRecoveryDeclined Key = "notice.recovery_declined"
	NoticeRecoveryReplaced Key = "notice.recovery_replaced"
)

func init() {
	for locale, texts := range staffCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var staffCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicRecovery:    "Wiederherstellung",
		NoticeRecoveryOpened:   "Für {name} eröffnet, wartet auf deine Bewilligung",
		NoticeRecoveryApproved: "Für {name}: offen → bewilligt, der Link ist unterwegs",
		NoticeRecoveryDeclined: "Für {name}: offen → abgelehnt",
		NoticeRecoveryReplaced: "Für {name}: von einer anderen Person neu eröffnet",
	},
	FrCH: {
		NoticeTopicRecovery:    "Récupération d’accès",
		NoticeRecoveryOpened:   "Ouverte pour {name}, attend ton approbation",
		NoticeRecoveryApproved: "Pour {name} : ouverte → approuvée, le lien est en route",
		NoticeRecoveryDeclined: "Pour {name} : ouverte → refusée",
		NoticeRecoveryReplaced: "Pour {name} : ouverte à nouveau par une autre personne",
	},
	ItCH: {
		NoticeTopicRecovery:    "Ripristino dell’accesso",
		NoticeRecoveryOpened:   "Aperto per {name}, attende la tua approvazione",
		NoticeRecoveryApproved: "Per {name}: aperto → approvato, il link è in arrivo",
		NoticeRecoveryDeclined: "Per {name}: aperto → rifiutato",
		NoticeRecoveryReplaced: "Per {name}: aperto di nuovo da un’altra persona",
	},
	En: {
		NoticeTopicRecovery:    "Account recovery",
		NoticeRecoveryOpened:   "Opened for {name}, waiting for your approval",
		NoticeRecoveryApproved: "For {name}: open → approved, the link is on its way",
		NoticeRecoveryDeclined: "For {name}: open → declined",
		NoticeRecoveryReplaced: "For {name}: opened again by somebody else",
	},
}
