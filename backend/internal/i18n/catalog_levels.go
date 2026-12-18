package i18n

// The texts of the notice of a student's level set by hand (slice 2D.15; REQ-CUST-GOV-028).
const (
	// NoticeTopicLevel is the topic of the neutral email of the notice.
	NoticeTopicLevel Key = "notice.topic.level"
	// NoticeLevel takes {student}, {level} and {year}: the student is now in the level until the end of the school
	// year; NoticeLevelOwn is the same for the student herself. NoticeLevelReset takes {student} and {level}: she is
	// in the level of her grade again; NoticeLevelResetOwn is the same for herself.
	NoticeLevel         Key = "notice.level"
	NoticeLevelOwn      Key = "notice.level_own"
	NoticeLevelReset    Key = "notice.level_reset"
	NoticeLevelResetOwn Key = "notice.level_reset_own"
	// NoticeLevelNone and NoticeLevelNoneOwn take {student}: the hand-set level ended and her grade has no level.
	NoticeLevelNone    Key = "notice.level_none"
	NoticeLevelNoneOwn Key = "notice.level_none_own"
)

func init() {
	for locale, texts := range levelCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var levelCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicLevel:    "Stufe",
		NoticeLevel:         "{student} hat jetzt die Stufe {level} (bis Ende Schuljahr {year}).",
		NoticeLevelOwn:      "Du hast jetzt die Stufe {level} (bis Ende Schuljahr {year}).",
		NoticeLevelReset:    "{student} hat wieder die Stufe {level}.",
		NoticeLevelResetOwn: "Du hast wieder die Stufe {level}.",
		NoticeLevelNone:     "{student} hat keine eigene Stufe mehr; die Klassenstufe hat keine Stufe.",
		NoticeLevelNoneOwn:  "Du hast keine eigene Stufe mehr; deine Klassenstufe hat keine Stufe.",
	},
	FrCH: {
		NoticeTopicLevel:    "Niveau",
		NoticeLevel:         "{student} est maintenant au niveau {level} (jusqu'à la fin de l'année scolaire {year}).",
		NoticeLevelOwn:      "Tu es maintenant au niveau {level} (jusqu'à la fin de l'année scolaire {year}).",
		NoticeLevelReset:    "{student} est de nouveau au niveau {level}.",
		NoticeLevelResetOwn: "Tu es de nouveau au niveau {level}.",
		NoticeLevelNone:     "{student} n'a plus de niveau propre ; son degré n'a pas de niveau.",
		NoticeLevelNoneOwn:  "Tu n'as plus de niveau propre ; ton degré n'a pas de niveau.",
	},
	ItCH: {
		NoticeTopicLevel:    "Livello",
		NoticeLevel:         "{student} è ora nel livello {level} (fino alla fine dell'anno scolastico {year}).",
		NoticeLevelOwn:      "Ora sei nel livello {level} (fino alla fine dell'anno scolastico {year}).",
		NoticeLevelReset:    "{student} è di nuovo nel livello {level}.",
		NoticeLevelResetOwn: "Sei di nuovo nel livello {level}.",
		NoticeLevelNone:     "{student} non ha più un livello proprio; il suo grado non ha un livello.",
		NoticeLevelNoneOwn:  "Non hai più un livello proprio; il tuo grado non ha un livello.",
	},
	En: {
		NoticeTopicLevel:    "Level",
		NoticeLevel:         "{student} is now at level {level} (until the end of school year {year}).",
		NoticeLevelOwn:      "You are now at level {level} (until the end of school year {year}).",
		NoticeLevelReset:    "{student} is back at level {level}.",
		NoticeLevelResetOwn: "You are back at level {level}.",
		NoticeLevelNone:     "{student} no longer has a level of their own; the grade has no level.",
		NoticeLevelNoneOwn:  "You no longer have a level of your own; your grade has no level.",
	},
}
