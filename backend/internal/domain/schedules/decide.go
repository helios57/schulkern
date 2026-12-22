package schedules

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
)

// RejectScheduleChange rejects a request with a reason that the family reads; the timetable stays as it is (slice 5B.2).
func (s *Service) RejectScheduleChange(ctx context.Context, req *schedulesv1.RejectScheduleChangeRequest) (*schedulesv1.RejectScheduleChangeResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.GetReason())
	if reason == "" || utf8.RuneCountInString(reason) > maxReason {
		return nil, status.Error(codes.InvalidArgument, "reason")
	}
	out := &schedulesv1.RejectScheduleChangeResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RejectScheduleChange", out, func(tx pgx.Tx, now time.Time) error {
		r, err := lockOpen(ctx, tx, p, req.GetRequestId())
		if err != nil {
			return err
		}
		if r.state != submitted {
			return errDecided
		}
		if r, err = s.close(ctx, tx, now, r, p.UserID, rejected, reason); err != nil {
			return err
		}
		out.Request = r.proto(true)
		if err := tellDecided(ctx, tx, now, p, r); err != nil {
			return err
		}
		return changed(ctx, tx, now, r, false)
	})
	if err != nil {
		return nil, s.done("rejecting a request", err)
	}
	return out, nil
}

// WithdrawScheduleChange takes back an open request: only the guardian who sent it, while she has custody of the child. Nobody gets a
// notice; the open pages follow live (PROFILES §3).
func (s *Service) WithdrawScheduleChange(ctx context.Context, req *schedulesv1.WithdrawScheduleChangeRequest) (*schedulesv1.WithdrawScheduleChangeResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &schedulesv1.WithdrawScheduleChangeResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "WithdrawScheduleChange", out, func(tx pgx.Tx, now time.Time) error {
		r, err := lockOpen(ctx, tx, p, req.GetRequestId())
		if err != nil {
			return err
		}
		st, err := studentFor(ctx, tx, dayOf(now), p, r.student)
		if status.Code(err) == codes.NotFound || (err == nil && (!r.own || !st.guardian)) {
			return status.Error(codes.PermissionDenied, "own_request")
		}
		if err != nil {
			return err
		}
		if r.state != submitted {
			return errDecided
		}
		if r, err = s.close(ctx, tx, now, r, p.UserID, withdrawn, ""); err != nil {
			return err
		}
		out.Request = r.proto(false)
		return changed(ctx, tx, now, r, false)
	})
	if err != nil {
		return nil, s.done("withdrawing a request", err)
	}
	return out, nil
}

// close ends a request without a change of the timetable and reads it again.
func (s *Service) close(ctx context.Context, tx pgx.Tx, now time.Time, r request, by, state, reason string) (request, error) {
	if _, err := tx.Exec(ctx, `
		UPDATE schedule_change_requests SET state = $2, decided_by = $3::uuid, decided_at = $4, reject_reason = NULLIF($5, ''), row_version = row_version + 1
		WHERE request_id = $1::uuid`, r.id, state, by, now, reason); err != nil {
		return request{}, err
	}
	r.state, r.rejectReason, r.version, r.decidedAt = state, reason, r.version+1, &now
	return r, tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, by).Scan(&r.deciderName)
}
