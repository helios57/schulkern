package plans

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindEnrolmentOpen is the notice that an enrolment window has opened (PROFILES §3, "The enrolment
// window opens"): subject the reader's own account; before the epoch's number, after the closing
// time as "09.10.2026, 18:00". It names no child and no module.
const KindEnrolmentOpen = "epochs.enrolment_open"

// Renderer is the text of the notice in the notification list: it links to the planner.
func Renderer() notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicEnrolmentOpen, nil),
			What: i18n.T(l, i18n.NoticeEnrolmentOpen, map[string]string{"epoch": v.Params.Before, "until": v.Params.After}), Link: "/plan"}
	}}
}

// RegisterTopic names the topic of the neutral email of the notice.
func RegisterTopic() { notify.RegisterTopic(KindEnrolmentOpen, i18n.NoticeTopicEnrolmentOpen) }

// OpenJob is the handler of catalog.JobEnrolmentOpen: when the enrolment window of an epoch has
// opened it tells the students with a login and the guardians of every student, once (the job is
// queued once per epoch and opening instant). A job for a window that was moved or has closed since
// does nothing.
func (s *Service) OpenJob(ctx context.Context, job jobs.Job) error {
	epochID, opens, ok := catalog.OpenPayload(job.Payload)
	if !ok {
		s.log.Error("plans: an enrolment-open job cannot be read", "class", "payload")
		return nil
	}
	now := s.clock.Now()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		e, err := catalog.Get(ctx, tx, epochID)
		if err != nil {
			return nil // the epoch is gone
		}
		from, until := e.Window()
		if !from.Equal(opens) || !now.Before(until) {
			return nil
		}
		today := now.In(clock.Zurich).Format(time.DateOnly)
		rows, err := tx.Query(ctx, `
			SELECT s.user_id::text FROM students s JOIN student_enrollments en ON en.student_id = s.student_id
			WHERE s.user_id IS NOT NULL AND en.active_period @> $1::date
			UNION
			SELECT g.user_id::text FROM guardians g
			JOIN student_guardians sg ON sg.guardian_id = g.guardian_id AND sg.valid_period @> $1::date
			JOIN student_enrollments en ON en.student_id = sg.student_id AND en.active_period @> $1::date
			ORDER BY 1`, today)
		if err != nil {
			return err
		}
		people, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		b := notify.NewBatch("", now)
		params := notify.Params{Before: fmt.Sprint(e.Number), After: until.In(clock.Zurich).Format("02.01.2006, 15:04")}
		for _, id := range people {
			if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindEnrolmentOpen, SubjectKind: notify.SubjectAccount, SubjectID: id, Params: params}, id); err != nil {
				return err
			}
		}
		return b.Close(ctx, tx)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}
