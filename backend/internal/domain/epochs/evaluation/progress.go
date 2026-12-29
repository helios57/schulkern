package evaluation

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// *Eltern benachrichtigen* (slice 2F.10; UJ-16.S55, E45; board CoachPlans): the coach sees how far the completions of a coachee's epoch
// are and tells the guardians once nothing is open, at most once.

// findEpoch reads the epoch of a request.
func findEpoch(ctx context.Context, db catalog.DB, id string) (catalog.Epoch, error) {
	e, err := catalog.Find(ctx, db, id)
	if errors.Is(err, catalog.ErrNotFound) {
		return e, status.Error(codes.NotFound, "epoch")
	}
	return e, err
}

// progressOf reads how far the completions of the student's epoch are.
func progressOf(ctx context.Context, db catalog.DB, now time.Time, student string, e catalog.Epoch) (*epochsv1.CompletionProgress, error) {
	list, err := completionsOf(ctx, db, now, e, student)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.CompletionProgress{StudentId: student, EpochId: e.ID, EpochNumber: int32(e.Number), Modules: int32(len(list)), Open: int32(openOf(list))}
	out.Due = len(list) > 0 && (out.Open == 0 || !catalog.Day(now).Before(e.ClosingFirst))
	var parents *time.Time
	err = db.QueryRow(ctx, `
		SELECT pl.completions_notified_at IS NOT NULL, pl.parents_notified_at, coalesce(u.first_name || ' ' || u.last_name, '')
		FROM epoch_plans pl LEFT JOIN users u ON u.user_id = pl.parents_notified_by
		WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid`, student, e.ID).Scan(&out.CompletedNotified, &parents, &out.ParentsNotifiedBy)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if parents != nil {
		out.ParentsNotifiedOn = catalog.DateProto(catalog.Day(*parents))
	}
	next, ok, err := catalog.NextEpoch(ctx, db, e)
	if err != nil {
		return nil, err
	}
	if ok {
		out.NextEpochNumber, out.NextEpochFirstDay = int32(next.Number), catalog.DateProto(next.First)
	}
	guardians, err := guardiansOf(ctx, db, now, student)
	if err != nil {
		return nil, err
	}
	for _, g := range guardians {
		out.GuardianNames = append(out.GuardianNames, g.name)
	}
	return out, nil
}

// GetCompletionProgress reads how far the completions of a coachee's epoch are. See the contract in evaluation.proto.
func (s *Service) GetCompletionProgress(ctx context.Context, req *epochsv1.GetCompletionProgressRequest) (*epochsv1.GetCompletionProgressResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionCoachPlans); err != nil {
		return nil, err
	}
	if err := idsOf(req.GetStudentId(), req.GetEpochId()); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	e, err := findEpoch(ctx, s.pool, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	if err := actsFor(ctx, s.pool, p, now, req.GetStudentId()); err != nil {
		return nil, s.done("finding the coachee", err)
	}
	progress, err := progressOf(ctx, s.pool, now, req.GetStudentId(), e)
	if err != nil {
		return nil, s.done("reading the progress of the completions", err)
	}
	return &epochsv1.GetCompletionProgressResponse{Progress: progress}, nil
}

// idsOf checks the student and the epoch of a request.
func idsOf(student, epoch string) error {
	if !isUUID(student) {
		return status.Error(codes.InvalidArgument, "student_id")
	}
	if !isUUID(epoch) {
		return status.Error(codes.InvalidArgument, "epoch_id")
	}
	return nil
}

// NotifyParents tells the guardians of a coachee. See the contract in evaluation.proto.
func (s *Service) NotifyParents(ctx context.Context, req *epochsv1.NotifyParentsRequest) (*epochsv1.NotifyParentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionCoachPlans); err != nil {
		return nil, err
	}
	student := req.GetStudentId()
	if err := idsOf(student, req.GetEpochId()); err != nil {
		return nil, err
	}
	out := &epochsv1.NotifyParentsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "NotifyParents", out, func(tx pgx.Tx, now time.Time) error {
		e, err := findEpoch(ctx, tx, req.GetEpochId())
		if err != nil {
			return err
		}
		if err := actsFor(ctx, tx, p, now, student); err != nil {
			return err
		}
		modes, err := ModesIn(ctx, tx, now, e, student)
		if err != nil {
			return err
		}
		if modes.Feedback(student) {
			return status.Error(codes.FailedPrecondition, "feedback_level")
		}
		planID, told, err := s.lockPlan(ctx, tx, now, student, e.ID)
		if err != nil {
			return err
		}
		if told.parents {
			return status.Error(codes.FailedPrecondition, "already_sent")
		}
		list, err := completionsOf(ctx, tx, now, e, student)
		if err != nil {
			return err
		}
		if len(list) == 0 || openOf(list) > 0 {
			return status.Error(codes.FailedPrecondition, "completions_open")
		}
		if len(heardOf(list)) == 0 {
			return status.Error(codes.FailedPrecondition, "plan_not_confirmed")
		}
		b := notify.NewBatch(p.UserID, now)
		if err := tellParents(ctx, tx, b, now, p.UserID, planID, student, e.ID, e.Number, 0); err != nil {
			return err
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		if err := progressChanged(ctx, tx, now, student, e.ID); err != nil {
			return err
		}
		out.Progress, err = progressOf(ctx, tx, now, student, e)
		return err
	})
	if err != nil {
		return nil, s.done("telling the parents", err)
	}
	return out, nil
}

// toldOf is who was told of the completions of a plan's epoch.
type toldOf struct{ student, parents bool }

// lockPlan locks the plan of a student and reads who was told; a plan she does not have yet is made.
func (s *Service) lockPlan(ctx context.Context, tx pgx.Tx, now time.Time, student, epoch string) (id string, told toldOf, err error) {
	read := func() error {
		return tx.QueryRow(ctx, `SELECT plan_id::text, completions_notified_at IS NOT NULL, parents_notified_at IS NOT NULL
			FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid FOR UPDATE`, student, epoch).Scan(&id, &told.student, &told.parents)
	}
	if err = read(); errors.Is(err, pgx.ErrNoRows) {
		if _, err = s.planFor(ctx, tx, now, student, epoch); err == nil {
			err = read()
		}
	}
	return id, told, err
}
