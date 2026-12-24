package staff

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Service implements StaffService.
type Service struct {
	corev1.UnimplementedStaffServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	// wake starts the job runner after a commit; endSessions closes the sockets of ended sessions.
	wake        func()
	endSessions func(sessionIDs []string)
	// domain is the demo's mail domain (checkDemo); "" elsewhere.
	domain notify.MailDomain
	// people hands over what a leaver holds, with the features' Lifecycle.
	people *people.Service
}

// WithPeople sets the service that hands over what a staff member who leaves holds.
func (s *Service) WithPeople(p *people.Service) *Service {
	s.people = p
	return s
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, domain notify.MailDomain, wake func(), endSessions func(sessionIDs []string)) *Service {
	return &Service{pool: pool, clock: c, log: log, domain: domain, wake: wake, endSessions: endSessions}
}

func principal(ctx context.Context) (session.Principal, people.Actor, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, people.Actor{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, people.Actor{UserID: p.UserID, Roles: p.Roles}, nil
}

// command runs a command once per idempotency key (PROTO-CONTRACTS §4): the answer is stored in the command's own
// transaction, so a repeated request does nothing twice and a refused one can be sent again with the same key. What it stores holds no
// answer, which names people and their reasons: a repeated request reads the answer again (again, nil for an empty one). The
// notices of the batch are mailed after the commit.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, do func(pgx.Tx, time.Time, *notify.Batch) error, again func(pgx.Tx) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return status.Error(codes.InvalidArgument, "idempotency_key")
			}
			if again == nil {
				return nil
			}
			return again(tx)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		batch := notify.NewBatch(p.UserID, now)
		if err := do(tx, now, batch); err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, '\x', $4)`, key, p.UserID, method, now)
		return err
	})
	if err != nil {
		return s.fail(err, method)
	}
	s.wake()
	return nil
}

// refusals are the errors of the package with the status and message a caller gets (staff.proto).
var refusals = []struct {
	err     error
	code    codes.Code
	message string
}{
	{ErrNotFound, codes.NotFound, "not found"},
	{ErrNotChecked, codes.InvalidArgument, "checked"},
	{ErrReason, codes.InvalidArgument, "reason"},
	{ErrSelf, codes.FailedPrecondition, "self"},
	{people.ErrLastAdmin, codes.FailedPrecondition, "last_admin"},
	{ErrNotActive, codes.FailedPrecondition, "not_active"},
	{ErrSoleAdmin, codes.FailedPrecondition, "sole_admin"},
	{ErrNoApprover, codes.FailedPrecondition, "no_approver"},
	{ErrDemo, codes.FailedPrecondition, "demo"},
	{ErrNotOpener, codes.FailedPrecondition, "not_opener"},
	{ErrOpener, codes.FailedPrecondition, "opener"},
	{ErrNotOpen, codes.FailedPrecondition, "not_open"},
	{ErrNotOffice, codes.PermissionDenied, "not_office"},
	{ErrLastDay, codes.InvalidArgument, "last_day"},
	{ErrSuccessor, codes.InvalidArgument, "successor"},
	{ErrMessage, codes.InvalidArgument, "message"},
	{ErrNoHandover, codes.FailedPrecondition, "no_handover"},
	{ErrNoExit, codes.FailedPrecondition, "no_exit"},
	{ErrStale, codes.Aborted, "stale"},
	{ErrNotAdmin, codes.PermissionDenied, "not_admin"},
	{auth.ErrStepUpRequired, codes.FailedPrecondition, auth.StepUpRequired},
	{auth.ErrNoSession, codes.Unauthenticated, "no session"},
}

// fail maps an error to its status; a held-back warning has none (the caller answers it); anything unknown is INTERNAL and logged by its command, never with its text.
func (s *Service) fail(err error, what string) error {
	if errors.Is(err, errWarned) {
		return err
	}
	for _, r := range refusals {
		if errors.Is(err, r.err) {
			return status.Error(r.code, r.message)
		}
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "staff", what, err)
}

func recoveryProto(r Recovery, readerID string) *corev1.StaffRecovery {
	out := &corev1.StaffRecovery{Id: r.ID, UserId: r.UserID, Name: r.Name, OpenedByName: r.OpenedByName, OpenedByMe: r.OpenedBy == readerID,
		OpenedAt: timestamppb.New(r.OpenedAt), Reason: r.Reason, DecidedByName: r.DecidedByName, DeclineReason: r.DeclineReason,
		State: corev1.StaffRecoveryState(corev1.StaffRecoveryState_value["STAFF_RECOVERY_STATE_"+r.State])}
	if r.DecidedAt != nil {
		out.DecidedAt = timestamppb.New(*r.DecidedAt)
	}
	return out
}

// GetStaffStanding returns what is under way for a staff member.
func (s *Service) GetStaffStanding(ctx context.Context, req *corev1.GetStaffStandingRequest) (*corev1.GetStaffStandingResponse, error) {
	p, _, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var staff bool
	if !isUUID(req.GetUserId()) {
		return nil, s.fail(ErrNotFound, "GetStaffStanding")
	}
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users u WHERE u.user_id = $1::uuid AND (u.roles & $2 <> 0 OR EXISTS (
		SELECT 1 FROM staff_exits x WHERE x.user_id = u.user_id AND x.state IN ('ENDED', 'DONE'))))`,
		req.GetUserId(), int32(authz.StaffRoles)).Scan(&staff); err != nil {
		return nil, s.fail(err, "GetStaffStanding")
	}
	if !staff {
		return nil, s.fail(ErrNotFound, "GetStaffStanding")
	}
	r, err := CurrentRecovery(ctx, s.pool, s.clock.Now(), req.GetUserId())
	if err != nil {
		return nil, s.fail(err, "GetStaffStanding")
	}
	out := &corev1.GetStaffStandingResponse{}
	if r != nil {
		out.Recovery = recoveryProto(*r, p.UserID)
	}
	x, err := CurrentExit(ctx, s.pool, req.GetUserId())
	if err != nil {
		return nil, s.fail(err, "GetStaffStanding")
	}
	if out.Exit, err = s.exitAnswer(ctx, s.pool, x); err != nil {
		return nil, s.fail(err, "GetStaffStanding")
	}
	return out, nil
}

