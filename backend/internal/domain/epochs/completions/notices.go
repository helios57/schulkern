package completions

import (
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of a completion recorded or changed (subject the student; Params.Before the offering's title, After the new status
// COMPLETED or NOT_COMPLETED, Message the status before for KindChanged).
const (
	KindRecorded = "epochs.completion_recorded"
	KindChanged  = "epochs.completion_changed"
)

// RegisterTopics names the topic of the neutral email of the notices.
func RegisterTopics() {
	notify.RegisterTopic(KindRecorded, i18n.NoticeTopicCompletion)
	notify.RegisterTopic(KindChanged, i18n.NoticeTopicCompletion)
}

func stateText(l i18n.Locale, status string) string {
	if status == Completed {
		return i18n.T(l, i18n.CompletionStateCompleted, nil)
	}
	return i18n.T(l, i18n.CompletionStateNotCompleted, nil)
}

// Renderers are the texts of the two notices in the notification list: about a student, listed only while the reader may see her.
// The student and her guardians read the first name.
func Renderers() map[string]notify.Renderer {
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
	return map[string]notify.Renderer{KindRecorded: text(i18n.NoticeCompletionRecorded), KindChanged: text(i18n.NoticeCompletionChanged)}
}
