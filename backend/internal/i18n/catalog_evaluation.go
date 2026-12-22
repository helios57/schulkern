package i18n

// The texts of what follows the completions of an epoch (slice 2F.10; REQ-CUST-ACAD-018; UJ-16.S52, S55, UJ-15.S46, E32).
const (
	// NoticeTopicCompletionReminder is the topic of the reminders of open completions, in the list and in the neutral email.
	NoticeTopicCompletionReminder Key = "notice.topic.completion_reminder"
	// NoticeTopicEpochCompletions takes {epoch}: the topic of the one notice per epoch in the list.
	NoticeTopicEpochCompletions Key = "notice.topic.epoch_completions"
	// NoticeCompletionsDone takes {epoch}; One and Some also say how many are still open ({n}). Read by the student and her coach.
	NoticeCompletionsDone     Key = "notice.completions_done"
	NoticeCompletionsDoneOne  Key = "notice.completions_done.one"
	NoticeCompletionsDoneSome Key = "notice.completions_done.some"
	// NoticeCompletionsDoneChild and its forms take {student} too: read by the guardians.
	NoticeCompletionsDoneChild     Key = "notice.completions_done.child"
	NoticeCompletionsDoneChildOne  Key = "notice.completions_done.child_one"
	NoticeCompletionsDoneChildSome Key = "notice.completions_done.child_some"
	// NoticeCompletionsOpen takes {n}, {module} and {epoch}; One is the form for a single one.
	NoticeCompletionsOpen    Key = "notice.completions_open"
	NoticeCompletionsOpenOne Key = "notice.completions_open.one"
	// NoticeSelfCompletionOpen takes {module}, {student} and {epoch}: a coach's reminder of a self module.
	NoticeSelfCompletionOpen Key = "notice.self_completion_open"
	// NoticeTopicFeedbackReminder is the topic of the reminders of feedback that is not written; NoticeFeedbackOpen takes {n}, {module} and
	// {epoch} (slice 2F.12).
	NoticeTopicFeedbackReminder Key = "notice.topic.feedback_reminder"
	NoticeFeedbackOpen          Key = "notice.feedback_open"
	NoticeFeedbackOpenOne       Key = "notice.feedback_open.one"
	// NoticeTopicYearSummary is the topic of a changed year summary; NoticeYearSummaryChanged takes {by}, {student} and {module} (slice 2F.13).
	NoticeTopicYearSummary   Key = "notice.topic.year_summary"
	NoticeYearSummaryChanged Key = "notice.year_summary_changed"
)

