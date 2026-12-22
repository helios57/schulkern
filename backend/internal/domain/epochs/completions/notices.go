package completions

import (
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of a completion recorded or changed, no longer written since slice 2F.9 (saving a sheet tells nobody): the notices stored
// before it are still listed and read (subject the student; Params.Before the offering's title, After the status COMPLETED or
// NOT_COMPLETED, Message the status before for KindChanged).
const (
	KindRecorded = "epochs.completion_recorded"
	KindChanged  = "epochs.completion_changed"
)

// KindRemovalRequested is the notice to the coach (and her deputy) that a teacher set a student to *Bitte abmelden* (slice 2F.9;
// subject the student, related the offering; Params.Before the offering's title, After the ID of its epoch
// ("" in a notice stored before), Subject the teacher's name, Message her comment).
const KindRemovalRequested = "epochs.removal_requested"

// The notices of the individual learning goals of a participant (slice 2F.5; subject the student, related the offering;
// Params.Before the offering's title, Params.Subject the name of the person who made the change).
const (
	KindGoalsSet   = "epochs.goals_set"
	KindGoalsReset = "epochs.goals_reset"
)

// RegisterTopics names the topic of the neutral email of the notices.
func RegisterTopics() {
	notify.RegisterTopic(KindRecorded, i18n.NoticeTopicCompletion)
	notify.RegisterTopic(KindChanged, i18n.NoticeTopicCompletion)
	notify.RegisterTopic(KindRemovalRequested, i18n.NoticeTopicCompletion)
	notify.RegisterTopic(KindGoalsSet, i18n.NoticeTopicGoals)
	notify.RegisterTopic(KindGoalsReset, i18n.NoticeTopicGoals)
}

func stateText(l i18n.Locale, status string) string {
	if status == Completed {
		return i18n.T(l, i18n.CompletionStateCompleted, nil)
	}
	return i18n.T(l, i18n.CompletionStateNotCompleted, nil)
}

// Renderers are the texts of the notices of this package in the notification list: about a student, listed only while the reader may see her.
// The student and her guardians read the first name.
func Renderers() map[string]notify.Renderer {
	// The stored notices of a completion: the student and her guardians read the first name.
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicCompletion, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			if !v.Student.Sight.Own && !v.Student.Sight.Guardian {
				t.Link = "/coachees?student=" + v.Student.ID
			}
			name := v.Student.Name()
			if v.Student.Sight.Own || v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			t.What = i18n.T(l, key, map[string]string{"student": name, "module": v.Params.Before, "status": stateText(l, v.Params.After),
				"was": stateText(l, v.Params.Message)})
			return t
		}}
	}
	goals := func(own, other i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicGoals, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			args := map[string]string{"by": v.Params.Subject, "module": v.Params.Before}
			switch {
			case v.Student.Sight.Own:
				t.What = i18n.T(l, own, args)
			case v.Student.Sight.Guardian:
				args["whose"] = possessive(l, v.Student.FirstName)
				t.What = i18n.T(l, other, args)
			default:
				t.Link = "/coachees?student=" + v.Student.ID
				args["whose"] = possessive(l, v.Student.FirstName)
				t.What = i18n.T(l, other, args)
			}
			return t
		}}
	}
	// Read by the coach (and her deputy): the link leads to the coachee's plan, where *Abmelden* is.
	removal := notify.Renderer{AboutStudent: true, View: authz.RoleTeacher, Render: func(l i18n.Locale, v notify.View) notify.Text {
		t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicCompletion, nil), Link: "/coachees"}
		if v.Student == nil {
			return t
		}
		t.Link = "/coachees?student=" + v.Student.ID
		if v.Params.After != "" {
			t.Link = "/coachees?epoch=" + v.Params.After + "&student=" + v.Student.ID
		}
		key := i18n.NoticeRemovalRequested
		if v.Params.Message != "" {
			key = i18n.NoticeRemovalRequestedWith
		}
		t.What = i18n.T(l, key, map[string]string{"teacher": v.Params.Subject, "student": v.Student.Name(), "module": v.Params.Before, "comment": v.Params.Message})
		return t
	}}
	return map[string]notify.Renderer{KindRecorded: text(i18n.NoticeCompletionRecorded), KindChanged: text(i18n.NoticeCompletionChanged),
		KindRemovalRequested: removal,
		KindGoalsSet:         goals(i18n.NoticeGoalsSetOwn, i18n.NoticeGoalsSetOther),
		KindGoalsReset:       goals(i18n.NoticeGoalsResetOwn, i18n.NoticeGoalsResetOther)}
}

// possessive is a first name in the genitive of the language: Yaras, Max', Yara's, James'; French and Italian name her after "de".
func possessive(l i18n.Locale, name string) string {
	switch l {
	case i18n.DeCH:
		if strings.HasSuffix(name, "s") || strings.HasSuffix(name, "x") || strings.HasSuffix(name, "z") {
			return name + "'"
		}
		return name + "s"
	case i18n.En:
		if strings.HasSuffix(name, "s") {
			return name + "'"
		}
		return name + "'s"
	}
	return name
}
