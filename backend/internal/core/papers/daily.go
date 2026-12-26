package papers

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// JobDaily is the job of each morning: the letters that are due, the reminders, and what runs out.
const JobDaily = "documents.daily"

// RegisterJobs registers the job and queues it for the next morning.
func (s *Service) RegisterJobs(ctx context.Context, r *jobs.Runner) error {
	r.Register(JobDaily, s.daily)
	return s.tomorrow(ctx, s.pool)
}

// tomorrow queues the job for seven o'clock, today's if that is still to come.
func (s *Service) tomorrow(ctx context.Context, db jobs.DB) error {
	now := s.clock.Now()
	z := now.In(clock.Zurich)
	at := time.Date(z.Year(), z.Month(), z.Day(), 7, 0, 0, 0, clock.Zurich)
	if !at.After(now) {
		at = time.Date(z.Year(), z.Month(), z.Day()+1, 7, 0, 0, 0, clock.Zurich)
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobDaily, RunAt: at, IdempotencyKey: JobDaily + ":" + at.Format(time.DateOnly)})
}

func (s *Service) daily(ctx context.Context, _ jobs.Job) error {
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		now := s.clock.Now()
		if _, err := tx.Exec(ctx, `SELECT 1 FROM document_kinds ORDER BY kind_id FOR UPDATE`); err != nil {
			return err
		}
		for _, sd := range sides {
			c, err := s.read(ctx, tx, now, sd, nil)
			if err != nil {
				return err
			}
			for _, k := range c.kinds {
				if k.stopped {
					continue
				}
				if err := s.letterDay(ctx, tx, c, k); err != nil {
					return err
				}
				if err := s.ending(ctx, tx, c, k); err != nil {
					return err
				}
			}
		}
		return s.tomorrow(ctx, tx)
	}))
}

// letterDay does what is due about the letter of a kind: the hint on its day, the reminders until the deadline, and what is missing after it.
func (s *Service) letterDay(ctx context.Context, tx pgx.Tx, c school, k kind) error {
	l := k.letter
	if l.sendOn.IsZero() || k.internal {
		return nil
	}
	set := func(sql string, args ...any) error {
		_, err := tx.Exec(ctx, `UPDATE document_kinds SET `+sql+` WHERE kind_id = $1::uuid`, append([]any{k.id}, args...)...)
		return err
	}
	// What each school year needs again gets its letter again, a year later, also when it did not go out in the last one.
	if start := c.years.start(); k.frequency == yearly && (l.sentAt.IsZero() && l.sendOn.Before(start) || !l.sentAt.IsZero() && command.Today(l.sentAt).Before(start)) {
		for l.sendOn.Before(start) {
			l.sendOn = l.sendOn.AddDate(1, 0, 0)
			if !l.dueOn.IsZero() {
				l.dueOn = l.dueOn.AddDate(1, 0, 0)
			}
		}
		l.sentAt, l.hintedOn, l.remindedOn, l.overdueOn = time.Time{}, time.Time{}, time.Time{}, time.Time{}
		if err := set(`send_on = $2, due_on = $3, sent_at = NULL, hinted_on = NULL, reminded_on = NULL, overdue_on = NULL, row_version = row_version + 1`, l.sendOn, none(l.dueOn)); err != nil {
			return err
		}
	}
	if l.sentAt.IsZero() {
		if !l.hintedOn.IsZero() || l.sendOn.After(c.today) {
			return nil
		}
		if err := tellDesk(ctx, tx, c.now, "", who{side: c.side}, k, KindDue); err != nil {
			return err
		}
		return set(`hinted_on = $2`, c.today)
	}
	if l.dueOn.IsZero() {
		return nil
	}
	if over := l.dueOn.Before(c.today); over && l.overdueOn.IsZero() {
		late, err := s.missing(ctx, tx, c, k)
		if err != nil {
			return err
		}
		if len(late) > 0 {
			if err := tellDesk(ctx, tx, c.now, "", who{side: c.side}, k, KindOverdue); err != nil {
				return err
			}
		}
		return set(`overdue_on = $2`, c.today)
	} else if over || l.remindDays == 0 {
		return nil
	}
	last := l.remindedOn
	if last.IsZero() {
		last = command.Today(l.sentAt)
	}
	if last.AddDate(0, 0, l.remindDays).After(c.today) {
		return nil
	}
	late, err := s.missing(ctx, tx, c, k)
	if err != nil {
		return err
	}
	for _, id := range late {
		if err := tellOwn(ctx, tx, c.now, "", who{c.side, id}, KindReminder); err != nil {
			return err
		}
	}
	return set(`reminded_on = $2`, c.today)
}

// ending tells of what runs out, once for each day on which something does: the family or the member of the team, and once the office.
func (s *Service) ending(ctx context.Context, tx pgx.Tx, c school, k kind) error {
	if !k.required || k.frequency != everyYears && k.frequency != untilDay {
		return nil
	}
	ids := c.everybody(k.fits)
	records, err := s.records(ctx, tx, c.side, ids)
	if err != nil {
		return err
	}
	some := false
	for _, id := range ids {
		st := c.stands(k, c.people[id], records[id])
		if !st.runningOut {
			continue
		}
		tag, err := tx.Exec(ctx, `INSERT INTO `+c.side.warnings+` (kind_id, `+c.side.id()+`, ends_on) VALUES ($1::uuid, $2::uuid, $3) ON CONFLICT DO NOTHING`, k.id, id, st.ends)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		some = true
		if !k.internal {
			if err := tellOwn(ctx, tx, c.now, "", who{c.side, id}, KindExpires); err != nil {
				return err
			}
		}
	}
	if !some {
		return nil
	}
	return tellDesk(ctx, tx, c.now, "", who{side: c.side}, k, KindEnding)
}

// Maintain deletes for good what was in the bin for BinDays, in the night after the day that stood there, and what the school keeps no longer of whoever has left (DATA-MODEL §5).
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, sd := range sides {
			if err := sd.maintain(ctx, tx, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func (sd *side) maintain(ctx context.Context, tx pgx.Tx, now time.Time) error {
	today := command.Today(now)
	if err := sd.store.Empty(ctx, tx, now, today.AddDate(0, 0, -BinDays-1)); err != nil {
		return err
	}
	kinds, err := readKinds(ctx, tx, sd.about, "")
	if err != nil {
		return err
	}
	left, err := sd.gone(ctx, tx, now)
	if err != nil {
		return err
	}
	for _, k := range kinds {
		if k.kept == nil {
			continue
		}
		// Only whom there is something of is locked and written about.
		rows, err := tx.Query(ctx, `
			SELECT `+sd.id()+`::text FROM `+sd.store.Sealed.Table+` WHERE kind_id = $1::uuid AND `+sd.id()+` = ANY($2::uuid[])
			UNION SELECT `+sd.id()+`::text FROM `+sd.marks+` WHERE kind_id = $1::uuid AND `+sd.id()+` = ANY($2::uuid[]) ORDER BY 1`, k.id, over(left, *k.kept, today))
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			continue
		}
		if err := sd.lock(ctx, tx, ids...); err != nil {
			return err
		}
		if err := sd.store.ClearKind(ctx, tx, now, k.id, ids); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+sd.marks+` WHERE kind_id = $1::uuid AND `+sd.id()+` = ANY($2::uuid[])`, k.id, ids); err != nil {
			return err
		}
		for _, id := range ids {
			if err := logs(ctx, tx, now, session.Principal{}, sight{role: "SYSTEM"}, who{sd, id}, accesslog.Delete, purposeRetention, ""); err != nil {
				return err
			}
		}
	}
	return nil
}
