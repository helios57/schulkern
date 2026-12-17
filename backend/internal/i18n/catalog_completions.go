package i18n

// The texts of the completions of an offering (slice 2F.1; REQ-CUST-ACAD-018; UJ-16.E6, UJ-15.S31).
const (
	// NoticeTopicCompletion is the topic of the neutral email of the notices of a completion.
	NoticeTopicCompletion Key = "notice.topic.completion"
	// NoticeCompletionRecorded takes {student}, {module} and {status}; NoticeCompletionChanged the same and {was} (the status before).
	NoticeCompletionRecorded Key = "notice.completion_recorded"
	NoticeCompletionChanged  Key = "notice.completion_changed"
	// The two states of a completion, as the notices and the week plan print them.
	CompletionStateCompleted    Key = "completion.state.completed"
	CompletionStateNotCompleted Key = "completion.state.not_completed"
	// PrintCompletionOpen stands under a module of the week plan whose completion is not recorded yet.
	PrintCompletionOpen Key = "print.completion.open"
)

func init() {
	for locale, texts := range completionCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var completionCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicCompletion:       "Abschluss",
		NoticeCompletionRecorded:    "Abschluss eingetragen: {student} in «{module}»: {status}.",
		NoticeCompletionChanged:     "Abschluss geändert: {student} in «{module}»: {was} → {status}.",
		CompletionStateCompleted:    "Abgeschlossen",
		CompletionStateNotCompleted: "Nicht abgeschlossen",
		PrintCompletionOpen:         "Offen",
	},
	FrCH: {
		NoticeTopicCompletion:       "Validation",
		NoticeCompletionRecorded:    "Validation enregistrée : {student} dans « {module} » : {status}.",
		NoticeCompletionChanged:     "Validation modifiée : {student} dans « {module} » : {was} → {status}.",
		CompletionStateCompleted:    "Validé",
		CompletionStateNotCompleted: "Non validé",
		PrintCompletionOpen:         "En suspens",
	},
	ItCH: {
		NoticeTopicCompletion:       "Conclusione",
		NoticeCompletionRecorded:    "Conclusione registrata: {student} in «{module}»: {status}.",
		NoticeCompletionChanged:     "Conclusione modificata: {student} in «{module}»: {was} → {status}.",
		CompletionStateCompleted:    "Concluso",
		CompletionStateNotCompleted: "Non concluso",
		PrintCompletionOpen:         "Aperto",
	},
	En: {
		NoticeTopicCompletion:       "Completion",
		NoticeCompletionRecorded:    "Completion recorded: {student} in “{module}”: {status}.",
		NoticeCompletionChanged:     "Completion changed: {student} in “{module}”: {was} → {status}.",
		CompletionStateCompleted:    "Completed",
		CompletionStateNotCompleted: "Not completed",
		PrintCompletionOpen:         "Open",
	},
}
