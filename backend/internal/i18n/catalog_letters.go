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
	// The confirmations for the communes (REQ-CUST-COMM-035 to -039): the notice to the office, the title and the name of the file with {commune}, and the email with {school}.
	NoticeConfirmations Key = "notice.letters.confirmations"
	CommuneFile         Key = "communes.file"
	CommuneMailSubject  Key = "communes.mail.subject"
	CommuneMailText     Key = "communes.mail.text"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func letterCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeLetter:        "Die Schule hat dir einen Brief geschickt.",
			LetterFunction:      "Schulleitung",
			LetterFamily:        "Liebe Familie {name}",
			LetterGreeting:      "Guten Tag {names}",
			LetterAnd:           " und ",
			LetterDay:           "{day} {month} {year}",
			LetterFirstOf:       "1.",
			LetterDaysMonth:     "vom {first} bis {last} {month} {year}",
			LetterDays:          "vom {first} bis {last}",
			LetterDayOne:        "am {day}",
			LetterPlaceDate:     "{place}, {date}",
			LetterDateAlone:     "{date}",
			NoticeConfirmations: "Die Bestätigungen für die Schulgemeinden sind bereit zum Prüfen.",
			CommuneFile:         "Bestätigungen {commune}",
			CommuneMailSubject:  "Bestätigungen der {school}",
			CommuneMailText:     "Guten Tag\n\nIm Anhang finden Sie Bestätigungen der {school}, eine Datei pro Kind.\n\nFreundliche Grüsse\n{school}\n",
		},
		FrCH: {
			NoticeLetter:        "L'école t'a envoyé une lettre.",
			LetterFunction:      "Direction de l'école",
			LetterFamily:        "Chère famille {name}",
			LetterGreeting:      "Bonjour {names}",
			LetterAnd:           " et ",
			LetterDay:           "{day} {month} {year}",
			LetterFirstOf:       "1er",
			LetterDaysMonth:     "du {first} au {last} {month} {year}",
			LetterDays:          "du {first} au {last}",
			LetterDayOne:        "le {day}",
			LetterPlaceDate:     "{place}, le {date}",
			LetterDateAlone:     "le {date}",
			NoticeConfirmations: "Les attestations pour les communes scolaires sont prêtes à être contrôlées.",
			CommuneFile:         "Attestations {commune}",
			CommuneMailSubject:  "Attestations de {school}",
			CommuneMailText:     "Bonjour\n\nVous trouverez en annexe des attestations de {school}, un fichier par enfant.\n\nMeilleures salutations\n{school}\n",
		},
		ItCH: {
			NoticeLetter:        "La scuola ti ha inviato una lettera.",
			LetterFunction:      "Direzione della scuola",
			LetterFamily:        "Cara famiglia {name}",
			LetterGreeting:      "Buongiorno {names}",
			LetterAnd:           " e ",
			LetterDay:           "{day} {month} {year}",
			LetterFirstOf:       "1°",
			LetterDaysMonth:     "nei giorni {first}–{last} {month} {year}",
			LetterDays:          "nei giorni {first} – {last}",
			LetterDayOne:        "in data {day}",
			LetterPlaceDate:     "{place}, {date}",
			LetterDateAlone:     "{date}",
			NoticeConfirmations: "Le attestazioni per i comuni scolastici sono pronte per il controllo.",
			CommuneFile:         "Attestazioni {commune}",
			CommuneMailSubject:  "Attestazioni di {school}",
			CommuneMailText:     "Buongiorno\n\nIn allegato trova le attestazioni di {school}, un file per bambino.\n\nCordiali saluti\n{school}\n",
		},
		En: {
			NoticeLetter:        "The school has sent you a letter.",
			LetterFunction:      "Head of school",
			LetterFamily:        "Dear {name} family",
			LetterGreeting:      "Dear {names}",
			LetterAnd:           " and ",
			LetterDay:           "{day} {month} {year}",
			LetterFirstOf:       "1",
			LetterDaysMonth:     "from {first} to {last} {month} {year}",
			LetterDays:          "from {first} to {last}",
			LetterDayOne:        "on {day}",
			LetterPlaceDate:     "{place}, {date}",
			LetterDateAlone:     "{date}",
			NoticeConfirmations: "The confirmations for the communes are ready to be checked.",
			CommuneFile:         "Confirmations {commune}",
			CommuneMailSubject:  "Confirmations from {school}",
			CommuneMailText:     "Hello\n\nPlease find attached confirmations from {school}, one file per child.\n\nKind regards\n{school}\n",
		},
	}
}