func init() {
	for locale, texts := range evaluationCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var evaluationCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicCompletionReminder:  "Erinnerung an offene Abschlüsse",
		NoticeTopicEpochCompletions:    "Epoche {epoch} · Abschlüsse",
		NoticeCompletionsDone:          "Die Abschlüsse der Epoche {epoch} sind eingetragen.",
		NoticeCompletionsDoneOne:       "Die Abschlüsse der Epoche {epoch} sind eingetragen, 1 ist noch offen.",
		NoticeCompletionsDoneSome:      "Die Abschlüsse der Epoche {epoch} sind eingetragen, {n} sind noch offen.",
		NoticeCompletionsDoneChild:     "Die Abschlüsse von {student} in Epoche {epoch} sind eingetragen.",
		NoticeCompletionsDoneChildOne:  "Die Abschlüsse von {student} in Epoche {epoch} sind eingetragen, 1 ist noch offen.",
		NoticeCompletionsDoneChildSome: "Die Abschlüsse von {student} in Epoche {epoch} sind eingetragen, {n} sind noch offen.",
		NoticeCompletionsOpen:          "{n} Abschlüsse offen: {module} (Epoche {epoch})",
		NoticeCompletionsOpenOne:       "1 Abschluss offen: {module} (Epoche {epoch})",
		NoticeSelfCompletionOpen:       "1 Abschluss offen: Selbstmodul «{module}» von {student} (Epoche {epoch})",
		NoticeTopicFeedbackReminder:    "Erinnerung an offene Rückmeldungen",
		NoticeFeedbackOpen:             "{n} Rückmeldungen offen: {module} (Epoche {epoch})",
		NoticeFeedbackOpenOne:          "1 Rückmeldung offen: {module} (Epoche {epoch})",
		NoticeTopicYearSummary:         "Jahreszusammenfassung",
		NoticeYearSummaryChanged:       "{by} hat deine Jahreszusammenfassung für {student} ({module}) geändert.",
	},
	FrCH: {
		NoticeTopicCompletionReminder:  "Rappel des validations en suspens",
		NoticeTopicEpochCompletions:    "Époque {epoch} · Validations",
		NoticeCompletionsDone:          "Les validations de l'époque {epoch} sont enregistrées.",
		NoticeCompletionsDoneOne:       "Les validations de l'époque {epoch} sont enregistrées, 1 est encore en suspens.",
		NoticeCompletionsDoneSome:      "Les validations de l'époque {epoch} sont enregistrées, {n} sont encore en suspens.",
		NoticeCompletionsDoneChild:     "Les validations de {student} pour l'époque {epoch} sont enregistrées.",
		NoticeCompletionsDoneChildOne:  "Les validations de {student} pour l'époque {epoch} sont enregistrées, 1 est encore en suspens.",
		NoticeCompletionsDoneChildSome: "Les validations de {student} pour l'époque {epoch} sont enregistrées, {n} sont encore en suspens.",
		NoticeCompletionsOpen:          "{n} validations en suspens : {module} (époque {epoch})",
		NoticeCompletionsOpenOne:       "1 validation en suspens : {module} (époque {epoch})",
		NoticeSelfCompletionOpen:       "1 validation en suspens : module personnel « {module} » de {student} (époque {epoch})",
		NoticeTopicFeedbackReminder:    "Rappel des retours en suspens",
		NoticeFeedbackOpen:             "{n} retours en suspens : {module} (époque {epoch})",
		NoticeFeedbackOpenOne:          "1 retour en suspens : {module} (époque {epoch})",
		NoticeTopicYearSummary:         "Synthèse annuelle",
		NoticeYearSummaryChanged:       "{by} a modifié ta synthèse annuelle pour {student} ({module}).",
	},
	ItCH: {
		NoticeTopicCompletionReminder:  "Promemoria delle conclusioni aperte",
		NoticeTopicEpochCompletions:    "Epoca {epoch} · Conclusioni",
		NoticeCompletionsDone:          "Le conclusioni dell'epoca {epoch} sono registrate.",
		NoticeCompletionsDoneOne:       "Le conclusioni dell'epoca {epoch} sono registrate, 1 è ancora aperta.",
		NoticeCompletionsDoneSome:      "Le conclusioni dell'epoca {epoch} sono registrate, {n} sono ancora aperte.",
		NoticeCompletionsDoneChild:     "Le conclusioni di {student} nell'epoca {epoch} sono registrate.",
		NoticeCompletionsDoneChildOne:  "Le conclusioni di {student} nell'epoca {epoch} sono registrate, 1 è ancora aperta.",
		NoticeCompletionsDoneChildSome: "Le conclusioni di {student} nell'epoca {epoch} sono registrate, {n} sono ancora aperte.",
		NoticeCompletionsOpen:          "{n} conclusioni aperte: {module} (epoca {epoch})",
		NoticeCompletionsOpenOne:       "1 conclusione aperta: {module} (epoca {epoch})",
		NoticeSelfCompletionOpen:       "1 conclusione aperta: modulo personale «{module}» di {student} (epoca {epoch})",
		NoticeTopicFeedbackReminder:    "Promemoria dei riscontri aperti",
		NoticeFeedbackOpen:             "{n} riscontri aperti: {module} (epoca {epoch})",
		NoticeFeedbackOpenOne:          "1 riscontro aperto: {module} (epoca {epoch})",
		NoticeTopicYearSummary:         "Sintesi annuale",
		NoticeYearSummaryChanged:       "{by} ha modificato la tua sintesi annuale per {student} ({module}).",
	},
	En: {
		NoticeTopicCompletionReminder:  "Reminder of open completions",
		NoticeTopicEpochCompletions:    "Epoch {epoch} · Completions",
		NoticeCompletionsDone:          "The completions of epoch {epoch} are recorded.",
		NoticeCompletionsDoneOne:       "The completions of epoch {epoch} are recorded, 1 is still open.",
		NoticeCompletionsDoneSome:      "The completions of epoch {epoch} are recorded, {n} are still open.",
		NoticeCompletionsDoneChild:     "{student}'s completions of epoch {epoch} are recorded.",
		NoticeCompletionsDoneChildOne:  "{student}'s completions of epoch {epoch} are recorded, 1 is still open.",
		NoticeCompletionsDoneChildSome: "{student}'s completions of epoch {epoch} are recorded, {n} are still open.",
		NoticeCompletionsOpen:          "{n} completions open: {module} (epoch {epoch})",
		NoticeCompletionsOpenOne:       "1 completion open: {module} (epoch {epoch})",
		NoticeSelfCompletionOpen:       "1 completion open: self module “{module}” of {student} (epoch {epoch})",
		NoticeTopicFeedbackReminder:    "Reminder of open feedback",
		NoticeFeedbackOpen:             "{n} feedback entries open: {module} (epoch {epoch})",
		NoticeFeedbackOpenOne:          "1 feedback entry open: {module} (epoch {epoch})",
		NoticeTopicYearSummary:         "Year summary",
		NoticeYearSummaryChanged:       "{by} changed your year summary for {student} ({module}).",
	},
}
