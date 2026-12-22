package notify

import "github.com/helios57/schulkern/backend/internal/i18n"

// renderCalendar: "Leo · Kalender-Link" · "Wurde erneuert. Der alte Link funktioniert nicht mehr." to a child's family, and
// "Kalender-Link" to the person whose calendar it is (slice 5A.4, UJ-17.S44). The way is the account page, where a person
// renews her own link.
func renderCalendar(l i18n.Locale, v View) Text {
	topic := i18n.T(l, i18n.NoticeTopicCalendar, nil)
	if v.Student != nil && !v.Student.Sight.Own {
		topic = i18n.T(l, i18n.NoticeTopicCalendarOf, map[string]string{"student": v.Student.FirstName})
	}
	return Text{Topic: topic, Link: "/account", What: i18n.T(l, i18n.NoticeCalendarRenewed, nil)}
}
