package i18n

// The texts of the notice of another level's offerings shown to one student (slice 2D.13; REQ-CUST-ACAD-042).
const (
	// NoticeTopicUnlock is the topic of the neutral email of the notice.
	NoticeTopicUnlock Key = "notice.topic.unlock"
	// NoticeUnlock takes {student}, {grid} and {year}: the offerings of the grid are visible for the student until the end
	// of the school year; NoticeUnlockOwn is the same for the student herself. NoticeUnlockRemoved takes {student} and
	// {grid}: they are not visible any more, the enrolments stay; NoticeUnlockRemovedOwn is the same for herself.
	NoticeUnlock           Key = "notice.unlock"
	NoticeUnlockOwn        Key = "notice.unlock_own"
	NoticeUnlockRemoved    Key = "notice.unlock_removed"
	NoticeUnlockRemovedOwn Key = "notice.unlock_removed_own"
	// NoticeUnlocks takes {students}, {grid} and {year}: told to a coach once per run (slice 2D.18).
	NoticeUnlocks Key = "notice.unlocks"
)

func init() {
	for locale, texts := range unlockCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var unlockCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicUnlock:      "Angebote einer anderen Stufe",
		NoticeUnlock:           "Für {student} sind jetzt auch die Angebote von «{grid}» sichtbar, bis Ende Schuljahr {year}.",
		NoticeUnlockOwn:        "Für dich sind jetzt auch die Angebote von «{grid}» sichtbar, bis Ende Schuljahr {year}.",
		NoticeUnlockRemoved:    "Für {student} sind die Angebote von «{grid}» nicht mehr sichtbar. Die Einschreibungen bleiben.",
		NoticeUnlockRemovedOwn: "Für dich sind die Angebote von «{grid}» nicht mehr sichtbar. Deine Einschreibungen bleiben.",
		NoticeUnlocks:          "Für {students} sind jetzt auch die Angebote von «{grid}» sichtbar, bis Ende Schuljahr {year}.",
	},
	FrCH: {
		NoticeTopicUnlock:      "Offres d'un autre niveau",
		NoticeUnlock:           "Pour {student}, les offres de «{grid}» sont maintenant aussi visibles, jusqu'à la fin de l'année scolaire {year}.",
		NoticeUnlockOwn:        "Pour toi, les offres de «{grid}» sont maintenant aussi visibles, jusqu'à la fin de l'année scolaire {year}.",
		NoticeUnlockRemoved:    "Pour {student}, les offres de «{grid}» ne sont plus visibles. Les inscriptions restent.",
		NoticeUnlockRemovedOwn: "Pour toi, les offres de «{grid}» ne sont plus visibles. Tes inscriptions restent.",
		NoticeUnlocks:          "Pour {students}, les offres de «{grid}» sont maintenant aussi visibles, jusqu'à la fin de l'année scolaire {year}.",
	},
	ItCH: {
		NoticeTopicUnlock:      "Offerte di un altro livello",
		NoticeUnlock:           "Per {student} ora sono visibili anche le offerte di «{grid}», fino alla fine dell'anno scolastico {year}.",
		NoticeUnlockOwn:        "Per te ora sono visibili anche le offerte di «{grid}», fino alla fine dell'anno scolastico {year}.",
		NoticeUnlockRemoved:    "Per {student} le offerte di «{grid}» non sono più visibili. Le iscrizioni restano.",
		NoticeUnlockRemovedOwn: "Per te le offerte di «{grid}» non sono più visibili. Le tue iscrizioni restano.",
		NoticeUnlocks:          "Per {students} ora sono visibili anche le offerte di «{grid}», fino alla fine dell'anno scolastico {year}.",
	},
	En: {
		NoticeTopicUnlock:      "Offerings of another level",
		NoticeUnlock:           "The offerings of «{grid}» are now also visible for {student}, until the end of school year {year}.",
		NoticeUnlockOwn:        "The offerings of «{grid}» are now also visible for you, until the end of school year {year}.",
		NoticeUnlockRemoved:    "The offerings of «{grid}» are no longer visible for {student}. The enrolments stay.",
		NoticeUnlockRemovedOwn: "The offerings of «{grid}» are no longer visible for you. Your enrolments stay.",
		NoticeUnlocks:          "The offerings of «{grid}» are now also visible for {students}, until the end of school year {year}.",
	},
}
