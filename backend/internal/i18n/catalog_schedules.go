package i18n

// The texts of the half-days and of the notices of the feature schedules (milestone 5B; REQ-CUST-ACAD-003, -004, -013).
const (
	// HalfDayMorning and HalfDayAfternoon take {day}, the short weekday name.
	HalfDayMorning   Key = "halfday.morning"
	HalfDayAfternoon Key = "halfday.afternoon"
	// HalfDayMidday takes {day} too.
	HalfDayMidday Key = "halfday.midday"
	// HalfDaysAdded and HalfDaysRemoved take {days}, a list of half-days.
	HalfDaysAdded   Key = "halfdays.added"
	HalfDaysRemoved Key = "halfdays.removed"
	// HalfDaysNoMidday stands instead of a change of the middays alone when the school has none any more, HalfDaysUnchanged instead of a change
	// that another request has already brought.
	HalfDaysNoMidday  Key = "halfdays.no_midday"
	HalfDaysUnchanged Key = "halfdays.unchanged"
	// HalfDaysModules is the title of the line about the modules in the preview of a change; HalfDaysModulesInside says that none lies
	// outside, HalfDaysModuleOutside and HalfDaysModulesOutside take {modules}.
	HalfDaysModules        Key = "halfdays.modules"
	HalfDaysModulesInside  Key = "halfdays.modules.inside"
	HalfDaysModuleOutside  Key = "halfdays.module.outside"
	HalfDaysModulesOutside Key = "halfdays.modules.outside"
	// NoticeCategorySchedules is the name of the topic on the account page.
	NoticeCategorySchedules Key = "notice.category.schedules"
	// NoticeTopicSchedule is the topic of a decision, NoticeTopicScheduleRequest of a new request.
	NoticeTopicSchedule        Key = "notice.topic.schedule"
	NoticeTopicScheduleRequest Key = "notice.topic.schedule_request"
	// NoticeScheduleRequested takes {student}, {before}, {after} (numbers of half-days) and {date}.
	NoticeScheduleRequested Key = "notice.schedule.requested"
	// NoticeScheduleApproved takes {student}, {before}, {after}, {date} and {change} ("dazu Fr Vormittag").
	NoticeScheduleApproved Key = "notice.schedule.approved"
	// NoticeScheduleRejected takes {student}, {date} and {change}.
	NoticeScheduleRejected Key = "notice.schedule.rejected"
)

func init() {
	for locale, texts := range scheduleCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var scheduleCatalogs = map[Locale]map[Key]string{
	DeCH: {
		HalfDayMorning: "{day} Vormittag", HalfDayAfternoon: "{day} Nachmittag", HalfDayMidday: "{day} Mittag",
		HalfDaysAdded: "dazu {days}", HalfDaysRemoved: "weg {days}", HalfDaysUnchanged: "keine Änderung", HalfDaysNoMidday: "die Schule hat keine Mittagszeit mehr",
		HalfDaysModules: "Module", HalfDaysModulesInside: "Kein Modul liegt ausserhalb der Halbtage.",
		HalfDaysModuleOutside: "{modules} liegt danach ausserhalb der Halbtage.", HalfDaysModulesOutside: "{modules} liegen danach ausserhalb der Halbtage.",
		NoticeCategorySchedules: "Belegung (Halbtage)",
		NoticeTopicSchedule:     "Belegung", NoticeTopicScheduleRequest: "Gesuch zur Belegung",
		NoticeScheduleRequested: "Neu: {student}, {before} → {after} Halbtage ab {date}",
		NoticeScheduleApproved:  "{student}, ab {date}: {before} → {after} Halbtage, {change}. Gesuch bewilligt",
		NoticeScheduleRejected:  "{student}, ab {date}: Gesuch abgelehnt ({change}). Die Belegung bleibt",
	},
	FrCH: {
		HalfDayMorning: "{day} matin", HalfDayAfternoon: "{day} après-midi", HalfDayMidday: "{day} midi",
		HalfDaysAdded: "en plus {days}", HalfDaysRemoved: "en moins {days}", HalfDaysUnchanged: "aucune modification", HalfDaysNoMidday: "l'école n'a plus de pause de midi",
		HalfDaysModules: "Modules", HalfDaysModulesInside: "Aucun module n'est en dehors des demi-journées.",
		HalfDaysModuleOutside: "{modules} est ensuite en dehors des demi-journées.", HalfDaysModulesOutside: "{modules} sont ensuite en dehors des demi-journées.",
		NoticeCategorySchedules: "Demi-journées réservées",
		NoticeTopicSchedule:     "Demi-journées réservées", NoticeTopicScheduleRequest: "Demande de demi-journées",
		NoticeScheduleRequested: "Nouveau : {student}, {before} → {after} demi-journées dès le {date}",
		NoticeScheduleApproved:  "{student}, dès le {date} : {before} → {after} demi-journées, {change}. Demande acceptée",
		NoticeScheduleRejected:  "{student}, dès le {date} : demande refusée ({change}). Les demi-journées réservées restent les mêmes",
	},
	ItCH: {
		HalfDayMorning: "{day} mattina", HalfDayAfternoon: "{day} pomeriggio", HalfDayMidday: "{day} mezzogiorno",
		HalfDaysAdded: "in più {days}", HalfDaysRemoved: "in meno {days}", HalfDaysUnchanged: "nessuna modifica", HalfDaysNoMidday: "la scuola non ha più una pausa di mezzogiorno",
		HalfDaysModules: "Moduli", HalfDaysModulesInside: "Nessun modulo è fuori dalle mezze giornate.",
		HalfDaysModuleOutside: "{modules} è poi fuori dalle mezze giornate.", HalfDaysModulesOutside: "{modules} sono poi fuori dalle mezze giornate.",
		NoticeCategorySchedules: "Mezze giornate prenotate",
		NoticeTopicSchedule:     "Mezze giornate prenotate", NoticeTopicScheduleRequest: "Richiesta di mezze giornate",
		NoticeScheduleRequested: "Nuovo: {student}, {before} → {after} mezze giornate dal {date}",
		NoticeScheduleApproved:  "{student}, dal {date}: {before} → {after} mezze giornate, {change}. Richiesta approvata",
		NoticeScheduleRejected:  "{student}, dal {date}: richiesta respinta ({change}). Le mezze giornate prenotate restano uguali",
	},
	En: {
		HalfDayMorning: "{day} morning", HalfDayAfternoon: "{day} afternoon", HalfDayMidday: "{day} midday",
		HalfDaysAdded: "added {days}", HalfDaysRemoved: "removed {days}", HalfDaysUnchanged: "no change", HalfDaysNoMidday: "the school no longer has a midday",
		HalfDaysModules: "Modules", HalfDaysModulesInside: "No module lies outside the half-days.",
		HalfDaysModuleOutside: "{modules} then lies outside the half-days.", HalfDaysModulesOutside: "{modules} then lie outside the half-days.",
		NoticeCategorySchedules: "Booked half-days",
		NoticeTopicSchedule:     "Booked half-days", NoticeTopicScheduleRequest: "Half-day request",
		NoticeScheduleRequested: "New: {student}, {before} → {after} half-days from {date}",
		NoticeScheduleApproved:  "{student}, from {date}: {before} → {after} half-days, {change}. Request approved",
		NoticeScheduleRejected:  "{student}, from {date}: request rejected ({change}). The booked half-days stay",
	},
}
