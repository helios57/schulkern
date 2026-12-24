package i18n

// The texts of the notices of the absences (slice 6C.1; REQ-CUST-OPS-001, REQ-CUST-COMM-005): never the category or the note. {student} is the
// child's first name, {name} her full name, {days} and {before} the days ("Mo 16.11.2026, Nachmittag"), {actor} who reported it.
const (
	NoticeTopicStudentAbsence Key = "notice.topic.student_absence"
	// NoticeAbsenceReported, NoticeAbsenceWithdrawn and NoticeAbsenceShortened ({days} stay reported): to the other guardians with custody.
	NoticeAbsenceReported  Key = "notice.absence_reported"
	NoticeAbsenceWithdrawn Key = "notice.absence_withdrawn"
	NoticeAbsenceShortened Key = "notice.absence_shortened"
	// NoticeAbsenceReportedPast and NoticeAbsenceWithdrawnPast: the same about days that are over.
	NoticeAbsenceReportedPast  Key = "notice.absence_reported_past"
	NoticeAbsenceWithdrawnPast Key = "notice.absence_withdrawn_past"
	// NoticeAbsenceRequested: days that are over, to the secretary; NoticeAbsenceRestricted: a report that waits for a call, to the office.
	NoticeAbsenceRequested  Key = "notice.absence_requested"
	NoticeAbsenceRestricted Key = "notice.absence_restricted"
	// NoticeAbsenceConfirmed and NoticeAbsenceDeclined: the secretary's decision with her {reason}, to whoever reported it.
	NoticeAbsenceConfirmed Key = "notice.absence_confirmed"
	NoticeAbsenceDeclined  Key = "notice.absence_declined"
	// AbsenceRange: {first} and {last}; AbsenceMorning and AbsenceAfternoon follow the days.
	AbsenceRange     Key = "absence.range"
	AbsenceMorning   Key = "absence.morning"
	AbsenceAfternoon Key = "absence.afternoon"
	weekdaySaturday  Key = "weekday.6"
	weekdaySunday    Key = "weekday.7"
)

// WeekdayShort is the short name of a day, 1 for Monday to 7.
func WeekdayShort(day int) Key {
	switch day {
	case 6:
		return weekdaySaturday
	case 7:
		return weekdaySunday
	}
	return BusDay(day)
}

