package plans

// Several enrolments at once (REQ-CUST-ACAD-008; UJ-15.S63): RemoveEnrolments takes a set out of a plan in one transaction.

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// maxSet is the most enrolments of one call: a window never holds near as many.
const maxSet = 20

// setOf checks the IDs of a call and leaves each once, in the order given.
func setOf(field string, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if !isUUID(id) {
			return nil, status.Error(codes.InvalidArgument, field)
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 || len(out) > maxSet {
		return nil, status.Error(codes.InvalidArgument, field)
	}
	return out, nil
}

// lockSet takes the plan and then the offerings of the enrolments, in the order of lock.go. All of them belong to one plan of the
// student; else NOT_FOUND "enrolment" (nothing of another student is locked).
func lockSet(ctx context.Context, tx pgx.Tx, student string, enrolments []string) error {
	var plans, offerings []string
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(array_agg(DISTINCT pl.plan_id::text), '{}'), coalesce(array_agg(en.offering_id::text), '{}')
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE en.enrolment_id = ANY($1::uuid[]) AND pl.student_id = $2::uuid`, enrolments, student).Scan(&plans, &offerings); err != nil {
		return err
	}
	if len(plans) != 1 || len(offerings) != len(enrolments) {
		return status.Error(codes.NotFound, "enrolment")
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM epoch_plans WHERE plan_id = $1::uuid FOR UPDATE`, plans[0]); err != nil {
		return err
	}
	return lockOfferings(ctx, tx, offerings...)
}

// takeOut removes the enrolments one by one with the rules of Withdraw; the first refusal or warning ends the whole set.
func (s *Service) takeOut(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, enrolments []string) (*epochsv1.WithdrawResponse, error) {
	var last *epochsv1.WithdrawResponse
	for _, id := range enrolments {
		req := &epochsv1.WithdrawRequest{StudentId: student, EnrolmentId: id}
		if err := wholeYearFirst(ctx, tx, now, p, student, id); err != nil {
			return nil, err
		}
		who, staff, err := s.withdrawActor(ctx, tx, now, p, req)
		if err != nil {
			return nil, err
		}
		last = &epochsv1.WithdrawResponse{}
		if err := s.withdrawIn(ctx, tx, now, p, who, staff, req, nil, last); err != nil {
			return last, err
		}
	}
	return last, nil
}

// RemoveEnrolments removes several enrolments of one plan in one transaction: all of them or none.
func (s *Service) RemoveEnrolments(ctx context.Context, req *epochsv1.RemoveEnrolmentsRequest) (*epochsv1.RemoveEnrolmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := setOf("enrolment_ids", req.GetEnrolmentIds())
	if err != nil {
		return nil, err
	}
	out := &epochsv1.RemoveEnrolmentsResponse{}
	var held *epochsv1.RemoveEnrolmentsResponse
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemoveEnrolments", out, func(tx pgx.Tx, now time.Time) error {
		held = nil
		student, _, err := actorOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if err := lockSet(ctx, tx, student, ids); err != nil {
			return err
		}
		got, err := s.takeOut(ctx, tx, now, p, student, ids)
		if errors.Is(err, errWarned) {
			held = &epochsv1.RemoveEnrolmentsResponse{Warnings: got.Warnings, TotalTenths: got.TotalTenths, MinTenths: got.MinTenths}
			return err
		}
		if err != nil {
			return err
		}
		out.Plan, out.RemovedEnrolmentIds = got.Plan, ids
		// The coach's removal below the minimum is done and said (WORKLOAD_LOW), as by Withdraw.
		out.Warnings, out.TotalTenths, out.MinTenths = got.Warnings, got.TotalTenths, got.MinTenths
		return nil
	})
	if errors.Is(err, errWarned) {
		// Held back as a whole: what the transaction took out before the warning is there again.
		return held, nil
	}
	if err != nil {
		return nil, s.done("removing enrolments", err)
	}
	return out, nil
}
