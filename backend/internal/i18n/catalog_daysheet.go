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
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func daySheetCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicModuleMissing: "Check-in im Modul", NoticeModuleMissing: "{name} fehlt im Modul {module} ({time}).", NoticeModuleArrived: "{name} ist im Modul {module} eingetroffen ({time}).",
			DaySheetTitle: "Tagblatt · {day} · Epoche {n}",
			DaySheetDay1:  "Montag", DaySheetDay2: "Dienstag", DaySheetDay3: "Mittwoch", DaySheetDay4: "Donnerstag", DaySheetDay5: "Freitag",
			DaySheetNotes: "Notizen", DaySheetNotThere: "nicht da", DaySheetGrid: "Zeitraster",
		},
		FrCH: {
			NoticeTopicModuleMissing: "Présence au module", NoticeModuleMissing: "{name} manque au module {module} ({time}).", NoticeModuleArrived: "{name} est arrivé(e) au module {module} ({time}).",
			DaySheetTitle: "Feuille du jour · {day} · Époque {n}",
			DaySheetDay1:  "lundi", DaySheetDay2: "mardi", DaySheetDay3: "mercredi", DaySheetDay4: "jeudi", DaySheetDay5: "vendredi",
			DaySheetNotes: "Notes", DaySheetNotThere: "pas là", DaySheetGrid: "Grille horaire",
		},
		ItCH: {
			NoticeTopicModuleMissing: "Presenza al modulo", NoticeModuleMissing: "{name} manca al modulo {module} ({time}).", NoticeModuleArrived: "{name} è arrivato/a al modulo {module} ({time}).",
			DaySheetTitle: "Foglio del giorno · {day} · Epoca {n}",
			DaySheetDay1:  "lunedì", DaySheetDay2: "martedì", DaySheetDay3: "mercoledì", DaySheetDay4: "giovedì", DaySheetDay5: "venerdì",
			DaySheetNotes: "Note", DaySheetNotThere: "non c’è", DaySheetGrid: "Griglia oraria",
		},
		En: {
			NoticeTopicModuleMissing: "Check-in of a module", NoticeModuleMissing: "{name} is missing in the module {module} ({time}).", NoticeModuleArrived: "{name} has arrived in the module {module} ({time}).",
			DaySheetTitle: "Day sheet · {day} · Epoch {n}",
			DaySheetDay1:  "Monday", DaySheetDay2: "Tuesday", DaySheetDay3: "Wednesday", DaySheetDay4: "Thursday", DaySheetDay5: "Friday",
			DaySheetNotes: "Notes", DaySheetNotThere: "not there", DaySheetGrid: "Time grid",
		},
	}
}