func init() {
	for locale, texts := range studentAbsenceCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var studentAbsenceCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicStudentAbsence:         "Absenz",
		NoticeAbsenceReported:      "{student} ist abgemeldet: {days}.",
		NoticeAbsenceWithdrawn:     "{student} wird wieder erwartet: {before}.",
		NoticeAbsenceShortened:     "{student} wird wieder erwartet: {before}. Weiterhin abgemeldet: {days}.",
		NoticeAbsenceReportedPast:  "{student} war abgemeldet: {days}.",
		NoticeAbsenceWithdrawnPast: "Für {student} zählt keine Absenz mehr: {before}.",
		NoticeAbsenceRequested:     "{actor} meldet {name} nachträglich ab: {days}. Bitte bestätigen oder ablehnen.",
		NoticeAbsenceRestricted:    "{actor} meldet {name} ab: {days}. Abholverbot: Bitte zuerst den anderen Elternteil anrufen. Bis dahin wird {student} erwartet.",
		NoticeAbsenceConfirmed:     "Die nachträglich gemeldete Absenz von {student} ist bestätigt: {days}. Begründung: «{reason}»",
		NoticeAbsenceDeclined:      "Die nachträglich gemeldete Absenz von {student} ist abgelehnt: {days}. Begründung: «{reason}»",
		AbsenceRange:               "{first} bis {last}",
		AbsenceMorning:             "Vormittag",
		AbsenceAfternoon:           "Nachmittag",
		weekdaySaturday:            "Sa",
		weekdaySunday:              "So",
	},
	FrCH: {
		NoticeTopicStudentAbsence:         "Absence",
		NoticeAbsenceReported:      "{student} est annoncé·e absent·e : {days}.",
		NoticeAbsenceWithdrawn:     "{student} est de nouveau attendu·e : {before}.",
		NoticeAbsenceShortened:     "{student} est de nouveau attendu·e : {before}. Toujours absent·e : {days}.",
		NoticeAbsenceReportedPast:  "{student} était annoncé·e absent·e : {days}.",
		NoticeAbsenceWithdrawnPast: "L'absence de {student} ne compte plus : {before}.",
		NoticeAbsenceRequested:     "{actor} annonce après coup l'absence de {name} : {days}. Merci de confirmer ou de refuser.",
		NoticeAbsenceRestricted:    "{actor} annonce l'absence de {name} : {days}. Interdiction de prise en charge : appelle d'abord l'autre parent. D'ici là, {student} est attendu·e.",
		NoticeAbsenceConfirmed:     "L'absence de {student} annoncée après coup est confirmée : {days}. Motif : « {reason} »",
		NoticeAbsenceDeclined:      "L'absence de {student} annoncée après coup est refusée : {days}. Motif : « {reason} »",
		AbsenceRange:               "du {first} au {last}",
		AbsenceMorning:             "matin",
		AbsenceAfternoon:           "après-midi",
		weekdaySaturday:            "Sa",
		weekdaySunday:              "Di",
	},
	ItCH: {
		NoticeTopicStudentAbsence:         "Assenza",
		NoticeAbsenceReported:      "È stata segnalata l'assenza di {student}: {days}.",
		NoticeAbsenceWithdrawn:     "{student} è di nuovo atteso/a: {before}.",
		NoticeAbsenceShortened:     "{student} è di nuovo atteso/a: {before}. Resta assente: {days}.",
		NoticeAbsenceReportedPast:  "{student} era assente: {days}.",
		NoticeAbsenceWithdrawnPast: "L'assenza di {student} non conta più: {before}.",
		NoticeAbsenceRequested:     "{actor} segnala in ritardo l'assenza di {name}: {days}. Conferma o rifiuta.",
		NoticeAbsenceRestricted:    "{actor} segnala l'assenza di {name}: {days}. Divieto di ritiro: chiama prima l'altro genitore. Fino ad allora {student} è atteso/a.",
		NoticeAbsenceConfirmed:     "L'assenza di {student} segnalata in ritardo è confermata: {days}. Motivo: «{reason}»",
		NoticeAbsenceDeclined:      "L'assenza di {student} segnalata in ritardo è rifiutata: {days}. Motivo: «{reason}»",
		AbsenceRange:               "dal {first} al {last}",
		AbsenceMorning:             "mattina",
		AbsenceAfternoon:           "pomeriggio",
		weekdaySaturday:            "Sa",
		weekdaySunday:              "Do",
	},
	En: {
		NoticeTopicStudentAbsence:         "Absence",
		NoticeAbsenceReported:      "{student} is reported absent: {days}.",
		NoticeAbsenceWithdrawn:     "{student} is expected again: {before}.",
		NoticeAbsenceShortened:     "{student} is expected again: {before}. Still reported absent: {days}.",
		NoticeAbsenceReportedPast:  "{student} was reported absent: {days}.",
		NoticeAbsenceWithdrawnPast: "{student} no longer counts as absent: {before}.",
		NoticeAbsenceRequested:     "{actor} reports {name} absent for days that are over: {days}. Please confirm or decline.",
		NoticeAbsenceRestricted:    "{actor} reports {name} absent: {days}. Pickup restriction: please call the other parent first. Until then {student} is expected.",
		NoticeAbsenceConfirmed:     "The absence of {student} reported afterwards is confirmed: {days}. Reason: “{reason}”",
		NoticeAbsenceDeclined:      "The absence of {student} reported afterwards is declined: {days}. Reason: “{reason}”",
		AbsenceRange:               "{first} to {last}",
		AbsenceMorning:             "morning",
		AbsenceAfternoon:           "afternoon",
		weekdaySaturday:            "Sat",
		weekdaySunday:              "Sun",
	},
}