// recoveryAnswer reads a recovery again for a repeated command.
func recoveryAnswer(ctx context.Context, tx pgx.Tx, readerID, where, id string) (*corev1.StaffRecovery, error) {
	r, err := scanRecovery(tx.QueryRow(ctx, recoveryQuery+where, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("staff: reading a recovery: %w", err)
	}
	return recoveryProto(r, readerID), nil
}

// OpenStaffRecovery opens a recovery. See the contract in staff.proto.
func (s *Service) OpenStaffRecovery(ctx context.Context, req *corev1.OpenStaffRecoveryRequest) (*corev1.OpenStaffRecoveryResponse, error) {
	p, actor, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.OpenStaffRecoveryResponse{}
	return out, s.command(ctx, p, req.GetIdempotencyKey(), "OpenStaffRecovery", func(tx pgx.Tx, now time.Time, batch *notify.Batch) error {
		if err := checkDemo(ctx, tx, s.domain, p.SessionID, req.GetUserId()); err != nil {
			return err
		}
		r, err := OpenRecovery(ctx, tx, now, actor, p.SessionID, req.GetUserId(), req.GetCheckedInPerson(), req.GetReason(), batch)
		if err != nil {
			return err
		}
		out.Recovery = recoveryProto(r, p.UserID)
		return people.Announce(ctx, tx, now, r.UserID)
	}, func(tx pgx.Tx) (err error) {
		out.Recovery, err = recoveryAnswer(ctx, tx, p.UserID, `WHERE r.user_id = $1::uuid ORDER BY r.opened_at DESC, r.recovery_id DESC LIMIT 1`, req.GetUserId())
		return err
	})
}

// ApproveStaffRecovery approves a recovery; once it committed, the person's sockets close with 1008.
func (s *Service) ApproveStaffRecovery(ctx context.Context, req *corev1.ApproveStaffRecoveryRequest) (*corev1.ApproveStaffRecoveryResponse, error) {
	p, actor, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var ended []string
	out := &corev1.ApproveStaffRecoveryResponse{}
	if err := s.command(ctx, p, req.GetIdempotencyKey(), "ApproveStaffRecovery", func(tx pgx.Tx, now time.Time, batch *notify.Batch) error {
		r, sessions, err := ApproveRecovery(ctx, tx, now, actor, p.SessionID, req.GetRecoveryId(), batch)
		if err != nil {
			return err
		}
		if err := checkDemo(ctx, tx, s.domain, p.SessionID, r.UserID); err != nil {
			return err
		}
		ended = sessions
		out.Recovery = recoveryProto(r, p.UserID)
		return people.Announce(ctx, tx, now, r.UserID)
	}, func(tx pgx.Tx) (err error) {
		out.Recovery, err = recoveryAnswer(ctx, tx, p.UserID, `WHERE r.recovery_id = $1::uuid`, req.GetRecoveryId())
		return err
	}); err != nil {
		return nil, err
	}
	s.endSessions(ended)
	return out, nil
}

// DeclineStaffRecovery declines a recovery.
func (s *Service) DeclineStaffRecovery(ctx context.Context, req *corev1.DeclineStaffRecoveryRequest) (*corev1.DeclineStaffRecoveryResponse, error) {
	p, actor, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.DeclineStaffRecoveryResponse{}
	return out, s.command(ctx, p, req.GetIdempotencyKey(), "DeclineStaffRecovery", func(tx pgx.Tx, now time.Time, batch *notify.Batch) error {
		r, err := DeclineRecovery(ctx, tx, now, actor, req.GetRecoveryId(), req.GetReason(), batch)
		if err != nil {
			return err
		}
		out.Recovery = recoveryProto(r, p.UserID)
		return people.Announce(ctx, tx, now, r.UserID)
	}, func(tx pgx.Tx) (err error) {
		out.Recovery, err = recoveryAnswer(ctx, tx, p.UserID, `WHERE r.recovery_id = $1::uuid`, req.GetRecoveryId())
		return err
	})
}

// OpenRecoveries are the recoveries the school admin can decide, for her dashboard (people.Service.WithRecoveries).
func OpenRecoveries(ctx context.Context, db people.Querier, adminID string) ([]*corev1.StaffRecovery, error) {
	list, err := ToApprove(ctx, db, adminID)
	if err != nil {
		return nil, err
	}
	var out []*corev1.StaffRecovery
	for _, r := range list {
		out = append(out, recoveryProto(r, adminID))
	}
	return out, nil
}

// WithdrawStaffRecovery takes the caller's own open recovery back. See the contract in staff.proto.
func (s *Service) WithdrawStaffRecovery(ctx context.Context, req *corev1.WithdrawStaffRecoveryRequest) (*corev1.WithdrawStaffRecoveryResponse, error) {
	p, actor, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.WithdrawStaffRecoveryResponse{}
	return out, s.command(ctx, p, req.GetIdempotencyKey(), "WithdrawStaffRecovery", func(tx pgx.Tx, now time.Time, batch *notify.Batch) error {
		r, err := WithdrawRecovery(ctx, tx, now, actor, req.GetRecoveryId(), batch)
		if err != nil {
			return err
		}
		return people.Announce(ctx, tx, now, r.UserID)
	}, nil)
}
