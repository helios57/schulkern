package onsite

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/presence"
)

// NewHooks returns the hooks over the presence of the children.
func NewHooks(p *presence.Hooks) *Hooks { return &Hooks{presence: p} }

// AddPlaces registers a feature that knows where the children are.
func (h *Hooks) AddPlaces(p Places) { h.places = append(h.places, p) }

// SetCheckIn registers the feature that keeps the check-in.
func (h *Hooks) SetCheckIn(c CheckIn) { h.checkIn = c }

// WithHooks lets the features follow what changes (Hooks.AddFollower).
func (s *Service) WithHooks(h *Hooks) *Service {
	s.hooks = h
	return s
}

// NewService returns the service. wake is the job runner's Wake (nil for none).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, wake func()) *Service {
	return NewServiceOn(command.Runner{Feature: "onsite", Pool: pool, Clock: c, Log: log, Wake: wake})
}

// NewServiceOn runs the commands with a runner of the caller: the demo writes its examples in one transaction.
func NewServiceOn(run command.Runner) *Service { return &Service{run: run} }

// today is the school's date of an instant.
func today(now time.Time) time.Time {
	t := now.In(clock.Zurich)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// WithHooks lets the features follow what changes (Hooks.AddFollower).
func (s *Visits) WithHooks(h *Hooks) *Visits {
	s.hooks = h
	return s
}

// NewVisits returns the service. wake is the job runner's Wake (nil for none).
func NewVisits(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, wake func()) *Visits {
	return NewVisitsOn(command.Runner{Feature: "visits", Pool: pool, Clock: c, Log: log, Wake: wake})
}

// NewVisitsOn is NewServiceOn for the visits.
func NewVisitsOn(run command.Runner) *Visits { return &Visits{run: run} }

// ForgetVisits deletes the visits of the days that are over.
func ForgetVisits(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	if _, err := pool.Exec(ctx, `DELETE FROM visits WHERE day < $1::date`, today(now)); err != nil {
		return fmt.Errorf("onsite: deleting the visits that are over: %w", err)
	}
	return nil
}

// AddFollower registers a feature that follows the absences of the staff and the visits.
func (h *Hooks) AddFollower(f Follower) { h.followers = append(h.followers, f) }
