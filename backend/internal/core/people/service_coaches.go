package people

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The RPCs of slice 1A.8: the class list and moving coachees (UJ-17.S17, S18, E8).

// RecentCoachChangesShown is how many coach changes the class list shows.
const RecentCoachChangesShown = 5

// GetCoaching returns the class list of today, narrowed to a site when one is given.
func (s *Service) GetCoaching(ctx context.Context, req *corev1.GetCoachingRequest) (*corev1.GetCoachingResponse, error) {
	if req.GetSiteId() != "" && !isUUID(req.GetSiteId()) {
		return nil, status.Error(codes.InvalidArgument, "site_id")
	}
	c, err := ReadCoaching(ctx, s.pool, s.today(), req.GetSiteId())
	if err != nil {
		return nil, s.internal("the class list")
	}
	recent, err := RecentCoachChanges(ctx, s.pool, RecentCoachChangesShown)
	if err != nil {
		return nil, s.internal("the coach changes")
	}
	sites, err := Sites(ctx, s.pool)
	if err != nil {
		return nil, s.internal("the sites")
	}
	out := &corev1.GetCoachingResponse{Students: int32(len(c.Coachees))}
	for _, x := range c.Classes {
		out.Classes = append(out.Classes, &corev1.ClassSummary{Id: x.ID, Name: x.Name, ClassTeacherName: x.ClassTeacherName,
			Grades: x.Grades, Students: int32(x.Students), SiteId: x.SiteID, Levels: x.Levels})
	}
	for _, x := range c.Coaches {
		out.Coaches = append(out.Coaches, &corev1.CoachSummary{UserId: x.UserID, Name: x.Name, ClassTeacherOf: x.ClassTeacherOf,
			Coachees: int32(x.Coachees)})
	}
	for _, x := range c.Coachees {
		out.Coachees = append(out.Coachees, &corev1.Coachee{StudentId: x.StudentID, FirstName: x.FirstName, LastName: x.LastName,
			Grade: int32(x.Grade), ClassName: x.ClassName, CoachUserId: x.CoachUserID})
	}
	for _, x := range recent {
		out.Recent = append(out.Recent, &corev1.CoachChange{At: timestamppb.New(x.At), StudentName: x.StudentName, Before: x.Before,
			After: x.After, ActorName: x.ActorName})
	}
	for _, x := range sites {
		out.Sites = append(out.Sites, &corev1.SiteRef{Id: x.ID, Name: x.Name})
	}
	return out, nil
}

// MoveCoachees gives students another coach. Everyone concerned is told in the same transaction;
// once it committed, the job runner mails the neutral emails and the live streams of the coaches
// revise their facts. The office's pages and the guardians' start pages follow live.
func (s *Service) MoveCoachees(ctx context.Context, req *corev1.MoveCoacheesRequest) (*corev1.MoveCoacheesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var move Move
	out := &corev1.MoveCoacheesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "MoveCoachees", out, func(tx pgx.Tx, now time.Time) error {
		batch := notify.NewBatch(p.UserID, now)
		m, err := MoveCoachees(ctx, tx, now, s.today(), actorOf(p), req.GetStudentIds(), req.GetCoachUserId(), req.GetMessage(), batch)
		if err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		for _, id := range m.Moved {
			if err := s.studentChanged(ctx, tx, now, id); err != nil {
				return err
			}
		}
		// The plans of the moved students follow their new coach (a feature that keeps them).
		if err := s.hooks.coachChanged(ctx, tx, now, m.Moved, m.Coaches); err != nil {
			return err
		}
		move = m
		out.Moved = int32(len(m.Moved))
		return nil
	})
	if err != nil {
		return nil, s.commandError(err, "moving coachees")
	}
	if len(move.Moved) > 0 {
		s.facts(move.Coaches...)
		s.wake()
	}
	return out, nil
}
