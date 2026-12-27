package comm

import (
	"maps"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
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
	// conference is a notice about a conference: {student}, {when} and {teacher}. It is Own: who booked one hears of it whatever else is kept from her.
	conference := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Own: true, Care: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v),
				What: i18n.T(l, key, map[string]string{"student": first(v), "when": readStamp(v.Params.After), "teacher": v.Params.Subject})}
		}}
	}
	// askedAgain is a notice to a family that chooses once more: {student}, {when} and {until}, and that the program assigns a slot when it does.
	askedAgain := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Own: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			what := i18n.T(l, key, map[string]string{"student": first(v), "when": readStamp(v.Params.After), "until": readDay(v.Params.Until)})
			if v.Params.Before == "assign" {
				what += " " + i18n.T(l, i18n.NoticeConferenceAssigning, nil)
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v), What: what}
		}}
	}
	// inRound is a notice to a coach about the answer of a family.
	inRound := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, View: authz.RoleTeacher | authz.RoleSchoolAdmin, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: roundPath(v.RelatedID), What: i18n.T(l, key, map[string]string{"student": first(v)})}
		}}
	}
	out := map[string]notify.Renderer{
		KindPhotoConsentOff: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := i18n.NoticePhotoOffClass
			switch {
			case v.Params.Before == reachPublic:
				key = i18n.NoticePhotoOffPublic
			case v.Params.After == "class":
				key = i18n.NoticePhotoOffSchoolOnly
			case v.Params.Before == reachSchool:
				key = i18n.NoticePhotoOffSchool
			}
			return consentText(l, v, key, ConsentsPath)
		}},
		KindPhotoConsent: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return consentText(l, v, yesNo(v, i18n.NoticePhotoYes, i18n.NoticePhotoNo), ConsentsPath)
		}},
		KindPhotoAsk: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return consentText(l, v, i18n.NoticePhotoAsk, ConsentsPath)
		}},
		KindFormConsent: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return consentText(l, v, yesNo(v, i18n.NoticeFormYes, i18n.NoticeFormNo), announcementPath(v.RelatedID))
		}},
		KindFormAgain: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return consentText(l, v, i18n.NoticeFormAgain, announcementPath(v.RelatedID))
		}},
		KindFormLate: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return consentText(l, v, i18n.NoticeFormLate, announcementPath(v.RelatedID))
		}},
		// The task of the office, also of somebody whose own child is on the photo.
		KindTakedown: {AboutStudent: true, AfterLeaving: true, View: authz.Office, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return consentText(l, v, i18n.NoticeTakedown, ConsentsPath)
		}},
		KindConferencesOpen:  conference(i18n.NoticeConferencesOpen),
		KindConferenceBooked: conference(i18n.NoticeConferenceBooked),
		KindConferenceJoined: conference(i18n.NoticeConferenceJoined),
		KindConferenceLeft:   conference(i18n.NoticeConferenceLeft),
		KindConferenceMoved: {AboutStudent: true, Own: true, Care: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v), What: i18n.T(l, i18n.NoticeConferenceMoved,
				map[string]string{"student": first(v), "teacher": v.Params.Subject, "before": readStamp(v.Params.Before), "after": readStamp(v.Params.After)})}
		}},
		KindConferenceOff: conference(i18n.NoticeConferenceOff),
		KindConferenceDayOff: {AboutStudent: true, Own: true, Care: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v), What: i18n.T(l, i18n.NoticeConferenceDayOff,
				map[string]string{"teacher": v.Params.Subject, "when": readDay(v.Params.After), "which": v.Params.Before})}
		}},
		KindConferenceEntered: conference(i18n.NoticeConferenceEntered),
		KindConferenceInvited: {AboutStudent: true, Own: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := i18n.NoticeConferenceInvited
			if v.Params.Before == "free" {
				key = i18n.NoticeConferenceInvitedFree
			}
			what := i18n.T(l, key, map[string]string{"student": first(v), "round": v.Params.Subject, "day": readDay(v.Params.After), "until": readDay(v.Params.Until)})
			if v.Params.Before == "assign" {
				what += " " + i18n.T(l, i18n.NoticeConferenceAssigning, nil)
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v), What: what}
		}},
		KindConferenceReminder: {AboutStudent: true, Own: true, MessageInText: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v), What: reminderText(l, v, first(v))}
		}},
		KindConferenceNotes:     conference(i18n.NoticeConferenceNotes),
		KindConferenceAssigned:  conference(i18n.NoticeConferenceAssigned),
		KindConferenceConfirmed: conference(i18n.NoticeConferenceConfirmed),
		KindConferenceWithout:   conference(i18n.NoticeConferenceWithout),
		KindConferenceAgain:     askedAgain(i18n.NoticeConferenceAgain),
		KindConferenceDeclined:  askedAgain(i18n.NoticeConferenceDeclined),
		KindConferenceOther:     inRound(i18n.NoticeConferenceOther),
		KindConferenceNone:      inRound(i18n.NoticeConferenceNone),
		KindConferenceUnplaced: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: roundPath(v.RelatedID),
				What: i18n.T(l, i18n.NoticeConferenceUnplaced, map[string]string{"round": v.Params.Subject, "n": v.Params.After})}
		}},
		KindConferenceGone: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: conferencesPath(v), What: i18n.T(l, i18n.NoticeConferenceGone, map[string]string{"when": readStamp(v.Params.After)})}
		}},
		KindConferenceUnstaffed: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: roundPath(v.RelatedID),
				What: i18n.T(l, i18n.NoticeConferenceUnstaffed, map[string]string{"round": v.Params.Subject, "team": v.Params.Before, "n": v.Params.After})}
		}},
		KindConferenceRound: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := map[string]i18n.Key{"": i18n.NoticeConferenceRoundNew, "open": i18n.NoticeConferenceRoundOpen, "settled": i18n.NoticeConferenceRoundSettled}[v.Params.Before]
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicConference, nil), Link: roundPath(v.RelatedID),
				What: i18n.T(l, key, map[string]string{"round": v.Params.Subject, "day": readDay(v.Params.After)})}
		}},
		KindPublished: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			key, args := i18n.NoticeAnnouncementNew, map[string]string{"title": v.Params.Subject}
			if v.Params.After != "" {
				key, args["day"] = i18n.NoticeEventNew, readDay(v.Params.After)
				if v.Params.From != "" {
					key, args["until"] = i18n.NoticeEventRegister, readDay(v.Params.From)
				}
			}
			if v.Params.Before == request {
				return requestText(l, v, i18n.NoticeRequestNew)
			}
			if v.Params.After == "" && v.Params.From != "" {
				key, args["until"] = i18n.NoticeConsentNew, readDay(v.Params.From)
			}
			return notify.Text{Topic: topic(l), What: i18n.T(l, key, args), Link: announcementPath(v.RelatedID)}
		}},
		KindReminder: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			if v.Params.Before == request {
				return requestText(l, v, i18n.NoticeRequestReminder)
			}
			if v.Params.From != "" {
				// A consent form asks for an answer, also from whoever read it.
				return consentText(l, v, i18n.NoticeFormReminder, announcementPath(v.RelatedID))
			}
			return notify.Text{Topic: topic(l), What: i18n.T(l, i18n.NoticeAnnouncementReminder, map[string]string{"title": v.Params.Subject}), Link: announcementPath(v.RelatedID)}
		}},
		KindChanged: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: topic(l), Link: announcementPath(v.RelatedID),
				What: i18n.T(l, i18n.NoticeEventChanged, map[string]string{"student": first(v), "title": v.Params.Subject, "changes": readChanges(l, v.Params.After)})}
		}},
		KindCancelled: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			if v.Params.Before == request {
				return requestText(l, v, i18n.NoticeRequestCancelled)
			}
			if v.Params.Before == consent {
				return consentText(l, v, i18n.NoticeFormWithdrawn, announcementPath(v.RelatedID))
			}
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
	out[KindPhoneEntry] = notify.Renderer{AboutStudent: true, View: authz.RoleGuardian, Render: func(l i18n.Locale, v notify.View) notify.Text {
		key := map[string]i18n.Key{entryNew: i18n.NoticePhoneEntryNew, entryChanged: i18n.NoticePhoneEntryChanged, entryGone: i18n.NoticePhoneEntryGone,
			entryStopped: i18n.NoticePhoneEntryStopped}[v.Params.Before]
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPhones, nil), Link: "/post/phones/children", What: i18n.T(l, key, map[string]string{"student": first(v)})}
	}}
	maps.Copy(out, requestRenderers())
	maps.Copy(out, messageRenderers())
	maps.Copy(out, absenceRenderers())
	return out
}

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

