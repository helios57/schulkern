package logins

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindChanged goes to a child with an account and to her guardians with custody when a stored login changed or was emptied (PROFILES §3, *Changes
// and who is informed*; subject the student; Params.Subject the name of the service). It never holds a value, and its email names neither the child
// nor the service. A first entry tells nobody: the school hands out the slip.
const KindChanged = "logins.changed"

func tellChanged(ctx context.Context, tx pgx.Tx, now time.Time, actor, studentID, service string, who []string) error {
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindChanged, SubjectKind: notify.SubjectStudent, SubjectID: studentID, Params: notify.Params{Subject: service}}, who...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// Renderers are the texts in the notification list.
func Renderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{KindChanged: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
		t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicLogins, nil), Link: "/logins/children"}
		if v.Student != nil {
			t.What = i18n.T(l, i18n.NoticeLoginChanged, map[string]string{"first_name": v.Student.FirstName, "service": v.Params.Subject})
		}
		return t
	}}}
}

// RegisterTopics names the topic of the neutral email.
func RegisterTopics() { notify.RegisterTopic(KindChanged, i18n.NoticeTopicLogins) }
