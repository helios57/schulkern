package papers

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// JobDaily is the job of each morning: the letters that are due, the reminders, and what runs out.
const JobDaily = "documents.daily"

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
