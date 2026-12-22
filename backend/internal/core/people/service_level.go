package people

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

var (
	errNotCoachee = errors.New("people: not her coachee")
	// errPreview ends the transaction of a preview: the answer is complete and nothing stays written.
	errPreview = errors.New("people: preview")
)

// LevelProto is a student's level for the wire; nil for none.
func LevelProto(l *StudentLevel) *commonv1.StudentLevel {
	if l == nil {
		return nil
	}
	out := &commonv1.StudentLevel{LevelId: l.LevelID, Name: l.Name, ByHand: l.ByHand, YearName: l.YearName,
		GradeLevelId: l.GradeLevelID, GradeLevelName: l.GradeLevelName}
	if l.ByHand {
		out.FromDay = dateProto(&l.From)
	}
	if l.Next != nil {
		out.NextDay, out.NextName, out.NextByHand = dateProto(&l.Next.From), l.Next.Name, l.Next.ByHand
	}
	return out
}

// SetStudentLevel sets a student's level by hand from a day of the school year on, or resets it (REQ-CUST-GOV-028; UJ-17.S76, S101, E54, E102).
// The school admin always; a teacher only for her own coachee and only while a feature with plans is on (without it
// the coach has no plan of her coachee to do it in). Everyone concerned is told in the same transaction, the family's
// live streams get their new grid scopes, and the open plan views draw the new grid.
func (s *Service) SetStudentLevel(ctx context.Context, req *corev1.SetStudentLevelRequest) (*corev1.SetStudentLevelResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(subject(p), authz.ActionStudentLevel) {
		return nil, status.Error(codes.PermissionDenied, "not allowed")
	}
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		if !s.hooks.Plans() {
			return nil, status.Error(codes.PermissionDenied, "only the school admin")
		}
	}
	var from time.Time
	if req.GetFromDay() != nil {
		var ok bool
		if from, ok = localDate(req.GetFromDay()); !ok {
			return nil, status.Error(codes.InvalidArgument, "from_day")
		}
	}
	var set LevelSet
	out := &corev1.SetStudentLevelResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetStudentLevel", out, func(tx pgx.Tx, now time.Time) error {
		if !p.Roles.Has(authz.RoleSchoolAdmin) {
			own, err := LockCoachOf(ctx, tx, s.today(), req.GetStudentId(), p.UserID)
			if err != nil {
				return err
			}
			if !own {
				return errNotCoachee
			}
		}
		own, err := s.hooks.ownGridEnrolments(ctx, tx, now, req.GetStudentId())
		if err != nil {
			return err
		}
		batch := notify.NewBatch(p.UserID, now)
		r, err := SetStudentLevel(ctx, tx, now, s.today(), from, actorOf(p), req.GetStudentId(), req.GetLevelId(), batch)
		if err != nil {
			return err
		}
		after, err := s.hooks.ownGridEnrolments(ctx, tx, now, req.GetStudentId())
		if err != nil {
			return err
		}
		for _, id := range own {
			if !slices.Contains(after, id) {
				out.OldGridEnrolments++
			}
		}
		if req.GetPreview() {
			return errPreview
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		if err := s.studentChanged(ctx, tx, now, req.GetStudentId()); err != nil {
			return err
		}
		if err := s.hooks.levelChanged(ctx, tx, now, req.GetStudentId(), r.Facts); err != nil {
			return err
		}
		set = r
		out.Level = LevelProto(&r.Level)
		return nil
	})
	if errors.Is(err, errPreview) {
		return out, nil
	}
	if errors.Is(err, errNotCoachee) {
		return nil, status.Error(codes.PermissionDenied, "not her coachee")
	}
	if err != nil {
		return nil, s.commandError(err, "setting a student's level")
	}
	s.facts(set.Facts...)
	s.wake()
	return out, nil
}
