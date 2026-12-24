package i18n

// The notices of the announced visits (slice 7B.8, REQ-CUST-GOV-056).
const (
	// NoticeVisit takes {when}, which is NoticeVisitTomorrow, NoticeVisitOn or NoticeVisitOnWeekday, {where}, {name} and {parts}.
	NoticeTopicVisit     Key = "notice.topic_visit"
	NoticeVisit          Key = "notice.visit"
	NoticeVisitNoPlace   Key = "notice.visit_no_place"
	NoticeVisitTomorrow  Key = "notice.visit_tomorrow"
	NoticeVisitOn        Key = "notice.visit_on"
	NoticeVisitOnWeekday Key = "notice.visit_on_weekday"
	NoticeVisitNoTeam    Key = "notice.visit_no_team"
	NoticeVisitChanged   Key = "notice.visit_changed"
	NoticeVisitCancelled Key = "notice.visit_cancelled"
	NoticeVisitOver      Key = "notice.visit_over"
	NoticeVisitAnd       Key = "notice.visit_and"
)

func init() {
	for locale, texts := range visitCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var visitCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicVisit:     "Besuche",
		NoticeVisit:          "{when} Besuch, {where}: {name}, {parts}",
		NoticeVisitNoPlace:   "{when} Besuch: {name}, {parts}",
		NoticeVisitTomorrow:  "Morgen",
		NoticeVisitOn:        "Am {date}:",
		NoticeVisitOnWeekday: "Am {weekday}, {date}:",
		NoticeVisitNoTeam:    "Für diesen Tag ist dort niemand eingeteilt.",
		NoticeVisitChanged:   "Besuch geändert: {name}, {what} (vorher {before})",
		NoticeVisitCancelled: "Besuch abgesagt: {name}, {what}",
		NoticeVisitOver:      "Besuch vom {date}",
		NoticeVisitAnd:       "und",
	},
	FrCH: {
		NoticeTopicVisit:     "Visites",
		NoticeVisit:          "{when} visite, {where} : {name}, {parts}",
		NoticeVisitNoPlace:   "{when} visite : {name}, {parts}",
		NoticeVisitTomorrow:  "Demain",
		NoticeVisitOn:        "Le {date} :",
		NoticeVisitOnWeekday: "Le {weekday} {date} :",
		NoticeVisitNoTeam:    "Personne n'est prévu là-bas ce jour-là.",
		NoticeVisitChanged:   "Visite modifiée : {name}, {what} (avant {before})",
		NoticeVisitCancelled: "Visite annulée : {name}, {what}",
		NoticeVisitOver:      "Visite du {date}",
		NoticeVisitAnd:       "et",
	},
	ItCH: {
		NoticeTopicVisit:     "Visite",
		NoticeVisit:          "{when} visita, {where}: {name}, {parts}",
		NoticeVisitNoPlace:   "{when} visita: {name}, {parts}",
		NoticeVisitTomorrow:  "Domani",
		NoticeVisitOn:        "Il {date}:",
		NoticeVisitOnWeekday: "{weekday}, {date}:",
		NoticeVisitNoTeam:    "Per questo giorno là non è previsto nessuno.",
		NoticeVisitChanged:   "Visita modificata: {name}, {what} (prima {before})",
		NoticeVisitCancelled: "Visita annullata: {name}, {what}",
		NoticeVisitOver:      "Visita del {date}",
		NoticeVisitAnd:       "e",
	},
	En: {
		NoticeTopicVisit:     "Visits",
		NoticeVisit:          "{when} a visit, {where}: {name}, {parts}",
		NoticeVisitNoPlace:   "{when} a visit: {name}, {parts}",
		NoticeVisitTomorrow:  "Tomorrow",
		NoticeVisitOn:        "On {date}:",
		NoticeVisitOnWeekday: "On {weekday}, {date}:",
		NoticeVisitNoTeam:    "Nobody is planned there on that day.",
		NoticeVisitChanged:   "Visit changed: {name}, {what} (before: {before})",
		NoticeVisitCancelled: "Visit cancelled: {name}, {what}",
		NoticeVisitOver:      "Visit of {date}",
		NoticeVisitAnd:       "and",
	},
}
