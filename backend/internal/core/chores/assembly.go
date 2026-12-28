package chores

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
)

// NewService returns the service. wake is the job runner's Wake (nil for none).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, wake func()) *Service {
	return NewServiceOn(command.Runner{Feature: "chores", Pool: pool, Clock: c, Log: log, Wake: wake})
}

// NewServiceOn runs the commands with a runner of the caller: the demo writes its examples in one transaction.
func NewServiceOn(run command.Runner) *Service {
	return &Service{run: run, terms: &halfdays.Hooks{}, presence: &presence.Hooks{}, onsite: &onsite.Hooks{}, duty: &duty.Hooks{}}
}

// WithHooks says whom to ask for the epochs, for who is there, for the check-in of today and for whom a teacher teaches.
func (s *Service) WithHooks(terms *halfdays.Hooks, p *presence.Hooks, o *onsite.Hooks, d *duty.Hooks) *Service {
	s.terms, s.presence, s.onsite, s.duty = terms, p, o, d
	return s
}

// Maintain deletes a year after the end of a school year who had which chore in it, with what was done or skipped, and the chores that nobody has any more
// (OPERATIONAL, DATA-MODEL §5). The day an epoch ended is known by the feature that keeps the epochs; without it an assignment for one goes a year later.
func (s *Service) Maintain(ctx context.Context, now time.Time) error {
	return pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		var end *time.Time
		today := command.Today(now)
		if err := tx.QueryRow(ctx, `SELECT max(upper(period)) FROM released_years WHERE upper(period) <= $1::date`, today.AddDate(-1, 0, 0)).Scan(&end); err != nil || end == nil {
			return err
		}
		terms, err := s.terms.Epochs(ctx, tx, time.Time{}, end.AddDate(0, 0, -1))
		if err != nil {
			return err
		}
		over := []string{}
		for _, t := range terms {
			if t.Last.Before(*end) {
				over = append(over, t.ID)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chore_assignments WHERE day < $1::date OR last_week < $1::date OR term_id = ANY($2::uuid[]) OR term_id IS NOT NULL AND created_at < $3::date`,
			*end, over, end.AddDate(-1, 0, 0)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			DELETE FROM chores ch WHERE NOT EXISTS (SELECT 1 FROM chore_assignments a WHERE a.chore_id = ch.chore_id)
			  AND (ch.archived_at < $1::date OR ch.academic_year_id IN (SELECT academic_year_id FROM released_years WHERE upper(period) <= $1::date))`, *end)
		return err
	})
}
