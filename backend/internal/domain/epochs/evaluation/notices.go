package evaluation

import (
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices after an epoch (slice 2F.10; PROFILES §3, *Changes and who is informed*). Their emails are neutral: no child, no module
// and no result.
const (
	// KindCompletionsDone: the completions of an epoch are recorded (subject the student, related the epoch; Params.Before the number of
	// the epoch, After how many are still open, "" for none). One kind for the student, her coach and her guardians.
	KindCompletionsDone = "epochs.completions_done"
	// KindCompletionsOpen: a teacher's reminder (subject her account, related the offering; Params.Before the number of the epoch, After
	// the offering's title, Message how many are open).
	KindCompletionsOpen = "epochs.completions_open"
	// KindFeedbackOpen: the same for participants on a feedback level without personal sentences (slice 2F.12).
	KindFeedbackOpen = "epochs.feedback_open"
	// KindYearSummaryChanged: another person changed a year summary, to its last writer (slice 2F.13; subject the student, related the
	// reader's latest offering of the module or "" for a coach; Params.Before the module's title, Subject who changed it).
	KindYearSummaryChanged = "epochs.year_summary_changed"
	// KindSelfCompletionOpen: a coach's reminder of an open self module (subject the student, related the self module; Params.Before the
	// number of the epoch, After the title).
	KindSelfCompletionOpen = "epochs.self_completion_open"
)

// RegisterTopics names the topic of the neutral email of the notices.
func RegisterTopics() {
	notify.RegisterTopic(KindCompletionsDone, i18n.NoticeTopicCompletion)
	notify.RegisterTopic(KindCompletionsOpen, i18n.NoticeTopicCompletionReminder)
	notify.RegisterTopic(KindFeedbackOpen, i18n.NoticeTopicFeedbackReminder)
	notify.RegisterTopic(KindYearSummaryChanged, i18n.NoticeTopicYearSummary)
	notify.RegisterTopic(KindSelfCompletionOpen, i18n.NoticeTopicCompletionReminder)
}

// counted picks the text for one or for several of n (a number as text).
func counted(n string, one, more i18n.Key) i18n.Key {
	if n == "1" {
		return one
	}
	return more
}

// Renderers are the texts of the notices in the notification list.
func Renderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		KindCompletionsDone:    {AboutStudent: true, Render: renderDone},
		KindCompletionsOpen:    {Render: renderOpen},
		KindFeedbackOpen:       {Render: renderFeedbackOpen},
		KindYearSummaryChanged: {AboutStudent: true, Render: renderSummaryChanged},
		KindSelfCompletionOpen: {AboutStudent: true, Render: renderSelfOpen},
	}
}

// renderDone reads for the student as "Die Abschlüsse der Epoche 2 …", for her guardians with the first name, and for the coach with the
// student's name in the topic; the family opens *Meine Abschlüsse* at the epoch, the coach the coachee's plan.
func renderDone(l i18n.Locale, v notify.View) notify.Text {
	t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicEpochCompletions, map[string]string{"epoch": v.Params.Before}), Link: "/coachees"}
	if v.Student == nil {
		return t
	}
	args := map[string]string{"epoch": v.Params.Before, "n": v.Params.After, "student": v.Student.FirstName}
	key := i18n.NoticeCompletionsDone
	if v.Params.After != "" {
		key = counted(v.Params.After, i18n.NoticeCompletionsDoneOne, i18n.NoticeCompletionsDoneSome)
	}
	switch {
	case v.Student.Sight.Own:
		t.Link = "/plan/completions?epoch=" + v.Params.Before
	case v.Student.Sight.Guardian:
		t.Topic = v.Student.FirstName + " · " + t.Topic
		t.Link = "/plan/completions?student=" + v.Student.ID + "&epoch=" + v.Params.Before
		key = i18n.NoticeCompletionsDoneChild
		if v.Params.After != "" {
			key = counted(v.Params.After, i18n.NoticeCompletionsDoneChildOne, i18n.NoticeCompletionsDoneChildSome)
		}
	default:
		t.Topic = v.Student.Name() + " · " + t.Topic
		t.Link = "/coachees?epoch=" + v.RelatedID + "&student=" + v.Student.ID
	}
	t.What = i18n.T(l, key, args)
	return t
}

func renderOpen(l i18n.Locale, v notify.View) notify.Text {
	return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicCompletionReminder, nil), Link: "/modules/offering/" + v.RelatedID + "?tab=completion",
		What: i18n.T(l, counted(v.Params.Message, i18n.NoticeCompletionsOpenOne, i18n.NoticeCompletionsOpen),
			map[string]string{"n": v.Params.Message, "module": v.Params.After, "epoch": v.Params.Before})}
}

func renderFeedbackOpen(l i18n.Locale, v notify.View) notify.Text {
	return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicFeedbackReminder, nil), Link: "/modules/offering/" + v.RelatedID + "?tab=feedback",
		What: i18n.T(l, counted(v.Params.Message, i18n.NoticeFeedbackOpenOne, i18n.NoticeFeedbackOpen),
			map[string]string{"n": v.Params.Message, "module": v.Params.After, "epoch": v.Params.Before})}
}

func renderSummaryChanged(l i18n.Locale, v notify.View) notify.Text {
	t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicYearSummary, nil), Link: "/coachees"}
	if v.Student == nil {
		return t
	}
	t.Link = "/coachees?student=" + v.Student.ID
	if v.RelatedID != "" {
		t.Link = "/modules/offering/" + v.RelatedID + "?tab=feedback"
	}
	t.What = i18n.T(l, i18n.NoticeYearSummaryChanged, map[string]string{"by": v.Params.Subject, "student": v.Student.Name(), "module": v.Params.Before})
	return t
}

func renderSelfOpen(l i18n.Locale, v notify.View) notify.Text {
	t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicCompletionReminder, nil), Link: "/coachees"}
	if v.Student == nil {
		return t
	}
	t.Link = "/coachees/self-modules/" + v.RelatedID
	t.What = i18n.T(l, i18n.NoticeSelfCompletionOpen, map[string]string{"module": v.Params.After, "student": v.Student.Name(), "epoch": v.Params.Before})
	return t
}
