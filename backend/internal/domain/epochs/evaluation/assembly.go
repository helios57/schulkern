package evaluation

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Jobs are the handlers of the jobs of this package by kind.
func (s *Service) Jobs() map[string]jobs.Handler {
	return map[string]jobs.Handler{
		catalog.JobCompletionReminder1: s.reminderJob(catalog.JobCompletionReminder1),
		catalog.JobCompletionReminder2: s.reminderJob(catalog.JobCompletionReminder2),
		catalog.JobCompletionReminder3: s.reminderJob(catalog.JobCompletionReminder3),
		catalog.JobCompletionNotice:    s.onItsDay(catalog.JobCompletionNotice, s.firstDay),
		catalog.JobCompletionsBackfill: s.backfill,
	}
}

// backfill queues the jobs of every epoch as saving an epoch does; none for a day that has passed.
func (s *Service) backfill(ctx context.Context, _ jobs.Job) error {
	now := s.clock.Now()
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return catalog.ScheduleCompletionJobs(ctx, tx, now, "") }); err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// onItsDay runs a job once per epoch, on the day that holds now.
func (s *Service) onItsDay(kind string, run func(context.Context, pgx.Tx, time.Time, catalog.Epoch) error) jobs.Handler {
	return func(ctx context.Context, job jobs.Job) error {
		epochID, instant, ok := catalog.OpenPayload(job.Payload)
		if !ok {
			s.log.Error("evaluation: a job cannot be read", "class", "payload")
			return nil
		}
		now := s.clock.Now()
		err := catalog.Retried(func() error {
			return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
				e, err := catalog.Get(ctx, tx, epochID)
				if err != nil {
					return nil // the epoch is gone
				}
				at, err := catalog.CompletionJobsOf(ctx, tx, e)
				if err != nil {
					return err
				}
				if due, ok := at[kind]; !ok || !due.Equal(instant) || now.Before(due) {
					return nil
				}
				tag, err := tx.Exec(ctx, `INSERT INTO epoch_reminders (epoch_id, kind, sent_at) VALUES ($1::uuid, $2, $3) ON CONFLICT DO NOTHING`,
					e.ID, reminderKinds[kind], now)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return nil // done already
				}
				return run(ctx, tx, now, e)
			})
		})
		if err != nil {
			return jobs.Classify("database", err)
		}
		return nil
	}
}

func (s *Service) reminderJob(kind string) jobs.Handler { return s.onItsDay(kind, s.remind) }

// RegisterTopics names the topic of the neutral email of the notices.
func RegisterTopics() {
	notify.RegisterTopic(KindCompletionsDone, i18n.NoticeTopicCompletion)
	notify.RegisterTopic(KindCompletionsOpen, i18n.NoticeTopicCompletionReminder)
	notify.RegisterTopic(KindFeedbackOpen, i18n.NoticeTopicFeedbackReminder)
	notify.RegisterTopic(KindYearSummaryChanged, i18n.NoticeTopicYearSummary)
	notify.RegisterTopic(KindSelfCompletionOpen, i18n.NoticeTopicCompletionReminder)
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

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, planFor PlanMaker, hooks *people.Hooks) *Service {
	return NewServiceOn(pool, c, log, planFor, hooks)
}

// NewServiceOn returns the service on a pool or inside the transaction of a caller (the demo seed, whose reset is one transaction).
func NewServiceOn(db catalog.Conn, c clock.Clock, log *slog.Logger, planFor PlanMaker, hooks *people.Hooks) *Service {
	return &Service{pool: db, clock: c, log: log, planFor: planFor, people: hooks}
}
