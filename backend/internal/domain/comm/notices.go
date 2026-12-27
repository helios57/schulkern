package comm

import (
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of the announcements (PROFILES §3, *Changes and who is informed*). The related record is the announcement; the neutral
// email names the topic alone.
const (
	// KindPublished: a letter or an event was published (Subject the title, After the day of an event, From the deadline).
	KindPublished = "comm.published"
	// KindChanged: a published event was changed (Subject the title, After the changes as changeText writes them, Message).
	KindChanged = "comm.changed"
	// KindCancelled: an event was cancelled or a consent form taken back (Before the kind; Subject the title, Message). A request to the
	// parents has its kind in Before in every notice.
	KindCancelled = "comm.cancelled"
	// KindLateAsked is told to the author: a registration after the deadline (Before the child, After the title, Message who asks,
	// Subject her message; written by core's override requests).
	KindLateAsked = "comm.late_asked"
	// KindLateDecided is told to the guardians with custody (Before "approved" or "declined", After the title, Message who decided,
	// Subject the reason).
	KindLateDecided = "comm.late_decided"
	// KindLateClosed is told to whoever asked, when her request closed by itself (Before "left" when the child is no longer among the
	// recipients, "right" when she may not answer for the child any more; After the title).
	KindLateClosed = "comm.late_closed"
)

// ConsentsPath is the page of the consents.
const ConsentsPath = "/post/consents"

// ConferencesPath is the page of the conferences.
const ConferencesPath = "/post/conferences"

// roundPath is the page of a round.
func roundPath(id string) string { return ConferencesPath + "/rounds/" + id }

// conferencesPath is that page for the reader of a notice: a guardian of the child goes to the family's, also one who is a teacher too.
func conferencesPath(v notify.View) string {
	if v.Student != nil && v.Student.Keeps {
		return ConferencesPath + "/children"
	}
	return ConferencesPath
}

// announcementPath is the page of an announcement.
func announcementPath(id string) string { return "/post/announcements/" + id }

// consentText is a notice about a consent: {student} the first name, {child} the whole name, {audience} or {title}, {name} who decided and
// {until} the last day.
func consentText(l i18n.Locale, v notify.View, key i18n.Key, link string) notify.Text {
	student, child := "", ""
	if v.Student != nil {
		student, child = v.Student.FirstName, v.Student.FirstName+" "+v.Student.LastName
	}
	return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConsent, nil), Link: link, What: i18n.T(l, key, map[string]string{
		"student": student, "child": child, "audience": v.Params.Subject, "title": v.Params.Subject, "name": v.Params.Before, "until": readDay(v.Params.From)})}
}

func yesNo(v notify.View, yes, no i18n.Key) i18n.Key {
	if v.Params.After == "yes" {
		return yes
	}
	return no
}

// readDay writes a stored day "2026-10-06" as "06.10.2026"; anything else stays as it is.
func readDay(stored string) string {
	d, err := time.Parse(time.DateOnly, stored)
	if err != nil {
		return stored
	}
	return d.Format("02.01.2006")
}

// readStamp writes a stored time "2026-10-07 16:00" as "07.10.2026, 16:00", a stored day as readDay does.
func readStamp(stored string) string {
	t, err := time.Parse(stampLayout, stored)
	if err != nil {
		return readDay(stored)
	}
	return t.Format("02.01.2006, 15:04")
}

// The changes of an event travel in a notice as one line per field: the field, the old and the new value, separated by unitSep.
const unitSep = "\x1f"

func changeText(fields []*commv1.FieldChange) string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.GetField() + unitSep + f.GetBefore() + unitSep + f.GetAfter()
	}
	return strings.Join(out, "\n")
}

// readChanges writes the changes in the reader's language: "Beginn: 08:30 → 09:00, Treffpunkt: …"; a field without values, such as the
// text, is only named.
func readChanges(l i18n.Locale, stored string) string {
	var out []string
	for row := range strings.SplitSeq(stored, "\n") {
		parts := strings.Split(row, unitSep)
		if len(parts) != 3 {
			continue
		}
		text := i18n.T(l, i18n.AnnouncementField(parts[0]), nil)
		if parts[1] != "" || parts[2] != "" {
			value := func(s string) string {
				if s == "" {
					return "–"
				}
				return readDay(s)
			}
			text += ": " + value(parts[1]) + " → " + value(parts[2])
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}
