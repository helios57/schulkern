package papers

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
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
		c, err := s.read(ctx, tx, now, nil)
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
	// What each school year needs again gets its letter again, a year later.
	if k.frequency == yearly && !l.sentAt.IsZero() && command.Today(l.sentAt).Before(c.years.start()) {
		for l.sendOn.Before(c.years.start()) {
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
		if err := tellDesk(ctx, tx, c.now, "", "", k, KindDue); err != nil {
			return err
		}
		return set(`hinted_on = $2`, c.today)
	}
	if l.dueOn.IsZero() {
		return nil
	}
	if over := l.dueOn.Before(c.today); over && l.overdueOn.IsZero() {
		who, err := s.missing(ctx, tx, c, k)
		if err != nil {
			return err
		}
		if len(who) > 0 {
			if err := tellDesk(ctx, tx, c.now, "", "", k, KindOverdue); err != nil {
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
	who, err := s.missing(ctx, tx, c, k)
	if err != nil {
		return err
	}
	for _, id := range who {
		if err := tellFamily(ctx, tx, c.now, "", id, KindReminder); err != nil {
			return err
		}
	}
	return set(`reminded_on = $2`, c.today)
}

// ending tells of what runs out, once for each day on which something does: the family, and once the office.
func (s *Service) ending(ctx context.Context, tx pgx.Tx, c school, k kind) error {
	if !k.required || k.frequency != everyYears && k.frequency != untilDay {
		return nil
	}
	ids := make([]string, 0, len(c.people))
	for id, x := range c.people {
		if k.fits(x) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	records, err := s.records(ctx, tx, ids)
	if err != nil {
		return err
	}
	some := false
	for _, id := range ids {
		st := c.stands(k, c.people[id], records[id])
		if !st.runningOut {
			continue
		}
		tag, err := tx.Exec(ctx, `INSERT INTO document_warnings (kind_id, student_id, ends_on) VALUES ($1::uuid, $2::uuid, $3) ON CONFLICT DO NOTHING`, k.id, id, st.ends)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		some = true
		if !k.internal {
			if err := tellFamily(ctx, tx, c.now, "", id, KindExpires); err != nil {
				return err
			}
		}
	}
	if !some {
		return nil
	}
	return tellDesk(ctx, tx, c.now, "", "", k, KindEnding)
}

// Maintain deletes for good what has been in the bin for BinDays, and what the school keeps no longer of whoever has left (DATA-MODEL §5).
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		today := command.Today(now)
		if err := documents.Children.Empty(ctx, tx, now, today.AddDate(0, 0, -BinDays)); err != nil {
			return err
		}
		kinds, err := readKinds(ctx, tx, "")
		if err != nil {
			return err
		}
		_, left, err := attending.At(ctx, tx, today)
		if err != nil {
			return err
		}
		for _, k := range kinds {
			if k.kept == nil {
				continue
			}
			gone := []string{}
			for id, x := range left {
				if !x.Since.AddDate(*k.kept, 0, 0).After(today) {
					gone = append(gone, id)
				}
			}
			// Only whom there is something of is locked and written about.
			rows, err := tx.Query(ctx, `
				SELECT student_id::text FROM student_documents WHERE kind_id = $1::uuid AND student_id = ANY($2::uuid[])
				UNION SELECT student_id::text FROM student_document_marks WHERE kind_id = $1::uuid AND student_id = ANY($2::uuid[]) ORDER BY 1`, k.id, gone)
			if err != nil {
				return err
			}
			if gone, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || len(gone) == 0 {
				if err != nil {
					return err
				}
				continue
			}
			if err := people.LockStudents(ctx, tx, gone); err != nil {
				return err
			}
			if err := documents.Children.ClearKind(ctx, tx, now, k.id, gone); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM student_document_marks WHERE kind_id = $1::uuid AND student_id = ANY($2::uuid[])`, k.id, gone); err != nil {
				return err
			}
			for _, id := range gone {
				if _, err := accesslog.Append(ctx, tx, accesslog.Entry{At: now, Role: "SYSTEM", Action: accesslog.Delete, Student: id, Fields: []string{field}, Purpose: purposeRetention}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
