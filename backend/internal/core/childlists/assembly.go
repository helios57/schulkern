package childlists

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// NewService returns the service; data is the directory with the fields of core and of the enabled features, keys seal the answers
// to the own fields.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, data *childdata.Directory, hooks *duty.Hooks, keys *crypto.Keys) *Service {
	return &Service{pool: pool, clock: c, log: log, data: data, duty: hooks, keys: keys, run: command.Runner{Feature: "childlists", Pool: pool, Clock: c, Log: log}}
}

// SetAsking registers the feature that asks; only at the start.
func (s *Service) SetAsking(a Asking) { s.asking = a }
