package i18n

// The texts of the notices of a coach's deputy (slice 2D.19; REQ-CUST-GOV-030). {deputy} and {coach} are full names,
// {from} and {to} the first and the last day ("02.11." and "13.11.2026"), {student} the child's first name and {before}
// one of the NoticeDeputyWas texts.
const (
	// NoticeTopicDeputy is the topic of the neutral email of the notices.
	NoticeTopicDeputy Key = "notice.topic.deputy"
	// NoticeDeputySet: the deputy and the coach read it; NoticeDeputySetFamily the family of a coachee,
	// NoticeDeputySetOwn the coachee herself.
	NoticeDeputySet       Key = "notice.deputy_set"
	NoticeDeputySetFamily Key = "notice.deputy_set_family"
	NoticeDeputySetOwn    Key = "notice.deputy_set_own"
	// NoticeDeputyChanged: the dates changed, the old ones in {before}.
	NoticeDeputyChanged       Key = "notice.deputy_changed"
	NoticeDeputyChangedFamily Key = "notice.deputy_changed_family"
	NoticeDeputyChangedOwn    Key = "notice.deputy_changed_own"
	// NoticeDeputyRemoved: the deputy was removed; the coach is the only one again.
	NoticeDeputyRemoved Key = "notice.deputy_removed"
	// NoticeDeputyOff: a family reads that the deputy it was told of does not come.
	NoticeDeputyOff Key = "notice.deputy_off"
	// NoticeDeputySome and NoticeDeputyOne follow a text for the staff: it holds for {n} coachees, not for all.
	NoticeDeputySome Key = "notice.deputy_some"
	NoticeDeputyOne  Key = "notice.deputy_one"
	// NoticeDeputyWasUntil takes {to}, NoticeDeputyWasFrom {from}, NoticeDeputyWas both: the dates before a change.
	NoticeDeputyWasUntil Key = "notice.deputy_was_until"
	NoticeDeputyWasFrom  Key = "notice.deputy_was_from"
	NoticeDeputyWas      Key = "notice.deputy_was"
)

