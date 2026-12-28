package chores

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"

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
