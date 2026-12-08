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
	// ChoreWeek takes {week}, ChoreWeeks {first} and {last}: school weeks by their number.
	ChoreWeek  Key = "chores.week"
	ChoreWeeks Key = "chores.weeks"
	// ChoreGridTitle takes {class}; ChoreGridSubtitle {school}, {weeks}, {from} and {to}.
	ChoreGridTitle    Key = "chores.grid.title"
	ChoreGridSubtitle Key = "chores.grid.subtitle"
	ChoreGridStudent  Key = "chores.grid.student"
	// The checks of a week as the grid prints them.
	ChoreDone    Key = "chores.done"
	ChoreNotDone Key = "chores.not_done"
	ChoreOpen    Key = "chores.open"
)

func init() {
	for locale, texts := range choreCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var choreCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicChores:      "Ämtli",
		NoticeChoreAssigned:    "{student} hat ein Ämtli: {chore} ({weeks})",
		NoticeChoreAssignedOwn: "Du hast ein Ämtli: {chore} ({weeks})",
		ChoreWeek:              "Woche {week}",
		ChoreWeeks:             "Wochen {first}–{last}",
		ChoreGridTitle:         "Ämtli {class}",
		ChoreGridSubtitle:      "{school} · {weeks} ({from} – {to})",
		ChoreGridStudent:       "Schüler/in",
		ChoreDone:              "erledigt",
		ChoreNotDone:           "nicht erledigt",
		ChoreOpen:              "offen",
	},
	FrCH: {
		NoticeTopicChores:      "Tâches de classe",
		NoticeChoreAssigned:    "{student} a une tâche de classe : {chore} ({weeks})",
		NoticeChoreAssignedOwn: "Tu as une tâche de classe : {chore} ({weeks})",
		ChoreWeek:              "semaine {week}",
		ChoreWeeks:             "semaines {first}–{last}",
		ChoreGridTitle:         "Tâches de classe {class}",
		ChoreGridSubtitle:      "{school} · {weeks} ({from} – {to})",
		ChoreGridStudent:       "Élève",
		ChoreDone:              "fait",
		ChoreNotDone:           "pas fait",
		ChoreOpen:              "ouvert",
	},
	ItCH: {
		NoticeTopicChores:      "Incarichi di classe",
		NoticeChoreAssigned:    "{student} ha un incarico di classe: {chore} ({weeks})",
		NoticeChoreAssignedOwn: "Hai un incarico di classe: {chore} ({weeks})",
		ChoreWeek:              "settimana {week}",
		ChoreWeeks:             "settimane {first}–{last}",
		ChoreGridTitle:         "Incarichi di classe {class}",
		ChoreGridSubtitle:      "{school} · {weeks} ({from} – {to})",
		ChoreGridStudent:       "Allieva/o",
		ChoreDone:              "svolto",
		ChoreNotDone:           "non svolto",
		ChoreOpen:              "aperto",
	},
	En: {
		NoticeTopicChores:      "Class chores",
		NoticeChoreAssigned:    "{student} has a class chore: {chore} ({weeks})",
		NoticeChoreAssignedOwn: "You have a class chore: {chore} ({weeks})",
		ChoreWeek:              "week {week}",
		ChoreWeeks:             "weeks {first}–{last}",
		ChoreGridTitle:         "Class chores {class}",
		ChoreGridSubtitle:      "{school} · {weeks} ({from} – {to})",
		ChoreGridStudent:       "Student",
		ChoreDone:              "done",
		ChoreNotDone:           "not done",
		ChoreOpen:              "open",
	},
}
