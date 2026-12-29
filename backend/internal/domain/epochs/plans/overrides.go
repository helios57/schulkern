package plans

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The removal of an enrolment after the window, which the student's coach (also her deputy) and the school admin decide with a reason
// (ADR-23; UJ-15.E2). Nobody else sends a request: the page says whom to talk to.

// KindPlanRemoved tells whom such a removal concerns (subject the student, related the offering, After the title, Message the actor,
// Subject the reason).
const KindPlanRemoved = "epochs.plan_removed"

// teachersOf lists the teachers of an offering.
func teachersOf(ctx context.Context, db querier, offering string) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid ORDER BY user_id`, offering)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// removedAfterWindow writes the audit row and the notices of an enrolment removed after the window with the owner's reason: the student
// herself, her guardians with custody or academic view, her coach and the offering's teachers, never the actor.
func (s *Service) removedAfterWindow(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offering, reason string, warnings []string) error {
	title, err := titleOf(ctx, tx, offering)
	if err != nil {
		return err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.RemovedOnBehalf,
		SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: offering, Field: "offering", Before: title, After: strings.Join(warnings, ","),
		Reason: reason, Override: true}); err != nil {
		return err
	}
	return s.tellCircle(ctx, tx, p, now, student, offering, KindPlanRemoved, notify.Params{After: title, Subject: reason}, nil)
}

// RemovalRenderers is the text of the notice in the notification list.
func RemovalRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		KindPlanRemoved: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			key, name := i18n.NoticePlanRemoved, v.Student.Name()
			if v.Student.Sight.Own {
				key = i18n.NoticePlanRemovedOwn
			} else if v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			t.What = i18n.T(l, key, map[string]string{"actor": v.Params.Message, "student": name, "module": v.Params.After, "reason": v.Params.Subject})
			return t
		}},
	}
}

// RegisterRemovalTopic names the topic of the neutral email of the notice.
func RegisterRemovalTopic() {
	notify.RegisterTopic(KindPlanRemoved, i18n.NoticeTopicPlanChanged)
}
