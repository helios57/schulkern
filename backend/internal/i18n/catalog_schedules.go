package i18n

// The texts of the half-days and of the notices of the feature schedules (milestone 5B; REQ-CUST-ACAD-003, -004, -013).
const (
	// HalfDayMorning and HalfDayAfternoon take {day}, the short weekday name.
	HalfDayMorning   Key = "halfday.morning"
	HalfDayAfternoon Key = "halfday.afternoon"
	// HalfDaysAdded and HalfDaysRemoved take {days}, a list of half-days.
	HalfDaysAdded   Key = "halfdays.added"
	HalfDaysRemoved Key = "halfdays.removed"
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
		HalfDayMorning: "{day} Vormittag", HalfDayAfternoon: "{day} Nachmittag",
		HalfDaysAdded: "dazu {days}", HalfDaysRemoved: "weg {days}",
		NoticeCategorySchedules: "Stundenplan (Halbtage)",
		NoticeTopicSchedule:     "Stundenplan", NoticeTopicScheduleRequest: "Stundenplan-Gesuch",
		NoticeScheduleRequested: "Neu: {student}, {before} → {after} Halbtage ab {date}",
		NoticeScheduleApproved:  "{student}, ab {date}: {before} → {after} Halbtage, {change}. Gesuch bewilligt",
		NoticeScheduleRejected:  "{student}, ab {date}: Gesuch abgelehnt ({change}). Der Stundenplan bleibt",
	},
	FrCH: {
		HalfDayMorning: "{day} matin", HalfDayAfternoon: "{day} après-midi",
		HalfDaysAdded: "en plus {days}", HalfDaysRemoved: "en moins {days}",
		NoticeCategorySchedules: "Horaire (demi-journées)",
		NoticeTopicSchedule:     "Horaire", NoticeTopicScheduleRequest: "Demande d'horaire",
		NoticeScheduleRequested: "Nouveau : {student}, {before} → {after} demi-journées dès le {date}",
		NoticeScheduleApproved:  "{student}, dès le {date} : {before} → {after} demi-journées, {change}. Demande acceptée",
		NoticeScheduleRejected:  "{student}, dès le {date} : demande refusée ({change}). L'horaire reste le même",
	},
	ItCH: {
		HalfDayMorning: "{day} mattina", HalfDayAfternoon: "{day} pomeriggio",
		HalfDaysAdded: "in più {days}", HalfDaysRemoved: "in meno {days}",
		NoticeCategorySchedules: "Orario (mezze giornate)",
		NoticeTopicSchedule:     "Orario", NoticeTopicScheduleRequest: "Richiesta di orario",
		NoticeScheduleRequested: "Nuovo: {student}, {before} → {after} mezze giornate dal {date}",
		NoticeScheduleApproved:  "{student}, dal {date}: {before} → {after} mezze giornate, {change}. Richiesta approvata",
		NoticeScheduleRejected:  "{student}, dal {date}: richiesta respinta ({change}). L'orario resta uguale",
	},
	En: {
		HalfDayMorning: "{day} morning", HalfDayAfternoon: "{day} afternoon",
		HalfDaysAdded: "added {days}", HalfDaysRemoved: "removed {days}",
		NoticeCategorySchedules: "Timetable (half-days)",
		NoticeTopicSchedule:     "Timetable", NoticeTopicScheduleRequest: "Timetable request",
		NoticeScheduleRequested: "New: {student}, {before} → {after} half-days from {date}",
		NoticeScheduleApproved:  "{student}, from {date}: {before} → {after} half-days, {change}. Request approved",
		NoticeScheduleRejected:  "{student}, from {date}: request rejected ({change}). The timetable stays",
	},
}
