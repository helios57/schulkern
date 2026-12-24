// Package surveys serves schulkern.epochs.v1.SurveyService (slices 2H.1 and 2H.2; REQ-CUST-ACAD-032, -033, -068; UJ-19.S14–S18, S40, E13–E18,
// E31, E35, E40, E41): the anonymous surveys of an epoch.
//
// Anonymity is a property of what is stored, not of what is shown. survey_participation says that a student answered, survey_answers
// what was answered, and nothing connects the two: an answer has no person, no time and no order, its key is random, and every new
// answer rewrites the rows of its survey in a random order (mix), so neither the place of a row nor its transaction gives a pair away.
// The stored command, the events, the audit trail, the notices and the log never hold an answer. A survey that has closed never opens
// again, and no result is served before: otherwise one late answer would be the difference between two reads.
package surveys

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Service implements SurveyService.
type Service struct {
	epochsv1.UnimplementedSurveyServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, clock: c, log: log}
}

// caller is the signed-in person when her roles allow the action.
func caller(ctx context.Context, action authz.Action) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return p, status.Error(codes.Unauthenticated, "no session")
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, action) {
		return p, status.Error(codes.PermissionDenied, "permission denied")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func invalid(field string) error { return status.Error(codes.InvalidArgument, field) }
func failed(code string) error   { return status.Error(codes.FailedPrecondition, code) }

func dateText(t time.Time) string { return t.Format(time.DateOnly) }

func localDate(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// dayOf is a LocalDate as a day; ok is false for none and for a date that does not exist.
func dayOf(d *commonv1.LocalDate) (t time.Time, ok bool) {
	if d == nil {
		return t, false
	}
	t = time.Date(int(d.Year), time.Month(d.Month), int(d.Day), 0, 0, 0, 0, time.UTC)
	return t, t.Year() == int(d.Year) && int(t.Month()) == int(d.Month) && t.Day() == int(d.Day)
}

// startOf is the first instant of a day in Europe/Zurich.
func startOf(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, clock.Zurich)
}

func earliest(days ...time.Time) time.Time {
	out := days[0]
	for _, d := range days[1:] {
		if d.Before(out) {
			out = d
		}
	}
	return out
}

// done turns an error of the database into INTERNAL and keeps a status as it is. The log names what failed, never the error: the text
// of a database error can hold values of a row.
func (s *Service) done(what string, err error) error {
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "surveys", what, err)
}

// command runs do once per idempotency key in one transaction and stores the answer. do gets the transaction alone and reads the clock
// itself once it holds its locks: what is still allowed (an open survey) is decided there, not before a wait.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message, do func(tx pgx.Tx) error) error {
	if !isUUID(key) {
		return invalid("idempotency_key")
	}
	return catalog.Retried(func() error {
		proto.Reset(out)
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
				return err
			}
			var stored []byte
			var owner, storedMethod string
			err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
				Scan(&stored, &owner, &storedMethod)
			if err == nil {
				if owner != p.UserID || storedMethod != method {
					return invalid("idempotency_key")
				}
				return proto.Unmarshal(stored, out)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err := do(tx); err != nil {
				return err
			}
			response, err := proto.Marshal(out)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5)`,
				key, p.UserID, method, response, s.clock.Now())
			return err
		})
	})
}
