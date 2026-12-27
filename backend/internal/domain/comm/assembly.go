package comm

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/permissions"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// absenceRenderers are the texts of the notices about absences.
func absenceRenderers() map[string]notify.Renderer {
	render := func(key func(p notify.Params) i18n.Key, link string) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			from, to := notify.DeputyDays(v.Params.After)
			before, until := notify.DeputyDays(v.Params.Before)
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicAbsence, nil), Link: link, What: i18n.T(l, key(v.Params), map[string]string{
				"name": v.Params.Subject, "from": from, "to": to, "before": before, "until": until})}
		}}
	}
	always := func(k i18n.Key) func(notify.Params) i18n.Key { return func(notify.Params) i18n.Key { return k } }
	return map[string]notify.Renderer{
		KindStandIn: render(func(p notify.Params) i18n.Key {
			switch {
			case p.After == "":
				return i18n.NoticeStandInRemoved
			case p.Before == "":
				return i18n.NoticeStandIn
			}
			return i18n.NoticeStandInChanged
		}, "/post/messages"),
		KindStandInOver:        render(always(i18n.NoticeStandInOver), "/post/messages"),
		KindBack:               render(always(i18n.NoticeBack), "/post/messages"),
		KindDelegateAway:       render(always(i18n.NoticeDelegateAway), "/account"),
		KindDelegateGone:       render(always(i18n.NoticeDelegateGone), "/account"),
		KindDelegateGoneOffice: render(always(i18n.NoticeDelegateGoneOffice), "/"),
		KindWaits:              render(always(i18n.NoticeWaits), "/account"),
	}
}

// messageRenderers are the texts of the notices about messages: who wrote stands beside them, never the topic or the text.
func messageRenderers() map[string]notify.Renderer {
	about := func(key, plain i18n.Key) func(l i18n.Locale, v notify.View) notify.Text {
		return func(l i18n.Locale, v notify.View) notify.Text {
			key, plain := key, plain
			if v.Params.After != "" {
				key, plain = i18n.NoticeMessageTaken, i18n.NoticeMessageTakenOwn
			}
			text := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicMessage, nil), Link: messagePath(v.RelatedID)}
			if v.Student == nil || v.Student.Sight.Own {
				text.What = i18n.T(l, plain, map[string]string{"teacher": v.Params.Subject, "names": v.Params.After})
				return text
			}
			text.What = i18n.T(l, key, map[string]string{"teacher": v.Params.Subject, "student": v.Student.FirstName, "names": v.Params.After})
			return text
		}
	}
	return map[string]notify.Renderer{
		KindMessage: {Render: about(i18n.NoticeMessageAbout, i18n.NoticeMessage)},
		KindUrgent:  {Render: about(i18n.NoticeMessageUrgent, i18n.NoticeMessageUrgent)},
		KindMessageFor: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			text := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicMessage, nil), Link: "/post/messages"}
			if v.Student != nil {
				text.What = i18n.T(l, i18n.NoticeMessageFor, map[string]string{"teacher": v.Params.Subject, "student": v.Student.FirstName})
			}
			return text
		}},
		KindUndelivered: {AboutStudent: true, Render: about(i18n.NoticeMessageUndelivered, i18n.NoticeMessageUndeliveredOwn)},
		KindQuietHours: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicQuietHours, nil), Link: "/account",
				What: i18n.T(l, i18n.NoticeQuietHours, map[string]string{"before": readQuiet(l, v.Params.Before), "after": readQuiet(l, v.Params.After)})}
		}},
	}
}

// registerMessageTopics puts the messages under a topic of their own, beside that of the announcements.
func registerMessageTopics() {
	for kind, topic := range map[string]i18n.Key{KindMessage: i18n.NoticeTopicMessage, KindUndelivered: i18n.NoticeTopicMessage, KindMessageFor: i18n.NoticeTopicMessage, KindQuietHours: i18n.NoticeTopicQuietHours} {
		notify.RegisterTopic(kind, topic)
		notify.RegisterCategory(kind, CategoryMessages)
	}
	for kind := range absenceRenderers() {
		notify.RegisterTopic(kind, i18n.NoticeTopicAbsence)
		notify.RegisterCategory(kind, CategoryMessages)
	}
	// Whoever is on duty is told at once, whatever she chose.
	notify.RegisterTopic(KindUrgent, i18n.NoticeTopicUrgent)
	notify.RegisterCategory(KindUrgent, notify.CategoryPeople)
}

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

// lateKind is the request after the deadline: the author owns the rule, whoever she is, a teacher or the office.
func (s *Service) lateKind() override.Kind {
	return override.Kind{
		Name: KindLate, Apart: true, Owner: corev1.OwnerRole_OWNER_ROLE_AUTHOR, Requested: KindLateAsked, Decided: KindLateDecided,
		Owners: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) ([]string, error) {
			// An author who left or no longer sends announcements decides nothing; the school admin always does.
			return column(ctx, db, `
				SELECT u.user_id::text FROM announcements a JOIN users u ON u.user_id = a.author_user_id
				WHERE a.announcement_id = $1::uuid AND u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $3) & $2 <> 0`, r.TargetID, int32(authz.RoleTeacher|authz.Office), now)
		},
		Describe: func(ctx context.Context, db override.Querier, _ time.Time, r override.Request) (d override.Detail, err error) {
			asked, err := asked(r)
			if err != nil {
				return d, err
			}
			var coming bool
			var questions []string
			var given []bool
			err = db.QueryRow(ctx, `
				SELECT a.title, (SELECT count(*) FROM announcement_responses x WHERE x.announcement_id = a.announcement_id AND x.coming), a.questions,
				       coalesce(x.coming, false), coalesce(x.answers, '{}')
				FROM announcements a LEFT JOIN announcement_responses x ON x.announcement_id = a.announcement_id AND x.student_id = $2::uuid
				WHERE a.announcement_id = $1::uuid`, r.TargetID, r.StudentID).Scan(&d.Subject, &d.Before, &questions, &coming, &given)
			d.After = d.Before
			// What the family answered and what it asks for, question by question.
			at := func(list []bool, i int) *bool {
				if i < len(list) {
					return &list[i]
				}
				return nil
			}
			for i, q := range questions {
				d.Answers = append(d.Answers, override.Answer{Question: q, Before: at(given, i), After: at(asked.GetAnswers(), i)})
			}
			switch {
			case asked.GetComing() && !coming:
				d.After++
			case !asked.GetComing() && coming:
				d.After--
			}
			return d, err
		},
		// The locks of RegisterChild, in its order: the event, then the child.
		Lock: func(ctx context.Context, tx pgx.Tx, _ time.Time, r override.Request) error {
			if _, err := load(ctx, tx, r.TargetID, " FOR SHARE OF a"); err != nil {
				return err
			}
			return lockChild(ctx, tx, r.TargetID, r.StudentID)
		},
		Replay:  s.acceptLate,
		Settled: s.lateSettled,
	}
}

func requestRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		KindRequestDeadline: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text { return requestText(l, v, i18n.NoticeRequestDeadline) }},
		KindRequestFilled:   {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text { return requestText(l, v, i18n.NoticeRequestFilled) }},
		KindRequestHint: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			text := i18n.NoticeRequestHint
			if v.Params.After == "" {
				text = i18n.NoticeRequestHintPlain
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRequestHint, nil), Link: "/lists/own?list=" + v.RelatedID,
				What: i18n.T(l, text, map[string]string{"title": v.Params.Subject, "until": readDay(v.Params.From), "n": v.Params.After})}
		}},
	}
}

// Retention is the nightly maintenance of the conferences (REQ-CUST-COMM-027, DATA-MODEL §7): with the end of the school year goes what was written about them, the
// remarks of the parents, the internal ones and why a child was not invited. That a conference took place, when and with whom, its notes and the short talks stay while the child is at the
// school. A time somebody blocked goes when it is over.
func Retention(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	today := iso(dayOf(now))
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// The rounds, then the slots, each in the order of every other command: whoever books or looks at a round at this moment comes before or after.
		for _, sql := range []string{`SELECT 1 FROM conference_rounds ORDER BY round_id FOR UPDATE`, `SELECT 1 FROM conference_slots ORDER BY slot_id FOR UPDATE`} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		for _, sql := range []string{
			`UPDATE conference_bookings b SET note = NULL, cancel_message = NULL FROM conference_slots s
			 WHERE s.slot_id = b.slot_id AND (b.note IS NOT NULL OR b.cancel_message IS NOT NULL) AND ` + yearOver(slotDay),
			`UPDATE conference_round_students x SET remark = NULL, exclude_reason = NULL FROM conference_round_groups g
			 WHERE g.group_id = x.group_id AND (x.remark IS NOT NULL OR x.exclude_reason IS NOT NULL) AND ` + yearOver("g.day"),
			`DELETE FROM conference_answers a USING conference_series c WHERE c.series_id = a.series_id AND ` + yearOver("c.day"),
			`DELETE FROM conference_busy WHERE slot_id IS NULL AND (upper(period) AT TIME ZONE 'Europe/Zurich')::date < $1::date`,
		} {
			if _, err := tx.Exec(ctx, sql, today); err != nil {
				return err
			}
		}
		// A conference that is still to come waits for the look of the morning (followBooked), which ends it and tells everybody; the next night it goes.
		about, err := column(ctx, tx, `
			(SELECT student_id::text FROM conference_bookings UNION SELECT student_id::text FROM conference_round_students UNION SELECT student_id::text FROM conference_series_students
			 UNION SELECT student_id::text FROM conference_talks)
			EXCEPT SELECT b.student_id::text FROM conference_bookings b JOIN conference_slots s USING (slot_id) WHERE b.status = 'CONFIRMED' AND upper(s.period) > $1`, now)
		if err != nil || len(about) == 0 {
			return err
		}
		_, left, err := attending.At(ctx, tx, dayOf(now), about...)
		if err != nil || len(left) == 0 {
			return err
		}
		gone := slices.DeleteFunc(about, func(id string) bool { _, ok := left[id]; return !ok })
		for _, sql := range []string{
			`DELETE FROM conference_bookings WHERE student_id = ANY($1::uuid[])`, // with their notes
			`DELETE FROM conference_talks WHERE student_id = ANY($1::uuid[])`,
			`DELETE FROM conference_series c WHERE c.group_id IS NOT NULL AND EXISTS (SELECT 1 FROM conference_series_students x WHERE x.series_id = c.series_id AND x.student_id = ANY($1::uuid[]))`,
			`DELETE FROM conference_series_students WHERE student_id = ANY($1::uuid[])`,
			`DELETE FROM conference_round_students WHERE student_id = ANY($1::uuid[])`,
		} {
			if _, err := tx.Exec(ctx, sql, gone); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("comm: retention: %w", err)
	}
	return nil
}

// NewService returns the shared part of the feature's services.
func NewService(d feature.Deps) *Service {
	return &Service{Deps: d, permissions: permissions.NewService(d.Pool, d.Clock, d.Log, d.People, d.Wake)}
}

// dayOf is the date of an instant in Zurich, as UTC midnight.
func dayOf(now time.Time) time.Time {
	z := now.In(clock.Zurich)
	return time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
}

func iso(d time.Time) string { return d.Format(time.DateOnly) }

func column(ctx context.Context, db querier, sql string, args ...any) ([]string, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
