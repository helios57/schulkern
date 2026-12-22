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
	// KindCancelled: an event was cancelled (Subject the title, Message).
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

// ConferencesPath is the page of the conferences.
const ConferencesPath = "/post/conferences"

// conferencesPath is that page for the reader of a notice: a guardian of the child goes to the family's, also one who is a teacher too.
func conferencesPath(v notify.View) string {
	if v.Student != nil && v.Student.Keeps {
		return ConferencesPath + "/children"
	}
	return ConferencesPath
}

// announcementPath is the page of an announcement.
func announcementPath(id string) string { return "/post/announcements/" + id }

// Renderers are the texts of the notices in the notification list.
func Renderers() map[string]notify.Renderer {
	topic := func(l i18n.Locale) string { return i18n.T(l, i18n.NoticeTopicAnnouncement, nil) }
	// first is the first name of the child the notice is about.
	first := func(v notify.View) string {
		if v.Student == nil {
			return ""
		}
		return v.Student.FirstName
	}
	// conference is a notice about a conference: {student}, {when} and {teacher}.
	conference := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v),
				What: i18n.T(l, key, map[string]string{"student": first(v), "when": readStamp(v.Params.After), "teacher": v.Params.Subject})}
		}}
	}
	return map[string]notify.Renderer{
		KindConferencesOpen:  conference(i18n.NoticeConferencesOpen),
		KindConferenceBooked: conference(i18n.NoticeConferenceBooked),
		KindConferenceJoined: conference(i18n.NoticeConferenceJoined),
		KindConferenceLeft:   conference(i18n.NoticeConferenceLeft),
		KindConferenceMoved: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v), What: i18n.T(l, i18n.NoticeConferenceMoved,
				map[string]string{"student": first(v), "teacher": v.Params.Subject, "before": readStamp(v.Params.Before), "after": readStamp(v.Params.After)})}
		}},
		KindConferenceOff: conference(i18n.NoticeConferenceOff),
		KindConferenceDayOff: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v), What: i18n.T(l, i18n.NoticeConferenceDayOff,
				map[string]string{"teacher": v.Params.Subject, "when": readDay(v.Params.After), "which": v.Params.Before})}
		}},
		KindConferenceEntered: conference(i18n.NoticeConferenceEntered),
		KindPublished: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			key, args := i18n.NoticeAnnouncementNew, map[string]string{"title": v.Params.Subject}
			if v.Params.After != "" {
				key, args["day"] = i18n.NoticeEventNew, readDay(v.Params.After)
				if v.Params.From != "" {
					key, args["until"] = i18n.NoticeEventRegister, readDay(v.Params.From)
				}
			}
			return notify.Text{Topic: topic(l), What: i18n.T(l, key, args), Link: announcementPath(v.RelatedID)}
		}},
		KindReminder: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: topic(l), What: i18n.T(l, i18n.NoticeAnnouncementReminder, map[string]string{"title": v.Params.Subject}), Link: announcementPath(v.RelatedID)}
		}},
		KindChanged: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: topic(l), Link: announcementPath(v.RelatedID),
				What: i18n.T(l, i18n.NoticeEventChanged, map[string]string{"student": first(v), "title": v.Params.Subject, "changes": readChanges(l, v.Params.After)})}
		}},
		KindCancelled: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: topic(l), Link: announcementPath(v.RelatedID),
				What: i18n.T(l, i18n.NoticeEventCancelled, map[string]string{"student": first(v), "title": v.Params.Subject})}
		}},
		KindLateAsked: {AboutStudent: true, MessageInText: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := i18n.NoticeLateAsked
			if v.Params.Subject != "" {
				key = i18n.NoticeLateAskedMessage
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRequest, nil), Link: "/requests",
				What: i18n.T(l, key, map[string]string{"requester": v.Params.Message, "student": v.Params.Before, "title": v.Params.After, "message": v.Params.Subject})}
		}},
		KindLateClosed: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := i18n.NoticeLateClosedRight
			if v.Params.Before == "left" {
				key = i18n.NoticeLateClosedLeft
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRequest, nil), Link: announcementPath(v.RelatedID),
				What: i18n.T(l, key, map[string]string{"student": first(v), "title": v.Params.After})}
		}},
		KindLateDecided: {AboutStudent: true, MessageInText: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := i18n.NoticeLateDeclined
			if v.Params.Before == "approved" {
				key = i18n.NoticeLateApproved
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRequest, nil), Link: announcementPath(v.RelatedID),
				What: i18n.T(l, key, map[string]string{"decider": v.Params.Message, "student": first(v), "title": v.Params.After, "reason": v.Params.Subject})}
		}},
	}
}

// RegisterTopics names the topics of the feature's neutral emails.
func RegisterTopics() {
	for kind := range Renderers() {
		notify.RegisterTopic(kind, i18n.NoticeTopicAnnouncement)
	}
	for _, kind := range []string{KindLateAsked, KindLateDecided, KindLateClosed} {
		notify.RegisterTopic(kind, i18n.NoticeTopicRequest)
	}
	for _, kind := range []string{KindConferencesOpen, KindConferenceBooked, KindConferenceJoined, KindConferenceLeft, KindConferenceMoved, KindConferenceOff, KindConferenceDayOff, KindConferenceEntered} {
		notify.RegisterTopic(kind, i18n.NoticeTopicConference)
	}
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
