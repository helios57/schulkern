package i18n

import (
	"strconv"
	"time"
)

// The notices about the dates of the school year (REQ-CUST-COMM-021): {title}, {before} and {after}, the days as numbers with time and place.
const (
	NoticeTopicDates    Key = "notice.topic.dates"
	NoticeDateNew       Key = "notice.dates.new"
	NoticeDateMoved     Key = "notice.dates.moved"
	NoticeDateCancelled Key = "notice.dates.cancelled"

	// Who of the team is there (REQ-CUST-COMM-030): {by} is who entered or left.
	NoticeDateEntered  Key = "notice.dates.entered"
	NoticeDateTakenOff Key = "notice.dates.taken_off"
	NoticeDateSelfIn   Key = "notice.dates.self_in"
	NoticeDateSelfOut  Key = "notice.dates.self_out"

	// The dates of the next school year, early for the team (REQ-CUST-GOV-079, -080): {year}, {after} the deadline or the changes, {about} a date.
	NoticeDatesPartOpen       Key = "notice.dates.part_open"
	NoticeDatesPartOpenUntil  Key = "notice.dates.part_open_until"
	NoticeDatesPartWithdrawn  Key = "notice.dates.part_withdrawn"
	NoticeDatesPartDeadline   Key = "notice.dates.part_deadline"
	NoticeDatesPartNews       Key = "notice.dates.part_news"
	NoticeDatesPartTold       Key = "notice.dates.part_told"
	NoticeDatesPartReminder   Key = "notice.dates.part_reminder"
	NoticeDatesPartFeedback   Key = "notice.dates.part_feedback"
	NoticeDatesPartFeedbackOn Key = "notice.dates.part_feedback_on"

	// The letter with the dates (REQ-CUST-COMM-024): DateLetterTitle takes {year}, DateLetterFor {names}, DateLetterFrom {time} and DateLetterMoved {days}.
	DateLetterTitle  Key = "dates.letter.title"
	DateLetterFamily Key = "dates.letter.family"
	DateLetterFor    Key = "dates.letter.for"
	DateLetterFrom   Key = "dates.letter.from"
	DateLetterMoved  Key = "dates.letter.moved"
	DateLetterNone   Key = "dates.letter.none"
	DateLetterFile   Key = "dates.letter.file"
)

