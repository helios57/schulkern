package i18n

// The neutral titles of a child's calendar (slice 8A.7; REQ-CUST-COMM-008, -009): what a day holds, never why or what exactly.
const (
	CalendarMorning    Key = "calendar.morning"
	CalendarAfternoon  Key = "calendar.afternoon"
	CalendarWholeDay   Key = "calendar.whole_day"
	CalendarMeal       Key = "calendar.meal"
	CalendarConference Key = "calendar.conference"
)

func init() {
	for locale, texts := range childCalendarCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var childCalendarCatalogs = map[Locale]map[Key]string{
	DeCH: {CalendarMorning: "Schule am Vormittag", CalendarAfternoon: "Schule am Nachmittag", CalendarWholeDay: "Schule den ganzen Tag", CalendarMeal: "Mittagstisch", CalendarConference: "Elterngespräch"},
	FrCH: {CalendarMorning: "École le matin", CalendarAfternoon: "École l'après-midi", CalendarWholeDay: "École toute la journée", CalendarMeal: "Repas de midi", CalendarConference: "Entretien avec les parents"},
	ItCH: {CalendarMorning: "Scuola al mattino", CalendarAfternoon: "Scuola al pomeriggio", CalendarWholeDay: "Scuola tutto il giorno", CalendarMeal: "Mensa di mezzogiorno", CalendarConference: "Colloquio con i genitori"},
	En:   {CalendarMorning: "School in the morning", CalendarAfternoon: "School in the afternoon", CalendarWholeDay: "School all day", CalendarMeal: "Lunch at school", CalendarConference: "Parent-teacher conference"},
}
