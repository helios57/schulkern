package i18n

// The texts of the notice of a student's level set by hand (slice 2D.15; REQ-CUST-GOV-028).
const (
	// NoticeTopicLevel is the topic of the neutral email of the notice.
	NoticeTopicLevel Key = "notice.topic.level"
	// NoticeTopicClass is the topic of a new class; NoticeClass takes {student}, {grade}, {class}, {old_grade} and {old_class}, NoticeClassOwn is the same
	// for the student herself.
	NoticeTopicClass Key = "notice.topic.class"
	NoticeClass      Key = "notice.class"
	NoticeClassOwn   Key = "notice.class_own"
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
	// NoticeLevelFrom ends the key of each text above that also takes {from}, the first day of the change (DD.MM.YYYY).
	NoticeLevelFrom Key = "_from"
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
		NoticeTopicLevel:                      "Stufe",
		NoticeTopicClass:                      "Klasse",
		NoticeClass:                           "Neue Klasse von {student}: {grade} · {class} (bisher {old_grade} · {old_class})",
		NoticeClassOwn:                        "Deine neue Klasse: {grade} · {class} (bisher {old_grade} · {old_class})",
		NoticeLevel:                           "{student} hat jetzt die Stufe {level} (bis Ende Schuljahr {year}).",
		NoticeLevelOwn:                        "Du hast jetzt die Stufe {level} (bis Ende Schuljahr {year}).",
		NoticeLevelReset:                      "{student} hat wieder die Stufe {level}.",
		NoticeLevelResetOwn:                   "Du hast wieder die Stufe {level}.",
		NoticeLevelNone:                       "{student} hat keine eigene Stufe mehr; die Klassenstufe hat keine Stufe.",
		NoticeLevelNoneOwn:                    "Du hast keine eigene Stufe mehr; deine Klassenstufe hat keine Stufe.",
		NoticeLevel + NoticeLevelFrom:         "{student} hat ab {from} die Stufe {level} (bis Ende Schuljahr {year}).",
		NoticeLevelOwn + NoticeLevelFrom:      "Du hast ab {from} die Stufe {level} (bis Ende Schuljahr {year}).",
		NoticeLevelReset + NoticeLevelFrom:    "{student} hat ab {from} wieder die Stufe {level}.",
		NoticeLevelResetOwn + NoticeLevelFrom: "Du hast ab {from} wieder die Stufe {level}.",
		NoticeLevelNone + NoticeLevelFrom:     "{student} hat ab {from} keine eigene Stufe mehr; die Klassenstufe hat keine Stufe.",
		NoticeLevelNoneOwn + NoticeLevelFrom:  "Du hast ab {from} keine eigene Stufe mehr; deine Klassenstufe hat keine Stufe.",
	},
	FrCH: {
		NoticeTopicLevel:                      "Niveau",
		NoticeTopicClass:                      "Classe",
		NoticeClass:                           "Nouvelle classe de {student}: {grade} · {class} (jusqu'ici {old_grade} · {old_class})",
		NoticeClassOwn:                        "Ta nouvelle classe: {grade} · {class} (jusqu'ici {old_grade} · {old_class})",
		NoticeLevel:                           "{student} est maintenant au niveau {level} (jusqu'à la fin de l'année scolaire {year}).",
		NoticeLevelOwn:                        "Tu es maintenant au niveau {level} (jusqu'à la fin de l'année scolaire {year}).",
		NoticeLevelReset:                      "{student} est de nouveau au niveau {level}.",
		NoticeLevelResetOwn:                   "Tu es de nouveau au niveau {level}.",
		NoticeLevelNone:                       "{student} n'a plus de niveau propre ; son degré n'a pas de niveau.",
		NoticeLevelNoneOwn:                    "Tu n'as plus de niveau propre ; ton degré n'a pas de niveau.",
		NoticeLevel + NoticeLevelFrom:         "{student} est au niveau {level} dès le {from} (jusqu'à la fin de l'année scolaire {year}).",
		NoticeLevelOwn + NoticeLevelFrom:      "Tu es au niveau {level} dès le {from} (jusqu'à la fin de l'année scolaire {year}).",
		NoticeLevelReset + NoticeLevelFrom:    "{student} est de nouveau au niveau {level} dès le {from}.",
		NoticeLevelResetOwn + NoticeLevelFrom: "Tu es de nouveau au niveau {level} dès le {from}.",
		NoticeLevelNone + NoticeLevelFrom:     "{student} n'a plus de niveau propre dès le {from} ; son degré n'a pas de niveau.",
		NoticeLevelNoneOwn + NoticeLevelFrom:  "Tu n'as plus de niveau propre dès le {from} ; ton degré n'a pas de niveau.",
	},
	ItCH: {
		NoticeTopicLevel:                      "Livello",
		NoticeTopicClass:                      "Classe",
		NoticeClass:                           "Nuova classe di {student}: {grade} · {class} (finora {old_grade} · {old_class})",
		NoticeClassOwn:                        "La tua nuova classe: {grade} · {class} (finora {old_grade} · {old_class})",
		NoticeLevel:                           "{student} è ora nel livello {level} (fino alla fine dell'anno scolastico {year}).",
		NoticeLevelOwn:                        "Ora sei nel livello {level} (fino alla fine dell'anno scolastico {year}).",
		NoticeLevelReset:                      "{student} è di nuovo nel livello {level}.",
		NoticeLevelResetOwn:                   "Sei di nuovo nel livello {level}.",
		NoticeLevelNone:                       "{student} non ha più un livello proprio; il suo grado non ha un livello.",
		NoticeLevelNoneOwn:                    "Non hai più un livello proprio; il tuo grado non ha un livello.",
		NoticeLevel + NoticeLevelFrom:         "{student} è nel livello {level} dal {from} (fino alla fine dell'anno scolastico {year}).",
		NoticeLevelOwn + NoticeLevelFrom:      "Sei nel livello {level} dal {from} (fino alla fine dell'anno scolastico {year}).",
		NoticeLevelReset + NoticeLevelFrom:    "{student} è di nuovo nel livello {level} dal {from}.",
		NoticeLevelResetOwn + NoticeLevelFrom: "Sei di nuovo nel livello {level} dal {from}.",
		NoticeLevelNone + NoticeLevelFrom:     "{student} non ha più un livello proprio dal {from}; il suo grado non ha un livello.",
		NoticeLevelNoneOwn + NoticeLevelFrom:  "Non hai più un livello proprio dal {from}; il tuo grado non ha un livello.",
	},
	En: {
		NoticeTopicLevel:                      "Level",
		NoticeTopicClass:                      "Class",
		NoticeClass:                           "New class of {student}: {grade} · {class} (before {old_grade} · {old_class})",
		NoticeClassOwn:                        "Your new class: {grade} · {class} (before {old_grade} · {old_class})",
		NoticeLevel:                           "{student} is now at level {level} (until the end of school year {year}).",
		NoticeLevelOwn:                        "You are now at level {level} (until the end of school year {year}).",
		NoticeLevelReset:                      "{student} is back at level {level}.",
		NoticeLevelResetOwn:                   "You are back at level {level}.",
		NoticeLevelNone:                       "{student} no longer has a level of their own; the grade has no level.",
		NoticeLevelNoneOwn:                    "You no longer have a level of your own; your grade has no level.",
		NoticeLevel + NoticeLevelFrom:         "{student} is at level {level} from {from} (until the end of school year {year}).",
		NoticeLevelOwn + NoticeLevelFrom:      "You are at level {level} from {from} (until the end of school year {year}).",
		NoticeLevelReset + NoticeLevelFrom:    "{student} is back at level {level} from {from}.",
		NoticeLevelResetOwn + NoticeLevelFrom: "You are back at level {level} from {from}.",
		NoticeLevelNone + NoticeLevelFrom:     "{student} no longer has a level of their own from {from}; the grade has no level.",
		NoticeLevelNoneOwn + NoticeLevelFrom:  "You no longer have a level of your own from {from}; your grade has no level.",
	},
}
