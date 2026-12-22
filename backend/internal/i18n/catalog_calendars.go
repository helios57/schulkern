package i18n

// The notice of a calendar link that the office renewed (slice 5A.4; UJ-17.S44).
const (
	NoticeTopicCalendar Key = "notice.topic.calendar"
	// NoticeTopicCalendarOf takes {student}: the child's first name, for her family.
	NoticeTopicCalendarOf Key = "notice.topic.calendar_of"
	NoticeCalendarRenewed Key = "notice.calendar_renewed"
)

func init() {
	for locale, texts := range calendarCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var calendarCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicCalendar:   "Kalender-Link",
		NoticeTopicCalendarOf: "{student} · Kalender-Link",
		NoticeCalendarRenewed: "Wurde erneuert. Der alte Link funktioniert nicht mehr.",
	},
	FrCH: {
		NoticeTopicCalendar:   "Lien de calendrier",
		NoticeTopicCalendarOf: "{student} · Lien de calendrier",
		NoticeCalendarRenewed: "A été renouvelé. L’ancien lien ne fonctionne plus.",
	},
	ItCH: {
		NoticeTopicCalendar:   "Link del calendario",
		NoticeTopicCalendarOf: "{student} · Link del calendario",
		NoticeCalendarRenewed: "È stato rinnovato. Il vecchio link non funziona più.",
	},
	En: {
		NoticeTopicCalendar:   "Calendar link",
		NoticeTopicCalendarOf: "{student} · Calendar link",
		NoticeCalendarRenewed: "Was renewed. The old link no longer works.",
	},
}
