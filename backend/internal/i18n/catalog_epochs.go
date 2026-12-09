package i18n

// The texts of the epochs feature's notices (slice 2A.6; PROFILES §3, "Changes and who is informed"):
// a teacher added to or removed from an offering, and an offering cancelled. Each takes {module}, the
// module's title; the list names who made the change.
const (
	NoticeTopicOfferings    Key = "notice.topic.offerings"
	NoticeTeacherAdded      Key = "notice.teacher_added"
	NoticeTeacherRemoved    Key = "notice.teacher_removed"
	NoticeOfferingCancelled Key = "notice.offering_cancelled"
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
		NoticeTopicOfferings:    "Module",
		NoticeTeacherAdded:      "Du unterrichtest jetzt auch «{module}».",
		NoticeTeacherRemoved:    "Du unterrichtest «{module}» nicht mehr.",
		NoticeOfferingCancelled: "Das Angebot «{module}» ist abgesagt.",
	},
	FrCH: {
		NoticeTopicOfferings:    "Modules",
		NoticeTeacherAdded:      "Tu enseignes maintenant aussi « {module} ».",
		NoticeTeacherRemoved:    "Tu n'enseignes plus « {module} ».",
		NoticeOfferingCancelled: "L'offre « {module} » est annulée.",
	},
	ItCH: {
		NoticeTopicOfferings:    "Moduli",
		NoticeTeacherAdded:      "Ora insegni anche «{module}».",
		NoticeTeacherRemoved:    "Non insegni più «{module}».",
		NoticeOfferingCancelled: "L'offerta «{module}» è annullata.",
	},
	En: {
		NoticeTopicOfferings:    "Modules",
		NoticeTeacherAdded:      "You now also teach “{module}”.",
		NoticeTeacherRemoved:    "You no longer teach “{module}”.",
		NoticeOfferingCancelled: "The offering “{module}” is cancelled.",
	},
}