// RegisterTopics names the topics of the feature's neutral emails.
func RegisterTopics() {
	for kind := range Renderers() {
		notify.RegisterTopic(kind, i18n.NoticeTopicAnnouncement)
	}
	for _, kind := range []string{KindLateAsked, KindLateDecided, KindLateClosed} {
		notify.RegisterTopic(kind, i18n.NoticeTopicRequest)
	}
	for _, kind := range []string{KindPhotoConsentOff, KindPhotoConsent, KindPhotoAsk, KindFormConsent, KindFormAgain, KindFormLate, KindTakedown} {
		notify.RegisterTopic(kind, i18n.NoticeTopicConsent)
	}
	for _, kind := range []string{KindConferencesOpen, KindConferenceBooked, KindConferenceJoined, KindConferenceLeft, KindConferenceMoved, KindConferenceOff, KindConferenceDayOff, KindConferenceEntered,
		KindConferenceInvited, KindConferenceReminder, KindConferenceAssigned, KindConferenceConfirmed, KindConferenceWithout, KindConferenceAgain, KindConferenceDeclined,
		KindConferenceOther, KindConferenceNone, KindConferenceUnplaced, KindConferenceUnstaffed, KindConferenceGone, KindConferenceRound, KindConferenceNotes} {
		notify.RegisterTopic(kind, i18n.NoticeTopicConference)
	}
	notify.RegisterTopic(KindPhoneEntry, i18n.NoticeTopicPhones)
	notify.RegisterTopic(KindRequestHint, i18n.NoticeTopicRequestHint)
	registerMessageTopics()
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
