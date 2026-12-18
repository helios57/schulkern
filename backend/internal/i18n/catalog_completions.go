package i18n

// The texts of the completions of an offering (slice 2F.1; REQ-CUST-ACAD-018; UJ-16.E6, UJ-15.S31).
const (
	// NoticeTopicCompletion is the topic of the neutral email of the notices of a completion.
	NoticeTopicCompletion Key = "notice.topic.completion"
	// NoticeCompletionRecorded takes {student}, {module} and {status}; NoticeCompletionChanged the same and {was} (the status before). No longer
	// written (slice 2F.9); the notices stored before it are still read.
	NoticeCompletionRecorded Key = "notice.completion_recorded"
	NoticeCompletionChanged  Key = "notice.completion_changed"
	// NoticeRemovalRequested takes {teacher}, {student} and {module}; NoticeRemovalRequestedWith the same and {comment}: a teacher set a
	// student to *Bitte abmelden* (slice 2F.9; UJ-16.S50).
	NoticeRemovalRequested     Key = "notice.removal_requested"
	NoticeRemovalRequestedWith Key = "notice.removal_requested_with"
	// The states of a completion, as the notices and the week plan print them. *Bitte abmelden* prints as PrintCompletionOpen.
	CompletionStateCompleted    Key = "completion.state.completed"
	CompletionStateNotCompleted Key = "completion.state.not_completed"
	CompletionStateUpgrade      Key = "completion.state.upgrade"
	CompletionStateAttended     Key = "completion.state.attended"
	CompletionStateWorkMissing  Key = "completion.state.work_missing"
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
		NoticeCompletionRecorded:    "Abschluss eingetragen: {student} in «{module}»: {status}.",
		NoticeCompletionChanged:     "Abschluss geändert: {student} in «{module}»: {was} → {status}.",
		NoticeTopicCompletion:       "Abschluss",
		CompletionStateCompleted:    "Abgeschlossen",
		CompletionStateNotCompleted: "Nicht abgeschlossen",
		NoticeRemovalRequested:      "{teacher} bittet, {student} aus «{module}» abzumelden.",
		NoticeRemovalRequestedWith:  "{teacher} bittet, {student} aus «{module}» abzumelden. Kommentar: {comment}",
		CompletionStateUpgrade:      "Abgeschlossen mit Upgrade",
		CompletionStateAttended:     "Besucht",
		CompletionStateWorkMissing:  "LK oder Produkt fehlt",
		PrintCompletionOpen:         "Offen",
	},
	FrCH: {
		NoticeCompletionRecorded:    "Validation enregistrée : {student} dans « {module} » : {status}.",
		NoticeCompletionChanged:     "Validation modifiée : {student} dans « {module} » : {was} → {status}.",
		NoticeTopicCompletion:       "Validation",
		CompletionStateCompleted:    "Validé",
		CompletionStateNotCompleted: "Non validé",
		NoticeRemovalRequested:      "{teacher} demande de désinscrire {student} de « {module} ».",
		NoticeRemovalRequestedWith:  "{teacher} demande de désinscrire {student} de « {module} ». Commentaire : {comment}",
		CompletionStateUpgrade:      "Validé avec amélioration",
		CompletionStateAttended:     "Fréquenté",
		CompletionStateWorkMissing:  "Évaluation ou produit manquant",
		PrintCompletionOpen:         "En suspens",
	},
	ItCH: {
		NoticeCompletionRecorded:    "Conclusione registrata: {student} in «{module}»: {status}.",
		NoticeCompletionChanged:     "Conclusione modificata: {student} in «{module}»: {was} → {status}.",
		NoticeTopicCompletion:       "Conclusione",
		CompletionStateCompleted:    "Concluso",
		CompletionStateNotCompleted: "Non concluso",
		NoticeRemovalRequested:      "{teacher} chiede di cancellare {student} da «{module}».",
		NoticeRemovalRequestedWith:  "{teacher} chiede di cancellare {student} da «{module}». Commento: {comment}",
		CompletionStateUpgrade:      "Concluso con miglioramento",
		CompletionStateAttended:     "Frequentato",
		CompletionStateWorkMissing:  "Verifica o prodotto mancante",
		PrintCompletionOpen:         "Aperto",
	},
	En: {
		NoticeCompletionRecorded:    "Completion recorded: {student} in “{module}”: {status}.",
		NoticeCompletionChanged:     "Completion changed: {student} in “{module}”: {was} → {status}.",
		NoticeTopicCompletion:       "Completion",
		CompletionStateCompleted:    "Completed",
		CompletionStateNotCompleted: "Not completed",
		NoticeRemovalRequested:      "{teacher} asks to unenrol {student} from “{module}”.",
		NoticeRemovalRequestedWith:  "{teacher} asks to unenrol {student} from “{module}”. Comment: {comment}",
		CompletionStateUpgrade:      "Completed with upgrade",
		CompletionStateAttended:     "Attended",
		CompletionStateWorkMissing:  "Assessment or product missing",
		PrintCompletionOpen:         "Open",
	},
}
