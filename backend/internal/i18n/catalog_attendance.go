package i18n

// The week overview for the emergency folder (slice 7B.3, REQ-CUST-SAFE-014).
const (
	// AttendanceWeekOf takes {date}, AttendanceNoPlan {site} and AttendanceAsk {name}.
	AttendanceWeekTitle      Key = "attendance.week_title"
	AttendanceWeekFile       Key = "attendance.week_file"
	AttendanceWeekOf         Key = "attendance.week_of"
	AttendanceWeekNumbers    Key = "attendance.week_numbers"
	AttendanceWeekLegend     Key = "attendance.week_legend"
	AttendanceWeekFoot       Key = "attendance.week_foot"
	AttendanceNoPlan         Key = "attendance.no_plan"
	AttendanceAsk            Key = "attendance.ask"
	AttendanceNoLevel        Key = "attendance.no_level"
	AttendanceAdult          Key = "attendance.adult"
	AttendanceChildren       Key = "attendance.children"
	AttendanceAdults         Key = "attendance.adults"
	AttendanceAll            Key = "attendance.all"
	AttendanceMorningShort   Key = "attendance.morning_short"
	AttendanceMiddayShort    Key = "attendance.midday_short"
	AttendanceAfternoonShort Key = "attendance.afternoon_short"
)

func init() {
	for locale, texts := range attendanceCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var attendanceCatalogs = map[Locale]map[Key]string{
	DeCH: {
		AttendanceWeekTitle:      "Wer ist da",
		AttendanceWeekFile:       "wer-ist-da",
		AttendanceWeekOf:         "Woche vom {date}, nach Belegung und Einsatzplan, ohne Absenzen",
		AttendanceWeekNumbers:    "Feuerwehr 118 · Sanität 144 · Polizei 117",
		AttendanceWeekLegend:     "Ausgefüllt: da · leeres Kästchen: nur einen Teil der Zeit da; wer da an zwei Standorten ist, zählt dort, wo er länger ist · V Vormittag, M Mittag, N Nachmittag",
		AttendanceWeekFoot:       "Vertraulich. In den Notfallordner, alte Seite vernichten.",
		AttendanceNoPlan:         "Für {site} ist kein Einsatzplan erfasst. Darum fehlen die Erwachsenen.",
		AttendanceAsk:            "Ohne Zahlen, nicht für den Notfallordner. Den Stand für die Feuerwehr gibt {name}.",
		AttendanceNoLevel:        "Ohne Stufe",
		AttendanceAdult:          "erwachsen",
		AttendanceChildren:       "Kinder",
		AttendanceAdults:         "Erwachsene",
		AttendanceAll:            "Alle",
		AttendanceMorningShort:   "V",
		AttendanceMiddayShort:    "M",
		AttendanceAfternoonShort: "N",
	},
	FrCH: {
		AttendanceWeekTitle:      "Qui est là",
		AttendanceWeekFile:       "qui-est-la",
		AttendanceWeekOf:         "Semaine du {date}, selon les demi-journées réservées et le plan de présence, sans les absences",
		AttendanceWeekNumbers:    "Pompiers 118 · Ambulance 144 · Police 117",
		AttendanceWeekLegend:     "Plein : présent · case vide : présent une partie du temps ; qui est alors sur deux sites compte là où il reste le plus longtemps · Ma matin, Mi midi, Ap après-midi",
		AttendanceWeekFoot:       "Confidentiel. À mettre dans le classeur d'urgence, détruire l'ancienne page.",
		AttendanceNoPlan:         "Aucun plan de présence pour {site}. Les adultes manquent donc.",
		AttendanceAsk:            "Sans chiffres, pas pour le classeur d'urgence. {name} donne l'état aux pompiers.",
		AttendanceNoLevel:        "Sans niveau",
		AttendanceAdult:          "adulte",
		AttendanceChildren:       "Enfants",
		AttendanceAdults:         "Adultes",
		AttendanceAll:            "Tous",
		AttendanceMorningShort:   "Ma",
		AttendanceMiddayShort:    "Mi",
		AttendanceAfternoonShort: "Ap",
	},
	ItCH: {
		AttendanceWeekTitle:      "Chi c'è",
		AttendanceWeekFile:       "chi-c-e",
		AttendanceWeekOf:         "Settimana dal {date}, secondo le mezze giornate prenotate e il piano di presenza, senza assenze",
		AttendanceWeekNumbers:    "Pompieri 118 · Ambulanza 144 · Polizia 117",
		AttendanceWeekLegend:     "Pieno: presente · casella vuota: presente solo in parte; chi è allora in due sedi conta dove resta più a lungo · Ma mattina, Me mezzogiorno, Po pomeriggio",
		AttendanceWeekFoot:       "Confidenziale. Nel raccoglitore di emergenza, distruggere la pagina vecchia.",
		AttendanceNoPlan:         "Per {site} non è registrato alcun piano di presenza. Per questo mancano gli adulti.",
		AttendanceAsk:            "Senza cifre, non per il raccoglitore di emergenza. {name} dà lo stato ai pompieri.",
		AttendanceNoLevel:        "Senza livello",
		AttendanceAdult:          "adulto",
		AttendanceChildren:       "Bambini",
		AttendanceAdults:         "Adulti",
		AttendanceAll:            "Tutti",
		AttendanceMorningShort:   "Ma",
		AttendanceMiddayShort:    "Me",
		AttendanceAfternoonShort: "Po",
	},
	En: {
		AttendanceWeekTitle:      "Who is here",
		AttendanceWeekFile:       "who-is-here",
		AttendanceWeekOf:         "Week of {date}, by the booked half-days and the staff plan, without absences",
		AttendanceWeekNumbers:    "Fire brigade 118 · Ambulance 144 · Police 117",
		AttendanceWeekLegend:     "Filled: here · empty box: here only part of the time; whoever is at two sites then counts where she is longer · M morning, D midday, A afternoon",
		AttendanceWeekFoot:       "Confidential. For the emergency folder, destroy the old page.",
		AttendanceNoPlan:         "No staff plan is entered for {site}. That is why the adults are missing.",
		AttendanceAsk:            "Without numbers, not for the emergency folder. {name} gives the state to the fire brigade.",
		AttendanceNoLevel:        "No level",
		AttendanceAdult:          "adult",
		AttendanceChildren:       "Children",
		AttendanceAdults:         "Adults",
		AttendanceAll:            "Everybody",
		AttendanceMorningShort:   "M",
		AttendanceMiddayShort:    "D",
		AttendanceAfternoonShort: "A",
	},
}
