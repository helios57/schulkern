package evaluation

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// The jobs after an epoch (slice 2F.10; UJ-16.S52, UJ-15.E32). Each runs once per epoch (epoch_reminders) on the day that
// catalog.CompletionJobs says today; a job for a day that moved since does nothing.

// The kinds of epoch_reminders.
var reminderKinds = map[string]string{
	catalog.JobCompletionReminder1: "COMPLETIONS_1",
	catalog.JobCompletionReminder2: "COMPLETIONS_2",
	catalog.JobCompletionReminder3: "COMPLETIONS_3",
	catalog.JobCompletionNotice:    "COMPLETION_NOTICE",
}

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
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return catalog.ScheduleCompletionJobs(ctx, tx, now) }); err != nil {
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

// remind tells each teacher of an offering with participants without a status, or on a feedback level without personal sentences, how many
// are open, one notice per offering and kind, and the coach of each approved self module without a completion. Nobody else is told, and a teacher with nothing open gets nothing. Two reminders
// whose days fall together are one.
func (s *Service) remind(ctx context.Context, tx pgx.Tx, now time.Time, e catalog.Epoch) error {
	var today int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM epoch_reminders WHERE epoch_id = $1::uuid AND kind LIKE 'COMPLETIONS\__' AND sent_at >= $2`,
		e.ID, catalog.StartOf(catalog.Day(now), 0)).Scan(&today); err != nil {
		return err
	}
	if today > 1 {
		return nil
	}
	list, err := evaluatedModules(ctx, tx, now, e, "")
	if err != nil {
		return err
	}
	type offering struct {
		id, title string
		// open sheets and missing sentences: an offering with children of both kinds gets a notice for each.
		open, missing int
	}
	var offerings []*offering
	var selves []module
	byID := map[string]*offering{}
	for _, m := range list {
		if !m.pending() {
			continue
		}
		if m.selfModule != "" {
			selves = append(selves, m)
			continue
		}
		o := byID[m.offering]
		if o == nil {
			o = &offering{id: m.offering, title: m.title}
			byID[m.offering] = o
			offerings = append(offerings, o)
		}
		if m.feedback {
			o.missing++
		} else {
			o.open++
		}
	}
	slices.SortFunc(offerings, func(a, b *offering) int { return cmp.Or(cmp.Compare(a.title, b.title), cmp.Compare(a.id, b.id)) })
	b := notify.NewBatch("", now)
	number := strconv.Itoa(e.Number)
	for _, o := range offerings {
		rows, err := tx.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid ORDER BY user_id`, o.id)
		if err != nil {
			return err
		}
		teachers, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, t := range teachers {
			for _, n := range []struct {
				kind  string
				count int
			}{{KindCompletionsOpen, o.open}, {KindFeedbackOpen, o.missing}} {
				if n.count == 0 {
					continue
				}
				if _, err := b.Add(ctx, tx, notify.Notice{Kind: n.kind, SubjectKind: notify.SubjectAccount, SubjectID: t, RelatedID: o.id,
					Params: notify.Params{Before: number, After: o.title, Message: strconv.Itoa(n.count)}}, t); err != nil {
					return err
				}
			}
		}
	}
	for _, m := range selves {
		var coach *string
		if err := tx.QueryRow(ctx, `SELECT `+catalog.CoachSQL("$1::uuid", "$2::date")+`::text`, m.student, dayText(catalog.Day(now))).Scan(&coach); err != nil {
			return err
		}
		if coach == nil {
			continue
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindSelfCompletionOpen, SubjectKind: notify.SubjectStudent, SubjectID: m.student, RelatedID: m.selfModule,
			Params: notify.Params{Before: number, After: m.title}}, *coach); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// firstDay tells whoever was not told of the completions of the epoch, on the first day of the next one: the student and her coach, and her
// guardians, each with the state of now. The plans are locked in the order of their IDs first, so an entry that completes a set at
// the same moment either told them before or finds them told.
func (s *Service) firstDay(ctx context.Context, tx pgx.Tx, now time.Time, e catalog.Epoch) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM epoch_plans WHERE epoch_id = $1::uuid ORDER BY plan_id FOR UPDATE`, e.ID); err != nil {
		return err
	}
	list, err := completionsOf(ctx, tx, now, e, "")
	if err != nil {
		return err
	}
	b := notify.NewBatch("", now)
	told := false
	// The modules come ordered by student.
	for len(list) > 0 {
		student, n := list[0].student, 1
		for n < len(list) && list[n].student == student {
			n++
		}
		open := openOf(list[:n])
		list = list[n:]
		planID, before, err := s.lockPlan(ctx, tx, now, student, e.ID)
		if err != nil {
			return err
		}
		var coach []string
		if !before.student {
			if err := tellStudentAndCoach(ctx, tx, b, now, planID, student, e.ID, e.Number, open); err != nil {
				return err
			}
			var id *string
			if err := tx.QueryRow(ctx, `SELECT `+catalog.CoachSQL("$1::uuid", "$2::date")+`::text`, student, dayText(catalog.Day(now))).Scan(&id); err != nil {
				return err
			}
			if id != nil {
				coach = append(coach, *id)
			}
		}
		if !before.parents {
			if err := tellParents(ctx, tx, b, now, "", planID, student, e.ID, e.Number, open, coach...); err != nil {
				return err
			}
		}
		told = told || !before.student || !before.parents
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	if !told {
		return nil
	}
	return progressChanged(ctx, tx, now, "", e.ID)
}
