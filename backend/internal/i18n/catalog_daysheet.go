package i18n

// The texts of the day sheet *Tagblatt* as A4 PDF (slice 2E.6; REQ-CUST-ACAD-034; UJ-17.S65, E34).
const (
	// DaySheetTitle takes {day} (the weekday, with the date when the sheet has one) and {n} (the epoch).
	DaySheetTitle Key = "daysheet.title"
	// The weekdays, Monday to Friday, in full.
	DaySheetDay1 Key = "daysheet.day.1"
	DaySheetDay2 Key = "daysheet.day.2"
	DaySheetDay3 Key = "daysheet.day.3"
	DaySheetDay4 Key = "daysheet.day.4"
	DaySheetDay5 Key = "daysheet.day.5"
	// DaySheetNotes heads the empty column for notes by hand.
	DaySheetNotes Key = "daysheet.notes"
	// DaySheetNotThere stands in a cell of a student marked *nicht da*.
	DaySheetNotThere Key = "daysheet.not_there"
	// DaySheetGrid is the label of the time grid in the header, shown when the school has more than one.
	DaySheetGrid Key = "daysheet.grid"
	// The notice about a child missing in a module, to the module's teachers and her coach: {name}, {module}, {time}.
	NoticeTopicModuleMissing Key = "topic.module_missing"
	NoticeModuleMissing      Key = "notice.module_missing"
	NoticeModuleArrived      Key = "notice.module_arrived"
	// The view *Team* (#565): TeamSheetTitle takes {day} and {n}, TeamSheetPresent {n}, TeamSheetBy {name}.
	TeamSheetTitle    Key = "teamsheet.title"
	TeamSheetSite     Key = "teamsheet.site"
	TeamSheetLevel    Key = "teamsheet.level"
	TeamSheetPresent  Key = "teamsheet.present"
	TeamSheetRemind   Key = "teamsheet.remind"
	TeamSheetNotes    Key = "teamsheet.notes"
	TeamSheetCoaching Key = "teamsheet.coaching"
	TeamSheetSub      Key = "teamsheet.substitute"
	TeamSheetBy       Key = "teamsheet.by"
	TeamSheetOpen     Key = "teamsheet.open"
	TeamSheetWith     Key = "teamsheet.with"
	TeamSheetLegend   Key = "teamsheet.legend"
	// The notices about a substitute: {what}, {when}.
	NoticeTopicTeamDay  Key = "topic.team_day"
	NoticeSubstituteIn  Key = "notice.substitute_in"
	NoticeSubstituteOut Key = "notice.substitute_out"
	// NoticeSubstituteGone takes {name} too, who stood in.
	NoticeSubstituteGone Key = "notice.substitute_gone"
	// TeamSheetOffering stands for an offering whose title the reader may not know.
	TeamSheetOffering Key = "teamsheet.offering"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func daySheetCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicModuleMissing: "Check-in im Modul", NoticeModuleMissing: "{name} fehlt im Modul {module} ({time}).", NoticeModuleArrived: "{name} ist im Modul {module} eingetroffen ({time}).",
			DaySheetTitle: "Tagblatt · {day} · Epoche {n}",
			DaySheetDay1:  "Montag", DaySheetDay2: "Dienstag", DaySheetDay3: "Mittwoch", DaySheetDay4: "Donnerstag", DaySheetDay5: "Freitag",
			DaySheetNotes: "Notizen", DaySheetNotThere: "nicht da", DaySheetGrid: "Zeitraster",
			TeamSheetTitle: "Tagblatt Team · {day} · Epoche {n}", TeamSheetSite: "Standort", TeamSheetLevel: "Stufe", TeamSheetPresent: "Heute da: {n}",
			TeamSheetRemind: "Erinnern", TeamSheetNotes: "Notizen für diesen Tag", TeamSheetCoaching: "Coaching", TeamSheetSub: "(Stv.)", TeamSheetBy: "vertreten durch {name}",
			TeamSheetOpen: "offen", TeamSheetWith: "mit {name}",
			TeamSheetLegend:    "Gelb mit «–»: arbeitet dann nicht. Weiss mit grauer Nummer: da und noch nicht eingeteilt. Grau: an einem anderen Ort im Einsatz. Nur für das Team.",
			NoticeTopicTeamDay: "Tagblatt Team",
			NoticeSubstituteIn: "Du übernimmst eine Stellvertretung: {what} ({when}).", NoticeSubstituteOut: "Deine Stellvertretung ist aufgehoben: {what} ({when}).",
			NoticeSubstituteGone: "{name} arbeitet dann nicht mehr hier und fällt als Stellvertretung weg: {what} ({when}).", TeamSheetOffering: "Angebot",
		},
		FrCH: {
			NoticeTopicModuleMissing: "Présence au module", NoticeModuleMissing: "{name} manque au module {module} ({time}).", NoticeModuleArrived: "{name} est arrivé(e) au module {module} ({time}).",
			DaySheetTitle: "Feuille du jour · {day} · Époque {n}",
			DaySheetDay1:  "lundi", DaySheetDay2: "mardi", DaySheetDay3: "mercredi", DaySheetDay4: "jeudi", DaySheetDay5: "vendredi",
			DaySheetNotes: "Notes", DaySheetNotThere: "pas là", DaySheetGrid: "Grille horaire",
			TeamSheetTitle: "Feuille du jour de l’équipe · {day} · Époque {n}", TeamSheetSite: "Site", TeamSheetLevel: "Degré", TeamSheetPresent: "Présents aujourd’hui : {n}",
			TeamSheetRemind: "Rappels", TeamSheetNotes: "Notes pour ce jour", TeamSheetCoaching: "Coaching", TeamSheetSub: "(rempl.)", TeamSheetBy: "remplacé par {name}",
			TeamSheetOpen: "à pourvoir", TeamSheetWith: "avec {name}",
			TeamSheetLegend:    "Jaune avec «–» : ne travaille pas à ce moment. Blanc avec un numéro gris : présent, sans tâche attribuée. Gris : au travail ailleurs. Réservé à l’équipe.",
			NoticeTopicTeamDay: "Feuille du jour de l’équipe",
			NoticeSubstituteIn: "Tu assures un remplacement : {what} ({when}).", NoticeSubstituteOut: "Ton remplacement est annulé : {what} ({when}).",
			NoticeSubstituteGone: "{name} ne travaille plus ici à cette date et n’assure plus le remplacement : {what} ({when}).", TeamSheetOffering: "Offre",
		},
		ItCH: {
			NoticeTopicModuleMissing: "Presenza al modulo", NoticeModuleMissing: "{name} manca al modulo {module} ({time}).", NoticeModuleArrived: "{name} è arrivato/a al modulo {module} ({time}).",
			DaySheetTitle: "Foglio del giorno · {day} · Epoca {n}",
			DaySheetDay1:  "lunedì", DaySheetDay2: "martedì", DaySheetDay3: "mercoledì", DaySheetDay4: "giovedì", DaySheetDay5: "venerdì",
			DaySheetNotes: "Note", DaySheetNotThere: "non c’è", DaySheetGrid: "Griglia oraria",
			TeamSheetTitle: "Foglio del giorno del team · {day} · Epoca {n}", TeamSheetSite: "Sede", TeamSheetLevel: "Livello", TeamSheetPresent: "Presenti oggi: {n}",
			TeamSheetRemind: "Promemoria", TeamSheetNotes: "Note per questo giorno", TeamSheetCoaching: "Coaching", TeamSheetSub: "(suppl.)", TeamSheetBy: "sostituito da {name}",
			TeamSheetOpen: "scoperto", TeamSheetWith: "con {name}",
			TeamSheetLegend:    "Giallo con «–»: in quel momento non lavora. Bianco con un numero grigio: c’è e non ha ancora un compito. Grigio: al lavoro altrove. Solo per il team.",
			NoticeTopicTeamDay: "Foglio del giorno del team",
			NoticeSubstituteIn: "Fai una supplenza: {what} ({when}).", NoticeSubstituteOut: "La tua supplenza è annullata: {what} ({when}).",
			NoticeSubstituteGone: "{name} a quella data non lavora più qui e non fa più la supplenza: {what} ({when}).", TeamSheetOffering: "Offerta",
		},
		En: {
			NoticeTopicModuleMissing: "Check-in of a module", NoticeModuleMissing: "{name} is missing in the module {module} ({time}).", NoticeModuleArrived: "{name} has arrived in the module {module} ({time}).",
			DaySheetTitle: "Day sheet · {day} · Epoch {n}",
			DaySheetDay1:  "Monday", DaySheetDay2: "Tuesday", DaySheetDay3: "Wednesday", DaySheetDay4: "Thursday", DaySheetDay5: "Friday",
			DaySheetNotes: "Notes", DaySheetNotThere: "not there", DaySheetGrid: "Time grid",
			TeamSheetTitle: "Day sheet of the team · {day} · Epoch {n}", TeamSheetSite: "Site", TeamSheetLevel: "Level", TeamSheetPresent: "Here today: {n}",
			TeamSheetRemind: "Reminders", TeamSheetNotes: "Notes for this day", TeamSheetCoaching: "Coaching", TeamSheetSub: "(sub.)", TeamSheetBy: "replaced by {name}",
			TeamSheetOpen: "open", TeamSheetWith: "with {name}",
			TeamSheetLegend:    "Yellow with “–”: does not work then. White with a grey number: here and not assigned yet. Grey: at work elsewhere. For the team only.",
			NoticeTopicTeamDay: "Day sheet of the team",
			NoticeSubstituteIn: "You stand in: {what} ({when}).", NoticeSubstituteOut: "You no longer stand in: {what} ({when}).",
			NoticeSubstituteGone: "{name} no longer works here by then and no longer stands in: {what} ({when}).", TeamSheetOffering: "Offering",
		},
	}
}
