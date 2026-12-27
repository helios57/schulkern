package i18n

// The texts of the notices of the feature learning about year reports (slice 6B.3; REQ-CUST-ACAD-075).
const (
	// NoticeCategoryReports is the name of the topic on the account page.
	NoticeCategoryReports Key = "notice.category.reports"
	// NoticeTopicYearReport is the topic of the neutral email.
	NoticeTopicYearReport Key = "notice.topic.year_report"
	// NoticeYearReportReady and NoticeYearReportCorrected take {student}, the first name, and {year}; the keys with Own are for herself.
	NoticeYearReportReady        Key = "notice.year_report.ready"
	NoticeYearReportReadyOwn     Key = "notice.year_report.ready_own"
	NoticeYearReportCorrected    Key = "notice.year_report.corrected"
	NoticeYearReportCorrectedOwn Key = "notice.year_report.corrected_own"
	// NoticeYearReportReminded takes {name}, who waits, and {until}: NoticeYearReportUntil with {date}, or nothing.
	NoticeYearReportReminded Key = "notice.year_report.reminded"
	NoticeYearReportUntil    Key = "notice.year_report.until"
	// The notices to whoever writes take {n}, how many, {until} and, where a person is named, {name}; the keys with One are for a single one.
	NoticeYearReportOpensOne      Key = "notice.year_report.opens_one"
	NoticeYearReportOpens         Key = "notice.year_report.opens"
	NoticeYearReportDueOne        Key = "notice.year_report.due_one"
	NoticeYearReportDue           Key = "notice.year_report.due"
	NoticeYearReportDueReadingOne Key = "notice.year_report.due_reading_one"
	NoticeYearReportDueReading    Key = "notice.year_report.due_reading"
	NoticeYearReportDueFinishOne  Key = "notice.year_report.due_finish_one"
	NoticeYearReportDueFinish     Key = "notice.year_report.due_finish"
	NoticeYearReportHandedOnOne   Key = "notice.year_report.handed_on_one"
	NoticeYearReportHandedOn      Key = "notice.year_report.handed_on"
	NoticeYearReportReadNone      Key = "notice.year_report.read_none"
	NoticeYearReportReadOne       Key = "notice.year_report.read_one"
	NoticeYearReportRead          Key = "notice.year_report.read"
	// NoticeYearReportReopened takes {name}, the reader who goes on.
	NoticeYearReportReopened Key = "notice.year_report.reopened"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func yearReportCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeCategoryReports: "Berichte", NoticeTopicYearReport: "Jahresbericht",
			NoticeYearReportReady: "Der Jahresbericht von {student} ist da.", NoticeYearReportReadyOwn: "Dein Jahresbericht ist da.",
			NoticeYearReportCorrected: "Der Jahresbericht von {student} wurde berichtigt.", NoticeYearReportCorrectedOwn: "Dein Jahresbericht wurde berichtigt.",
			NoticeYearReportReminded: "{name} wartet auf dein Feld in einem Jahresbericht{until}.", NoticeYearReportUntil: ", bis {date}",
			NoticeYearReportOpensOne:      "Die Jahresberichte sind offen. Du hast 1 Feld{until}.",
			NoticeYearReportOpens:         "Die Jahresberichte sind offen. Du hast {n} Felder{until}.",
			NoticeYearReportDueOne:        "1 Feld für Jahresberichte ist noch offen{until}.",
			NoticeYearReportDue:           "{n} Felder für Jahresberichte sind noch offen{until}.",
			NoticeYearReportDueReadingOne: "1 Jahresbericht wartet auf dein Gegenlesen{until}.",
			NoticeYearReportDueReading:    "{n} Jahresberichte warten auf dein Gegenlesen{until}.",
			NoticeYearReportDueFinishOne:  "1 Jahresbericht ist noch nicht fertig{until}.",
			NoticeYearReportDueFinish:     "{n} Jahresberichte sind noch nicht fertig{until}.",
			NoticeYearReportHandedOnOne:   "{name} gibt dir einen Jahresbericht zum Gegenlesen{until}.",
			NoticeYearReportHandedOn:      "{name} gibt dir {n} Jahresberichte zum Gegenlesen{until}.",
			NoticeYearReportReadNone:      "{name} hat einen Jahresbericht gegengelesen, ohne Bemerkung.",
			NoticeYearReportReadOne:       "{name} hat einen Jahresbericht gegengelesen: 1 Bemerkung.",
			NoticeYearReportRead:          "{name} hat einen Jahresbericht gegengelesen: {n} Bemerkungen.",
			NoticeYearReportReopened:      "{name} liest einen Jahresbericht weiter gegen.",
		},
		FrCH: {
			NoticeCategoryReports: "Rapports", NoticeTopicYearReport: "Rapport annuel",
			NoticeYearReportReady: "Le rapport annuel de {student} est là.", NoticeYearReportReadyOwn: "Ton rapport annuel est là.",
			NoticeYearReportCorrected: "Le rapport annuel de {student} a été corrigé.", NoticeYearReportCorrectedOwn: "Ton rapport annuel a été corrigé.",
			NoticeYearReportReminded: "{name} attend ton champ dans un rapport annuel{until}.", NoticeYearReportUntil: ", jusqu'au {date}",
			NoticeYearReportOpensOne:      "Les rapports annuels sont ouverts. Tu as 1 champ{until}.",
			NoticeYearReportOpens:         "Les rapports annuels sont ouverts. Tu as {n} champs{until}.",
			NoticeYearReportDueOne:        "1 champ des rapports annuels est encore ouvert{until}.",
			NoticeYearReportDue:           "{n} champs des rapports annuels sont encore ouverts{until}.",
			NoticeYearReportDueReadingOne: "1 rapport annuel attend ta relecture{until}.",
			NoticeYearReportDueReading:    "{n} rapports annuels attendent ta relecture{until}.",
			NoticeYearReportDueFinishOne:  "1 rapport annuel n'est pas encore terminé{until}.",
			NoticeYearReportDueFinish:     "{n} rapports annuels ne sont pas encore terminés{until}.",
			NoticeYearReportHandedOnOne:   "{name} te confie un rapport annuel à relire{until}.",
			NoticeYearReportHandedOn:      "{name} te confie {n} rapports annuels à relire{until}.",
			NoticeYearReportReadNone:      "{name} a relu un rapport annuel, sans remarque.",
			NoticeYearReportReadOne:       "{name} a relu un rapport annuel : 1 remarque.",
			NoticeYearReportRead:          "{name} a relu un rapport annuel : {n} remarques.",
			NoticeYearReportReopened:      "{name} reprend la relecture d'un rapport annuel.",
		},
		ItCH: {
			NoticeCategoryReports: "Rapporti", NoticeTopicYearReport: "Rapporto annuale",
			NoticeYearReportReady: "Il rapporto annuale di {student} è pronto.", NoticeYearReportReadyOwn: "Il tuo rapporto annuale è pronto.",
			NoticeYearReportCorrected: "Il rapporto annuale di {student} è stato corretto.", NoticeYearReportCorrectedOwn: "Il tuo rapporto annuale è stato corretto.",
			NoticeYearReportReminded: "{name} aspetta il tuo campo in un rapporto annuale{until}.", NoticeYearReportUntil: ", entro il {date}",
			NoticeYearReportOpensOne:      "I rapporti annuali sono aperti. Hai 1 campo{until}.",
			NoticeYearReportOpens:         "I rapporti annuali sono aperti. Hai {n} campi{until}.",
			NoticeYearReportDueOne:        "1 campo dei rapporti annuali è ancora aperto{until}.",
			NoticeYearReportDue:           "{n} campi dei rapporti annuali sono ancora aperti{until}.",
			NoticeYearReportDueReadingOne: "1 rapporto annuale aspetta la tua rilettura{until}.",
			NoticeYearReportDueReading:    "{n} rapporti annuali aspettano la tua rilettura{until}.",
			NoticeYearReportDueFinishOne:  "1 rapporto annuale non è ancora finito{until}.",
			NoticeYearReportDueFinish:     "{n} rapporti annuali non sono ancora finiti{until}.",
			NoticeYearReportHandedOnOne:   "{name} ti dà un rapporto annuale da rileggere{until}.",
			NoticeYearReportHandedOn:      "{name} ti dà {n} rapporti annuali da rileggere{until}.",
			NoticeYearReportReadNone:      "{name} ha riletto un rapporto annuale, senza osservazioni.",
			NoticeYearReportReadOne:       "{name} ha riletto un rapporto annuale: 1 osservazione.",
			NoticeYearReportRead:          "{name} ha riletto un rapporto annuale: {n} osservazioni.",
			NoticeYearReportReopened:      "{name} riprende la rilettura di un rapporto annuale.",
		},
		En: {
			NoticeCategoryReports: "Reports", NoticeTopicYearReport: "Year report",
			NoticeYearReportReady: "The year report of {student} is there.", NoticeYearReportReadyOwn: "Your year report is there.",
			NoticeYearReportCorrected: "The year report of {student} was corrected.", NoticeYearReportCorrectedOwn: "Your year report was corrected.",
			NoticeYearReportReminded: "{name} is waiting for your field in a year report{until}.", NoticeYearReportUntil: ", by {date}",
			NoticeYearReportOpensOne:      "The year reports are open. You have 1 field{until}.",
			NoticeYearReportOpens:         "The year reports are open. You have {n} fields{until}.",
			NoticeYearReportDueOne:        "1 field for year reports is still open{until}.",
			NoticeYearReportDue:           "{n} fields for year reports are still open{until}.",
			NoticeYearReportDueReadingOne: "1 year report waits for your second reading{until}.",
			NoticeYearReportDueReading:    "{n} year reports wait for your second reading{until}.",
			NoticeYearReportDueFinishOne:  "1 year report is not finished yet{until}.",
			NoticeYearReportDueFinish:     "{n} year reports are not finished yet{until}.",
			NoticeYearReportHandedOnOne:   "{name} gives you a year report to read as the second{until}.",
			NoticeYearReportHandedOn:      "{name} gives you {n} year reports to read as the second{until}.",
			NoticeYearReportReadNone:      "{name} has read a year report as the second, without a note.",
			NoticeYearReportReadOne:       "{name} has read a year report as the second: 1 note.",
			NoticeYearReportRead:          "{name} has read a year report as the second: {n} notes.",
			NoticeYearReportReopened:      "{name} goes on reading a year report as the second.",
		},
	}
}
