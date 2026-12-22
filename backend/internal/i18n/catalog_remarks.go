package i18n

// The texts of the notices about the coach's remark on a report (slice 2G.3; REQ-CUST-ACAD-019; UJ-16.S16, S76).
const (
	// NoticeTopicReport is the topic in the list and in the neutral email.
	NoticeTopicReport Key = "notice.topic.report"
	// NoticeCoachRemark takes {epoch}, read by the student; NoticeCoachRemarkChild takes {student} too, read by her guardians. The two Gone
	// forms say that the remark was taken away.
	NoticeCoachRemark          Key = "notice.coach_remark"
	NoticeCoachRemarkChild     Key = "notice.coach_remark.child"
	NoticeCoachRemarkGone      Key = "notice.coach_remark.gone"
	NoticeCoachRemarkGoneChild Key = "notice.coach_remark.gone_child"
)

func init() {
	for locale, texts := range remarkCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var remarkCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicReport:          "Auswertung",
		NoticeCoachRemark:          "Zu deiner Auswertung der Epoche {epoch} gibt es eine Bemerkung.",
		NoticeCoachRemarkChild:     "Zur Auswertung von {student} in Epoche {epoch} gibt es eine Bemerkung.",
		NoticeCoachRemarkGone:      "Die Bemerkung zu deiner Auswertung der Epoche {epoch} wurde entfernt.",
		NoticeCoachRemarkGoneChild: "Die Bemerkung zur Auswertung von {student} in Epoche {epoch} wurde entfernt.",
	},
	FrCH: {
		NoticeTopicReport:          "Bilan",
		NoticeCoachRemark:          "Ton bilan de l’époque {epoch} contient une remarque.",
		NoticeCoachRemarkChild:     "Le bilan de {student} pour l’époque {epoch} contient une remarque.",
		NoticeCoachRemarkGone:      "La remarque dans ton bilan de l’époque {epoch} a été supprimée.",
		NoticeCoachRemarkGoneChild: "La remarque dans le bilan de {student} pour l’époque {epoch} a été supprimée.",
	},
	ItCH: {
		NoticeTopicReport:          "Valutazione",
		NoticeCoachRemark:          "La tua valutazione dell’epoca {epoch} contiene un’osservazione.",
		NoticeCoachRemarkChild:     "La valutazione di {student} per l’epoca {epoch} contiene un’osservazione.",
		NoticeCoachRemarkGone:      "L’osservazione nella tua valutazione dell’epoca {epoch} è stata rimossa.",
		NoticeCoachRemarkGoneChild: "L’osservazione nella valutazione di {student} per l’epoca {epoch} è stata rimossa.",
	},
	En: {
		NoticeTopicReport:          "Report",
		NoticeCoachRemark:          "There is a remark on your report of epoch {epoch}.",
		NoticeCoachRemarkChild:     "There is a remark on the report of {student} for epoch {epoch}.",
		NoticeCoachRemarkGone:      "The remark on your report of epoch {epoch} was removed.",
		NoticeCoachRemarkGoneChild: "The remark on the report of {student} for epoch {epoch} was removed.",
	},
}