func init() {
	for locale, texts := range deputyCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var deputyCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicDeputy:         "Stellvertretung im Coaching",
		NoticeDeputySet:           "{deputy} vertritt {coach} im Coaching vom {from} bis {to}.",
		NoticeDeputySetFamily:     "Vom {from} bis {to} vertritt {deputy} {coach} als Coach von {student}.",
		NoticeDeputySetOwn:        "Vom {from} bis {to} vertritt {deputy} {coach} als deinen Coach.",
		NoticeDeputyChanged:       "Die Stellvertretung von {deputy} für {coach} gilt neu vom {from} bis {to} ({before}).",
		NoticeDeputyChangedFamily: "Die Stellvertretung von {deputy} für {coach} als Coach von {student} gilt neu vom {from} bis {to} ({before}).",
		NoticeDeputyChangedOwn:    "Die Stellvertretung von {deputy} für {coach} als deinen Coach gilt neu vom {from} bis {to} ({before}).",
		NoticeDeputyRemoved:       "Die Stellvertretung von {deputy} für {coach} ist beendet. Coach ist wieder {coach}.",
		NoticeDeputyOff:           "Die Stellvertretung von {deputy} für {coach} vom {from} bis {to} findet nicht statt.",
		NoticeDeputySome:          "Sie gilt für {n} Coachees.",
		NoticeDeputyOne:           "Sie gilt für einen Coachee.",
		NoticeDeputyWasUntil:      "bisher bis {to}",
		NoticeDeputyWasFrom:       "bisher ab {from}",
		NoticeDeputyWas:           "bisher {from} bis {to}",
	},
	FrCH: {
		NoticeTopicDeputy:         "Remplacement du coach",
		NoticeDeputySet:           "{deputy} remplace {coach} comme coach du {from} au {to}.",
		NoticeDeputySetFamily:     "Du {from} au {to}, {deputy} remplace {coach} comme coach de {student}.",
		NoticeDeputySetOwn:        "Du {from} au {to}, {deputy} remplace {coach}, ton coach.",
		NoticeDeputyChanged:       "Le remplacement de {coach} par {deputy} vaut désormais du {from} au {to} ({before}).",
		NoticeDeputyChangedFamily: "Le remplacement de {coach}, coach de {student}, par {deputy} vaut désormais du {from} au {to} ({before}).",
		NoticeDeputyChangedOwn:    "Le remplacement de {coach}, ton coach, par {deputy} vaut désormais du {from} au {to} ({before}).",
		NoticeDeputyRemoved:       "Le remplacement de {coach} par {deputy} est terminé. Le coach est de nouveau {coach}.",
		NoticeDeputyOff:           "Le remplacement de {coach} par {deputy} du {from} au {to} n'aura pas lieu.",
		NoticeDeputySome:          "Il vaut pour {n} coachees.",
		NoticeDeputyOne:           "Il vaut pour un seul coachee.",
		NoticeDeputyWasUntil:      "jusqu'ici jusqu'au {to}",
		NoticeDeputyWasFrom:       "jusqu'ici dès le {from}",
		NoticeDeputyWas:           "jusqu'ici du {from} au {to}",
	},
	ItCH: {
		NoticeTopicDeputy:         "Supplenza del coach",
		NoticeDeputySet:           "{deputy} sostituisce {coach} come coach dal {from} al {to}.",
		NoticeDeputySetFamily:     "Dal {from} al {to} {deputy} sostituisce {coach} come coach di {student}.",
		NoticeDeputySetOwn:        "Dal {from} al {to} {deputy} sostituisce {coach}, il tuo coach.",
		NoticeDeputyChanged:       "La supplenza di {deputy} per {coach} vale ora dal {from} al {to} ({before}).",
		NoticeDeputyChangedFamily: "La supplenza di {deputy} per {coach}, coach di {student}, vale ora dal {from} al {to} ({before}).",
		NoticeDeputyChangedOwn:    "La supplenza di {deputy} per {coach}, il tuo coach, vale ora dal {from} al {to} ({before}).",
		NoticeDeputyRemoved:       "La supplenza di {deputy} per {coach} è terminata. Il coach è di nuovo {coach}.",
		NoticeDeputyOff:           "La supplenza di {deputy} per {coach} dal {from} al {to} non avrà luogo.",
		NoticeDeputySome:          "Vale per {n} coachee.",
		NoticeDeputyOne:           "Vale per un solo coachee.",
		NoticeDeputyWasUntil:      "finora fino al {to}",
		NoticeDeputyWasFrom:       "finora dal {from}",
		NoticeDeputyWas:           "finora dal {from} al {to}",
	},
	En: {
		NoticeTopicDeputy:         "Coach deputy",
		NoticeDeputySet:           "{deputy} stands in for {coach} as coach from {from} to {to}.",
		NoticeDeputySetFamily:     "From {from} to {to} {deputy} stands in for {coach} as coach of {student}.",
		NoticeDeputySetOwn:        "From {from} to {to} {deputy} stands in for {coach}, your coach.",
		NoticeDeputyChanged:       "{deputy} now stands in for {coach} from {from} to {to} ({before}).",
		NoticeDeputyChangedFamily: "{deputy} now stands in for {coach} as coach of {student} from {from} to {to} ({before}).",
		NoticeDeputyChangedOwn:    "{deputy} now stands in for {coach}, your coach, from {from} to {to} ({before}).",
		NoticeDeputyRemoved:       "{deputy} no longer stands in for {coach}. {coach} is the coach again.",
		NoticeDeputyOff:           "{deputy} will not stand in for {coach} from {from} to {to}.",
		NoticeDeputySome:          "This holds for {n} coachees.",
		NoticeDeputyOne:           "This holds for one coachee.",
		NoticeDeputyWasUntil:      "until now to {to}",
		NoticeDeputyWasFrom:       "until now from {from}",
		NoticeDeputyWas:           "until now {from} to {to}",
	},
}
