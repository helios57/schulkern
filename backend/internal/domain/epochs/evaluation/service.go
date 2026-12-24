// Package evaluation serves schulkern.epochs.v1.EvaluationService (slice 2F.10; REQ-CUST-ACAD-018; UJ-16.S52, S55, E45, UJ-15.S46,
// E32, UJ-17.S91, E91): what happens after the completions of an epoch are entered. It knows which modules of a student's epoch take
// a completion and which are open, tells the student and her coach once when nothing is open, the guardians when the coach asks for
// it, whoever was not told on the first day of the next epoch, and reminds the teachers of what is open on the days the school sets.
package evaluation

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
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// PlanMaker makes or finds the plan of a student for an epoch (plans.PlanFor): a student with only an approved self module may have
// none yet, and the plan holds who was told.
type PlanMaker func(ctx context.Context, tx pgx.Tx, now time.Time, student, epoch string) (string, error)

// Service implements EvaluationService and the jobs after an epoch.
type Service struct {
	epochsv1.UnimplementedEvaluationServiceServer
	pool    catalog.Conn
	clock   clock.Clock
	log     *slog.Logger
	planFor PlanMaker
	people  *people.Hooks
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, planFor PlanMaker, hooks *people.Hooks) *Service {
	return NewServiceOn(pool, c, log, planFor, hooks)
}

// NewServiceOn returns the service on a pool or inside the transaction of a caller (the demo seed, whose reset is one transaction).
func NewServiceOn(db catalog.Conn, c clock.Clock, log *slog.Logger, planFor PlanMaker, hooks *people.Hooks) *Service {
	return &Service{pool: db, clock: c, log: log, planFor: planFor, people: hooks}
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func dayText(t time.Time) string { return t.Format(time.DateOnly) }

// allowed refuses a caller whose roles do not hold the action.
func allowed(p session.Principal, a authz.Action) error {
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, a) {
		return status.Error(codes.PermissionDenied, "permission denied")
	}
	return nil
}

// done turns an error of the database into INTERNAL and keeps a status as it is.
func (s *Service) done(what string, err error) error {
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "evaluation", what, err)
}

// command runs do once per idempotency key in one transaction and stores the answer.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message, do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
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
					return status.Error(codes.InvalidArgument, "idempotency_key")
				}
				return proto.Unmarshal(stored, out)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err := do(tx, now); err != nil {
				return err
			}
			if err := people.AskAgain(ctx, tx); err != nil {
				return err
			}
			response, err := proto.Marshal(out)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5)`,
				key, p.UserID, method, response, now)
			return err
		})
	})
}

// actsFor checks that the caller acts for the student as her coach: her coach of today, that coach's deputy of today or the school admin;
// in the summer the coach at the end of the school year that ended (catalog.SchoolDay), a deputy only during her own period. A student
// who left has none; else PERMISSION_DENIED "coachee".
func actsFor(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, student string) error {
	today := catalog.Day(now)
	day, err := catalog.SchoolDay(ctx, db, today)
	if err != nil {
		return err
	}
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		var enrolled bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date)`,
			student, dayText(day)).Scan(&enrolled); err != nil {
			return err
		}
		if enrolled {
			return nil
		}
		return status.Error(codes.PermissionDenied, "coachee")
	}
	r, err := people.CoachRelationsAt(ctx, db, day, today, p.UserID, student)
	if err != nil {
		return err
	}
	if !r.CoachOf(student) {
		return status.Error(codes.PermissionDenied, "coachee")
	}
	return nil
}