// DateDay is the short name of a weekday.
func DateDay(d time.Weekday) Key { return Key("dates.day." + strconv.Itoa(int(d))) }

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func datesCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeDateEntered:         "Du bist am Termin dabei: {title}, {after}",
			NoticeDateTakenOff:        "Du bist am Termin nicht mehr dabei: {title}, {before}",
			NoticeDateSelfIn:          "{by} hat sich am Termin eingetragen: {title}, {after}",
			NoticeDateSelfOut:         "{by} ist am Termin nicht mehr dabei: {title}, {after}",
			NoticeDatesPartOpen:       "Die Termine des Schuljahres {year} sind für dich bereit. Bitte schau sie an und bestätige sie.",
			NoticeDatesPartOpenUntil:  "Die Termine des Schuljahres {year} sind für dich bereit. Bitte schau sie an und bestätige sie bis am {after}.",
			NoticeDatesPartWithdrawn:  "Die Termine des Schuljahres {year} sind noch nicht so weit: Du siehst sie im Moment nicht mehr.",
			NoticeDatesPartDeadline:   "Bitte bestätige die Termine des Schuljahres {year} bis am {after}.",
			NoticeDatesPartNews:       "Geänderte Termine im Schuljahr {year}, bitte bestätige sie:\n{after}",
			NoticeDatesPartTold:       "Geänderte Termine im Schuljahr {year}:\n{after}",
			NoticeDatesPartReminder:   "Du hast die Termine des Schuljahres {year} noch nicht bestätigt (Frist {after}).",
			NoticeDatesPartFeedback:   "{by} hat eine Rückmeldung zu den Terminen des Schuljahres {year} geschrieben.",
			NoticeDatesPartFeedbackOn: "{by} hat eine Rückmeldung zu einem Termin des Schuljahres {year} geschrieben: {about}",
			NoticeTopicDates:          "Termine der Schule",
			NoticeDateMoved:           "{title}: neu {after} (bisher {before})",
			NoticeDateCancelled:       "{title} vom {before} ist für dich abgesagt",
			NoticeDateNew:             "Neuer Termin: {title}, {after}",
			DateLetterTitle:           "Termine des Schuljahres {year}",
			DateLetterFamily:          "Familie von {names}",
			DateLetterFor:             "Für {names}",
			DateLetterFrom:            "ab {time}",
			DateLetterMoved:           "verschoben vom {days}",
			DateLetterNone:            "Keine Termine.",
			DateLetterFile:            "termine",
			"dates.day.0":             "So",
			"dates.day.1":             "Mo",
			"dates.day.2":             "Di",
			"dates.day.3":             "Mi",
			"dates.day.4":             "Do",
			"dates.day.5":             "Fr",
			"dates.day.6":             "Sa",
		},
		FrCH: {
			NoticeDateEntered:         "Tu participes à cette date: {title}, {after}",
			NoticeDateTakenOff:        "Tu ne participes plus à cette date: {title}, {before}",
			NoticeDateSelfIn:          "{by} s'est inscrit·e à la date: {title}, {after}",
			NoticeDateSelfOut:         "{by} ne participe plus à la date: {title}, {after}",
			NoticeDatesPartOpen:       "Les dates de l'année scolaire {year} sont prêtes pour toi. Regarde-les et confirme-les.",
			NoticeDatesPartOpenUntil:  "Les dates de l'année scolaire {year} sont prêtes pour toi. Regarde-les et confirme-les jusqu'au {after}.",
			NoticeDatesPartWithdrawn:  "Les dates de l'année scolaire {year} ne sont pas encore prêtes: tu ne les vois plus pour le moment.",
			NoticeDatesPartDeadline:   "Confirme les dates de l'année scolaire {year} jusqu'au {after}.",
			NoticeDatesPartNews:       "Dates modifiées de l'année scolaire {year}, à confirmer:\n{after}",
			NoticeDatesPartTold:       "Dates modifiées de l'année scolaire {year}:\n{after}",
			NoticeDatesPartReminder:   "Tu n'as pas encore confirmé les dates de l'année scolaire {year} (délai {after}).",
			NoticeDatesPartFeedback:   "{by} a écrit un retour sur les dates de l'année scolaire {year}.",
			NoticeDatesPartFeedbackOn: "{by} a écrit un retour sur une date de l'année scolaire {year}: {about}",
			NoticeTopicDates:          "Dates de l'école",
			NoticeDateMoved:           "{title}: nouvelle date {after} (jusqu'ici {before})",
			NoticeDateCancelled:       "{title} du {before} est annulé pour toi",
			NoticeDateNew:             "Nouvelle date: {title}, {after}",
			DateLetterTitle:           "Dates de l'année scolaire {year}",
			DateLetterFamily:          "Famille de {names}",
			DateLetterFor:             "Pour {names}",
			DateLetterFrom:            "dès {time}",
			DateLetterMoved:           "déplacé du {days}",
			DateLetterNone:            "Aucune date.",
			DateLetterFile:            "dates",
			"dates.day.0":             "di",
			"dates.day.1":             "lu",
			"dates.day.2":             "ma",
			"dates.day.3":             "me",
			"dates.day.4":             "je",
			"dates.day.5":             "ve",
			"dates.day.6":             "sa",
		},
		ItCH: {
			NoticeDateEntered:         "Partecipi a questa data: {title}, {after}",
			NoticeDateTakenOff:        "Non partecipi più a questa data: {title}, {before}",
			NoticeDateSelfIn:          "{by} partecipa alla data: {title}, {after}",
			NoticeDateSelfOut:         "{by} non partecipa più alla data: {title}, {after}",
			NoticeDatesPartOpen:       "Le date dell'anno scolastico {year} sono pronte per te. Guardale e confermale.",
			NoticeDatesPartOpenUntil:  "Le date dell'anno scolastico {year} sono pronte per te. Guardale e confermale entro il {after}.",
			NoticeDatesPartWithdrawn:  "Le date dell'anno scolastico {year} non sono ancora pronte: per ora non le vedi più.",
			NoticeDatesPartDeadline:   "Conferma le date dell'anno scolastico {year} entro il {after}.",
			NoticeDatesPartNews:       "Date modificate dell'anno scolastico {year}, da confermare:\n{after}",
			NoticeDatesPartTold:       "Date modificate dell'anno scolastico {year}:\n{after}",
			NoticeDatesPartReminder:   "Non hai ancora confermato le date dell'anno scolastico {year} (termine {after}).",
			NoticeDatesPartFeedback:   "{by} ha scritto un riscontro sulle date dell'anno scolastico {year}.",
			NoticeDatesPartFeedbackOn: "{by} ha scritto un riscontro su una data dell'anno scolastico {year}: {about}",
			NoticeTopicDates:          "Date della scuola",
			NoticeDateMoved:           "{title}: nuova data {after} (finora {before})",
			NoticeDateCancelled:       "{title} del {before} è annullato per te",
			NoticeDateNew:             "Nuova data: {title}, {after}",
			DateLetterTitle:           "Date dell'anno scolastico {year}",
			DateLetterFamily:          "Famiglia di {names}",
			DateLetterFor:             "Per {names}",
			DateLetterFrom:            "dalle {time}",
			DateLetterMoved:           "spostato dal {days}",
			DateLetterNone:            "Nessuna data.",
			DateLetterFile:            "date",
			"dates.day.0":             "do",
			"dates.day.1":             "lu",
			"dates.day.2":             "ma",
			"dates.day.3":             "me",
			"dates.day.4":             "gi",
			"dates.day.5":             "ve",
			"dates.day.6":             "sa",
		},
		En: {
			NoticeDateEntered:         "You are there on this date: {title}, {after}",
			NoticeDateTakenOff:        "You are no longer there on this date: {title}, {before}",
			NoticeDateSelfIn:          "{by} will be there on the date: {title}, {after}",
			NoticeDateSelfOut:         "{by} will no longer be there on the date: {title}, {after}",
			NoticeDatesPartOpen:       "The dates of the school year {year} are ready for you. Please look at them and confirm them.",
			NoticeDatesPartOpenUntil:  "The dates of the school year {year} are ready for you. Please look at them and confirm them by {after}.",
			NoticeDatesPartWithdrawn:  "The dates of the school year {year} are not ready yet: you do not see them for now.",
			NoticeDatesPartDeadline:   "Please confirm the dates of the school year {year} by {after}.",
			NoticeDatesPartNews:       "Changed dates in the school year {year}, please confirm them:\n{after}",
			NoticeDatesPartTold:       "Changed dates in the school year {year}:\n{after}",
			NoticeDatesPartReminder:   "You have not confirmed the dates of the school year {year} yet (deadline {after}).",
			NoticeDatesPartFeedback:   "{by} wrote back about the dates of the school year {year}.",
			NoticeDatesPartFeedbackOn: "{by} wrote back about a date of the school year {year}: {about}",
			NoticeTopicDates:          "School dates",
			NoticeDateMoved:           "{title}: now {after} (before {before})",
			NoticeDateCancelled:       "{title} on {before} is cancelled for you",
			NoticeDateNew:             "New date: {title}, {after}",
			DateLetterTitle:           "Dates of the school year {year}",
			DateLetterFamily:          "Family of {names}",
			DateLetterFor:             "For {names}",
			DateLetterFrom:            "from {time}",
			DateLetterMoved:           "moved from {days}",
			DateLetterNone:            "No dates.",
			DateLetterFile:            "dates",
			"dates.day.0":             "Su",
			"dates.day.1":             "Mo",
			"dates.day.2":             "Tu",
			"dates.day.3":             "We",
			"dates.day.4":             "Th",
			"dates.day.5":             "Fr",
			"dates.day.6":             "Sa",
		},
	}
}
