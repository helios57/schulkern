package i18n

// The texts of the chore lists (slice 1D.1; REQ-CUST-OPS-019): the notice of an assignment and the
// weekly grid PDF.
const (
	// NoticeTopicChores is the topic of the neutral email of a chore notice.
	NoticeTopicChores Key = "notice.topic.chores"
	// NoticeChoreAssigned takes {student}, {chore} and {weeks}; NoticeChoreAssignedOwn, for the
	// student herself, {chore} and {weeks}.
	NoticeChoreAssigned    Key = "notice.chore_assigned"
	NoticeChoreAssignedOwn Key = "notice.chore_assigned_own"
	// The removal takes {student} and {chore}; NoticeChoreBefore, behind an assignment, {chore}: the one whose place it takes.
	NoticeChoreRemoved    Key = "notice.chore_removed"
	NoticeChoreRemovedOwn Key = "notice.chore_removed_own"
	NoticeChoreBefore     Key = "notice.chore_before"
	// ChoreWeek takes {week}, ChoreWeeks {first} and {last}: school weeks by their number.
	ChoreWeek        Key = "chores.week"
	ChoreWeeks       Key = "chores.weeks"
	ChoreGridTitle   Key = "chores.grid.title"
	ChoreGridStudent Key = "chores.grid.student"
	// The other papers: ChoreSheetSubtitle takes {school} and {when}; the headers of the columns.
	ChoreSheetSubtitle Key = "chores.sheet.subtitle"
	ChoreSheetChore    Key = "chores.sheet.chore"
	ChoreSheetNotes    Key = "chores.sheet.notes"
	// ChoreSheetLeftOut and what stands behind it: an own child of whoever prints the paper is not on it.
	ChoreSheetLeftOut    Key = "chores.sheet.left_out"
	ChoreSheetLeftOutWhy Key = "chores.sheet.left_out_why"
	// The checks of a week as the grid prints them.
	ChoreDone    Key = "chores.done"
	ChoreNotDone Key = "chores.not_done"
	ChoreOpen    Key = "chores.open"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func choreCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicChores:      "Ämtli",
			NoticeChoreAssigned:    "{student} hat ein Ämtli: {chore} ({weeks})",
			NoticeChoreAssignedOwn: "Du hast ein Ämtli: {chore} ({weeks})",
			NoticeChoreRemoved:     "{student}: Ämtli {chore} entfernt",
			NoticeChoreRemovedOwn:  "Dein Ämtli {chore} wurde entfernt",
			NoticeChoreBefore:      ", bisher {chore}",
			ChoreSheetSubtitle:     "{school} · {when}",
			ChoreSheetChore:        "Ämtli",
			ChoreSheetNotes:        "Notizen",
			ChoreSheetLeftOut:      "Nicht vollständig",
			ChoreSheetLeftOutWhy:   "Dein eigenes Kind steht nicht darauf. Das ganze Blatt druckt das Sekretariat.",
			ChoreWeek:              "Woche {week}",
			ChoreWeeks:             "Wochen {first}–{last}",
			ChoreGridTitle:         "Ämtli {class}",
			ChoreGridStudent:       "Schüler/in",
			ChoreDone:              "erledigt",
			ChoreNotDone:           "nicht erledigt",
			ChoreOpen:              "offen",
		},
		FrCH: {
			NoticeTopicChores:      "Tâches de classe",
			NoticeChoreAssigned:    "{student} a une tâche de classe : {chore} ({weeks})",
			NoticeChoreAssignedOwn: "Tu as une tâche de classe : {chore} ({weeks})",
			NoticeChoreRemoved:     "{student} : tâche {chore} supprimée",
			NoticeChoreRemovedOwn:  "Ta tâche {chore} a été supprimée",
			NoticeChoreBefore:      ", auparavant {chore}",
			ChoreSheetSubtitle:     "{school} · {when}",
			ChoreSheetChore:        "Tâche",
			ChoreSheetNotes:        "Notes",
			ChoreSheetLeftOut:      "Pas complet",
			ChoreSheetLeftOutWhy:   "Ton propre enfant n’y figure pas. Le secrétariat imprime la feuille complète.",
			ChoreWeek:              "semaine {week}",
			ChoreWeeks:             "semaines {first}–{last}",
			ChoreGridTitle:         "Tâches de classe {class}",
			ChoreGridStudent:       "Élève",
			ChoreDone:              "fait",
			ChoreNotDone:           "pas fait",
			ChoreOpen:              "ouvert",
		},
		ItCH: {
			NoticeTopicChores:      "Incarichi di classe",
			NoticeChoreAssigned:    "{student} ha un incarico di classe: {chore} ({weeks})",
			NoticeChoreAssignedOwn: "Hai un incarico di classe: {chore} ({weeks})",
			NoticeChoreRemoved:     "{student}: incarico {chore} tolto",
			NoticeChoreRemovedOwn:  "Il tuo incarico {chore} è stato tolto",
			NoticeChoreBefore:      ", prima {chore}",
			ChoreSheetSubtitle:     "{school} · {when}",
			ChoreSheetChore:        "Incarico",
			ChoreSheetNotes:        "Note",
			ChoreSheetLeftOut:      "Non completo",
			ChoreSheetLeftOutWhy:   "Tuo figlio o tua figlia non c’è. Il foglio completo lo stampa la segreteria.",
			ChoreWeek:              "settimana {week}",
			ChoreWeeks:             "settimane {first}–{last}",
			ChoreGridTitle:         "Incarichi di classe {class}",
			ChoreGridStudent:       "Allieva/o",
			ChoreDone:              "svolto",
			ChoreNotDone:           "non svolto",
			ChoreOpen:              "aperto",
		},
		En: {
			NoticeTopicChores:      "Class chores",
			NoticeChoreAssigned:    "{student} has a class chore: {chore} ({weeks})",
			NoticeChoreAssignedOwn: "You have a class chore: {chore} ({weeks})",
			NoticeChoreRemoved:     "{student}: chore {chore} removed",
			NoticeChoreRemovedOwn:  "Your chore {chore} was removed",
			NoticeChoreBefore:      ", before {chore}",
			ChoreSheetSubtitle:     "{school} · {when}",
			ChoreSheetChore:        "Chore",
			ChoreSheetNotes:        "Notes",
			ChoreSheetLeftOut:      "Not complete",
			ChoreSheetLeftOutWhy:   "Your own child is not on it. The office prints the whole sheet.",
			ChoreWeek:              "week {week}",
			ChoreWeeks:             "weeks {first}–{last}",
			ChoreGridTitle:         "Class chores {class}",
			ChoreGridStudent:       "Student",
			ChoreDone:              "done",
			ChoreNotDone:           "not done",
			ChoreOpen:              "open",
		},
	}
}
