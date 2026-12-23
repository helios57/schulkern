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
)

func init() {
	for locale, texts := range yearReportCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var yearReportCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeCategoryReports: "Berichte", NoticeTopicYearReport: "Jahresbericht",
		NoticeYearReportReady: "Der Jahresbericht von {student} ist da.", NoticeYearReportReadyOwn: "Dein Jahresbericht ist da.",
		NoticeYearReportCorrected: "Der Jahresbericht von {student} wurde berichtigt.", NoticeYearReportCorrectedOwn: "Dein Jahresbericht wurde berichtigt.",
		NoticeYearReportReminded: "{name} wartet auf dein Feld in einem Jahresbericht{until}.", NoticeYearReportUntil: ", bis {date}",
	},
	FrCH: {
		NoticeCategoryReports: "Rapports", NoticeTopicYearReport: "Rapport annuel",
		NoticeYearReportReady: "Le rapport annuel de {student} est là.", NoticeYearReportReadyOwn: "Ton rapport annuel est là.",
		NoticeYearReportCorrected: "Le rapport annuel de {student} a été corrigé.", NoticeYearReportCorrectedOwn: "Ton rapport annuel a été corrigé.",
		NoticeYearReportReminded: "{name} attend ton champ dans un rapport annuel{until}.", NoticeYearReportUntil: ", jusqu'au {date}",
	},
	ItCH: {
		NoticeCategoryReports: "Rapporti", NoticeTopicYearReport: "Rapporto annuale",
		NoticeYearReportReady: "Il rapporto annuale di {student} è pronto.", NoticeYearReportReadyOwn: "Il tuo rapporto annuale è pronto.",
		NoticeYearReportCorrected: "Il rapporto annuale di {student} è stato corretto.", NoticeYearReportCorrectedOwn: "Il tuo rapporto annuale è stato corretto.",
		NoticeYearReportReminded: "{name} aspetta il tuo campo in un rapporto annuale{until}.", NoticeYearReportUntil: ", entro il {date}",
	},
	En: {
		NoticeCategoryReports: "Reports", NoticeTopicYearReport: "Year report",
		NoticeYearReportReady: "The year report of {student} is there.", NoticeYearReportReadyOwn: "Your year report is there.",
		NoticeYearReportCorrected: "The year report of {student} was corrected.", NoticeYearReportCorrectedOwn: "Your year report was corrected.",
		NoticeYearReportReminded: "{name} is waiting for your field in a year report{until}.", NoticeYearReportUntil: ", by {date}",
	},
}
