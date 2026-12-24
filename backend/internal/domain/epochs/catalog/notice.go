package catalog

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindEpochChanged is the notice that the dates, the enrolment window or the closing week of an epoch with
// released offerings changed (slice 2D.2; UJ-17.S55; PROFILES §3, "Changes and who is informed"): subject the
// reader's own account, related the epoch; Params.Before and Params.After "number;first;last;enrolFirst;
// enrolLast;closesAt;closingFirst;closingLast" (days as 2006-01-02), Params.Message the optional message.
const KindEpochChanged = "epochs.epoch_changed"

// MaxMessage is the longest message of a change.
const MaxMessage = 200

// RegisterTopic names the topic of the neutral email of the notice (*Plan geändert*).
func RegisterTopic() {
	notify.RegisterTopic(KindEpochChanged, i18n.NoticeTopicPlanChanged)
	notify.RegisterTopic(KindYearPlanningOpen, i18n.NoticeTopicYearPlanning)
}

func noticeLine(e Epoch) string {
	day := func(t time.Time) string { return t.Format(time.DateOnly) }
	return strings.Join([]string{fmt.Sprint(e.Number), day(e.First), day(e.Last), day(e.EnrolFirst), day(e.EnrolLast), e.ClosesAt,
		day(e.ClosingFirst), day(e.ClosingLast)}, ";")
}

// tellDates tells the students with a login who are enrolled today, their guardians with custody or academic
// view (never an information-only one) and the teachers of the released offerings of the epoch, once each, when
// the epoch's days, enrolment window or closing week changed. The person who saved it gets none.
func tellDates(ctx context.Context, tx DB, p session.Principal, now time.Time, before, after Epoch, message string) error {
	if noticeLine(before) == noticeLine(after) {
		return nil
	}
	today := Day(now).Format(time.DateOnly)
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT u FROM (
		    SELECT s.user_id::text AS u FROM students s JOIN student_enrollments se ON se.student_id = s.student_id AND se.active_period @> $1::date
		    UNION ALL SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		            JOIN student_enrollments se ON se.student_id = sg.student_id AND se.active_period @> $1::date
		            WHERE sg.valid_period @> $1::date AND guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view)
		    UNION ALL SELECT t.user_id::text FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id
		            WHERE o.epoch_id = $2::uuid AND o.status = 'RELEASED') x
		WHERE u IS NOT NULL ORDER BY u`, today, after.ID)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	for _, u := range people {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindEpochChanged, SubjectKind: notify.SubjectAccount, SubjectID: u, RelatedID: after.ID,
			Params: notify.Params{Before: noticeLine(before), After: noticeLine(after), Message: message}}, u); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// Renderer is the text of the notice in the notification list; it links to the plan.
func Renderer() notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		was, is := strings.Split(v.Params.Before, ";"), strings.Split(v.Params.After, ";")
		if len(was) != 8 || len(is) != 8 {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil), Link: "/"}
		}
		show := func(a, b string) string {
			f := func(d string) string {
				t, err := time.Parse(time.DateOnly, d)
				if err != nil {
					return d
				}
				return t.Format("02.01.2006")
			}
			return f(a) + "–" + f(b)
		}
		var parts []string
		add := func(key i18n.Key, old, new string) {
			if old != new {
				parts = append(parts, i18n.T(l, key, map[string]string{"old": old, "new": new}))
			}
		}
		add(i18n.NoticeEpochDates, show(was[1], was[2]), show(is[1], is[2]))
		add(i18n.NoticeEpochEnrol, show(was[3], was[4])+" "+was[5], show(is[3], is[4])+" "+is[5])
		add(i18n.NoticeEpochClosing, show(was[6], was[7]), show(is[6], is[7]))
		note := ""
		if v.Params.Message != "" {
			note = " «" + v.Params.Message + "»"
		}
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil),
			What: i18n.T(l, i18n.NoticeEpochChanged, map[string]string{"n": was[0], "changes": strings.Join(parts, "; "), "note": note}), Link: "/"}
	}}
}
