package health

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/kitchen"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// ListSafetyFlags lists the open to-dos of the school admins, the oldest first.
func (s *Service) ListSafetyFlags(ctx context.Context, _ *healthv1.ListSafetyFlagsRequest) (*healthv1.ListSafetyFlagsResponse, error) {
	now := s.clock.Now()
	day := duty.DayOf(now)
	out := &healthv1.ListSafetyFlagsResponse{}
	err := s.access(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT f.flag_id::text, f.student_id::text, f.opened_at, coalesce(u.first_name || ' ' || u.last_name, '')
			FROM vital_interest_flags f LEFT JOIN users u ON u.user_id = f.opened_by WHERE f.closed_at IS NULL ORDER BY f.opened_at, f.flag_id`)
		if err != nil {
			return err
		}
		type open struct {
			id, student, by string
			at              time.Time
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (o open, err error) {
			err = r.Scan(&o.id, &o.student, &o.at, &o.by)
			return o, err
		})
		if err != nil {
			return err
		}
		for _, o := range list {
			x, err := load(ctx, tx, day, o.student)
			if err != nil {
				return err
			}
			custodians, err := people.CustodiansOf(ctx, tx, day, o.student)
			if err != nil {
				return err
			}
			flag := &healthv1.SafetyFlag{Id: o.id, Student: x.student(), OpenedAt: timestamppb.New(o.at), RevokedByName: o.by}
			for _, c := range custodians {
				flag.Guardians = append(flag.Guardians, &corev1.EmergencyContact{Id: c.GuardianID, Name: c.Name, Phones: c.Phones, Guardian: true})
			}
			out.Flags = append(out.Flags, flag)
		}
		return nil
	})
	if err != nil {
		return nil, s.done("listing the to-dos", err)
	}
	return out, nil
}

// CloseSafetyFlag closes a to-do after the talk with the parents.
func (s *Service) CloseSafetyFlag(ctx context.Context, req *healthv1.CloseSafetyFlagRequest) (*healthv1.CloseSafetyFlagResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetFlagId()) {
		return nil, invalid("flag_id")
	}
	out := &healthv1.CloseSafetyFlagResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CloseSafetyFlag", out, func(pgx.Tx, time.Time) error { return nil }, func(tx pgx.Tx, now time.Time) error {
		var student, revokedBy string
		err := tx.QueryRow(ctx, `SELECT student_id::text, coalesce(opened_by::text, '') FROM vital_interest_flags WHERE flag_id = $1::uuid`, req.GetFlagId()).Scan(&student, &revokedBy)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "flag")
		}
		if err != nil {
			return err
		}
		// The student's row first, like the consent that closes the flag too.
		if err := people.LockStudents(ctx, tx, []string{student}); err != nil {
			return err
		}
		var open bool
		if err := tx.QueryRow(ctx, `SELECT closed_at IS NULL FROM vital_interest_flags WHERE flag_id = $1::uuid`, req.GetFlagId()).Scan(&open); err != nil {
			return err
		}
		if !open {
			return status.Error(codes.FailedPrecondition, "closed")
		}
		if !req.GetTalked() {
			return status.Error(codes.FailedPrecondition, "talk_required")
		}
		if err := kitchen.Watch(ctx, tx, now, []string{student}, func() error { return diet.CloseFlag(ctx, tx, now, student, p.UserID, false) }); err != nil {
			return err
		}
		if err := tellFlagClosed(ctx, tx, now, p.UserID, student, revokedBy); err != nil {
			return err
		}
		if err := changed(ctx, tx, now, student, 0); err != nil {
			return err
		}
		out.ClosedAt = timestamppb.New(now)
		_, err = accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: asAdmin, Action: accesslog.Delete, Student: student, Fields: []string{fieldFlag}, Purpose: purposeTalk})
		return err
	})
	if err != nil {
		return nil, s.done("closing a to-do", err)
	}
	return out, nil
}
