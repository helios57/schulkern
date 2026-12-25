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

func init() {
	for locale, texts := range datesCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var datesCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicDates:    "Termine der Schule",
		NoticeDateMoved:     "{title}: neu {after} (bisher {before})",
		NoticeDateCancelled: "{title} vom {before} ist für dich abgesagt",
		NoticeDateNew:       "Neuer Termin: {title}, {after}",
		DateLetterTitle:     "Termine des Schuljahres {year}",
		DateLetterFamily:    "Familie von {names}",
		DateLetterFor:       "Für {names}",
		DateLetterFrom:      "ab {time}",
		DateLetterMoved:     "verschoben vom {days}",
		DateLetterNone:      "Keine Termine.",
		DateLetterFile:      "termine",
		"dates.day.0":       "So",
		"dates.day.1":       "Mo",
		"dates.day.2":       "Di",
		"dates.day.3":       "Mi",
		"dates.day.4":       "Do",
		"dates.day.5":       "Fr",
		"dates.day.6":       "Sa",
	},
	FrCH: {
		NoticeTopicDates:    "Dates de l'école",
		NoticeDateMoved:     "{title}: nouvelle date {after} (jusqu'ici {before})",
		NoticeDateCancelled: "{title} du {before} est annulé pour toi",
		NoticeDateNew:       "Nouvelle date: {title}, {after}",
		DateLetterTitle:     "Dates de l'année scolaire {year}",
		DateLetterFamily:    "Famille de {names}",
		DateLetterFor:       "Pour {names}",
		DateLetterFrom:      "dès {time}",
		DateLetterMoved:     "déplacé du {days}",
		DateLetterNone:      "Aucune date.",
		DateLetterFile:      "dates",
		"dates.day.0":       "di",
		"dates.day.1":       "lu",
		"dates.day.2":       "ma",
		"dates.day.3":       "me",
		"dates.day.4":       "je",
		"dates.day.5":       "ve",
		"dates.day.6":       "sa",
	},
	ItCH: {
		NoticeTopicDates:    "Date della scuola",
		NoticeDateMoved:     "{title}: nuova data {after} (finora {before})",
		NoticeDateCancelled: "{title} del {before} è annullato per te",
		NoticeDateNew:       "Nuova data: {title}, {after}",
		DateLetterTitle:     "Date dell'anno scolastico {year}",
		DateLetterFamily:    "Famiglia di {names}",
		DateLetterFor:       "Per {names}",
		DateLetterFrom:      "dalle {time}",
		DateLetterMoved:     "spostato dal {days}",
		DateLetterNone:      "Nessuna data.",
		DateLetterFile:      "date",
		"dates.day.0":       "do",
		"dates.day.1":       "lu",
		"dates.day.2":       "ma",
		"dates.day.3":       "me",
		"dates.day.4":       "gi",
		"dates.day.5":       "ve",
		"dates.day.6":       "sa",
	},
	En: {
		NoticeTopicDates:    "School dates",
		NoticeDateMoved:     "{title}: now {after} (before {before})",
		NoticeDateCancelled: "{title} on {before} is cancelled for you",
		NoticeDateNew:       "New date: {title}, {after}",
		DateLetterTitle:     "Dates of the school year {year}",
		DateLetterFamily:    "Family of {names}",
		DateLetterFor:       "For {names}",
		DateLetterFrom:      "from {time}",
		DateLetterMoved:     "moved from {days}",
		DateLetterNone:      "No dates.",
		DateLetterFile:      "dates",
		"dates.day.0":       "Su",
		"dates.day.1":       "Mo",
		"dates.day.2":       "Tu",
		"dates.day.3":       "We",
		"dates.day.4":       "Th",
		"dates.day.5":       "Fr",
		"dates.day.6":       "Sa",
	},
}
