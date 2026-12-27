package i18n

// The letters of the school (REQ-CUST-COMM-031 to -034). LetterDay takes {day}, {month} and {year}, LetterDaysMonth {first}, {last}, {month} and {year} of days in one month, LetterDays and
// LetterDayOne whole days ({first}, {last}; {day}), LetterFamily the {name} of the family, LetterGreeting the {names}, LetterAnd stands between two names. The notice names nobody.
const (
	NoticeLetter    Key = "notice.letters.sent"
	LetterFunction  Key = "letters.function"
	LetterFamily    Key = "letters.family"
	LetterGreeting  Key = "letters.greeting"
	LetterAnd       Key = "letters.and"
	LetterDay       Key = "letters.day"
	LetterFirstOf   Key = "letters.first"
	LetterDaysMonth Key = "letters.days.month"
	LetterDays      Key = "letters.days"
	LetterDayOne    Key = "letters.days.one"
	LetterPlaceDate Key = "letters.place"
	LetterDateAlone Key = "letters.date"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func letterCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeLetter:    "Die Schule hat dir einen Brief geschickt.",
			LetterFunction:  "Schulleitung",
			LetterFamily:    "Liebe Familie {name}",
			LetterGreeting:  "Guten Tag {names}",
			LetterAnd:       " und ",
			LetterDay:       "{day} {month} {year}",
			LetterFirstOf:   "1.",
			LetterDaysMonth: "vom {first} bis {last} {month} {year}",
			LetterDays:      "vom {first} bis {last}",
			LetterDayOne:    "am {day}",
			LetterPlaceDate: "{place}, {date}",
			LetterDateAlone: "{date}",
		},
		FrCH: {
			NoticeLetter:    "L'école t'a envoyé une lettre.",
			LetterFunction:  "Direction de l'école",
			LetterFamily:    "Chère famille {name}",
			LetterGreeting:  "Bonjour {names}",
			LetterAnd:       " et ",
			LetterDay:       "{day} {month} {year}",
			LetterFirstOf:   "1er",
			LetterDaysMonth: "du {first} au {last} {month} {year}",
			LetterDays:      "du {first} au {last}",
			LetterDayOne:    "le {day}",
			LetterPlaceDate: "{place}, le {date}",
			LetterDateAlone: "le {date}",
		},
		ItCH: {
			NoticeLetter:    "La scuola ti ha inviato una lettera.",
			LetterFunction:  "Direzione della scuola",
			LetterFamily:    "Cara famiglia {name}",
			LetterGreeting:  "Buongiorno {names}",
			LetterAnd:       " e ",
			LetterDay:       "{day} {month} {year}",
			LetterFirstOf:   "1°",
			LetterDaysMonth: "nei giorni {first}–{last} {month} {year}",
			LetterDays:      "nei giorni {first} – {last}",
			LetterDayOne:    "in data {day}",
			LetterPlaceDate: "{place}, {date}",
			LetterDateAlone: "{date}",
		},
		En: {
			NoticeLetter:    "The school has sent you a letter.",
			LetterFunction:  "Head of school",
			LetterFamily:    "Dear {name} family",
			LetterGreeting:  "Dear {names}",
			LetterAnd:       " and ",
			LetterDay:       "{day} {month} {year}",
			LetterFirstOf:   "1",
			LetterDaysMonth: "from {first} to {last} {month} {year}",
			LetterDays:      "from {first} to {last}",
			LetterDayOne:    "on {day}",
			LetterPlaceDate: "{place}, {date}",
			LetterDateAlone: "{date}",
		},
	}
}
