package people

import (
	"context"
	"slices"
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
		return nil, s.internal("the class list", err)
	}
	recent, err := RecentCoachChanges(ctx, s.pool, RecentCoachChangesShown)
	if err != nil {
		return nil, s.internal("the coach changes", err)
	}
	sites, err := Sites(ctx, s.pool)
	if err != nil {
		return nil, s.internal("the sites", err)
	}
	deputies, err := ReadDeputies(ctx, s.pool, s.today())
	if err != nil {
		return nil, s.internal("the deputies", err)
	}
	rule, err := ReadCoachSettings(ctx, s.pool, false)
	if err != nil {
		return nil, s.internal("who can be a coach", err)
	}
	out := &corev1.GetCoachingResponse{Students: int32(len(c.Coachees)), CoachRoleRequired: rule.RoleRequired, CoachSettingsVersion: rule.Version}
	for _, x := range c.Classes {
		out.Classes = append(out.Classes, &corev1.ClassSummary{Id: x.ID, Name: x.Name, ClassTeacherName: x.ClassTeacherName,
			Grades: x.Grades, Students: int32(x.Students), SiteId: x.SiteID, Levels: x.Levels})
	}
	for _, x := range c.Coaches {
		summary := &corev1.CoachSummary{UserId: x.UserID, Name: x.Name, ClassTeacherOf: x.ClassTeacherOf,
			Coachees: int32(x.Coachees), CanDeputize: x.CanDeputize, MayCoach: x.MayCoach}
		for _, d := range deputies {
			if d.CoachUserID == x.UserID {
				summary.Deputies = append(summary.Deputies, deputyProto(d))
			}
		}
		out.Coaches = append(out.Coaches, summary)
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
		var m Move
		if req.GetUndoable() {
			if len(req.GetStudentIds()) != 1 {
				return invalid("students")
			}
			var undo Undoable
			var err error
			if m, undo, err = MoveCoach(ctx, tx, now, s.today(), actorOf(p), req.GetStudentIds()[0], req.GetCoachUserId(), req.GetMessage()); err != nil {
				return err
			}
			out.MoveId, out.UndoUntil = undo.ID, timestamppb.New(undo.Until)
		} else {
			batch := notify.NewBatch(p.UserID, now)
			var err error
			if m, err = MoveCoachees(ctx, tx, now, s.today(), actorOf(p), req.GetStudentIds(), req.GetCoachUserId(), req.GetMessage(), batch); err != nil {
				return err
			}
			if err := batch.Close(ctx, tx); err != nil {
				return err
			}
		}
		if err := s.coachesFollow(ctx, tx, now, actorOf(p), m); err != nil {
			return err
		}
		if err := s.hooks.PeopleChanged(ctx, tx, now, m.Moved...); err != nil {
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
		s.facts(s.withDeputies(ctx, move.Coaches)...)
		s.wake()
	}
	return out, nil
}

// coachesFollow lets the open pages and the plans of the moved students follow their new coach (a feature that keeps them). While a change is open only
// the pages follow, so its undo restores everything.
func (s *Service) coachesFollow(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, m Move) error {
	for _, id := range m.Moved {
		if err := s.studentChanged(ctx, tx, now, id); err != nil {
			return err
		}
	}
	left := map[string][]string{}
	for _, id := range m.Moved {
		left[id] = nonEmpty(append([]string{m.From[id], m.To[id]}, m.Left[id]...)...)
	}
	if m.Open {
		return s.hooks.coachesShown(ctx, tx, now, left)
	}
	return s.hooks.coachesLeft(ctx, tx, now, actor, left)
}

// UndoCoachMove restores the coach a student had before a change of the last minute. See the contract in people.proto.
func (s *Service) UndoCoachMove(ctx context.Context, req *corev1.UndoCoachMoveRequest) (*corev1.UndoCoachMoveResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var move Move
	out := &corev1.UndoCoachMoveResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "UndoCoachMove", out, func(tx pgx.Tx, now time.Time) error {
		m, err := UndoMoveCoach(ctx, tx, now, s.today(), actorOf(p), req.GetStudentId(), req.GetMoveId(), req.GetCoachUserId())
		if err != nil {
			return err
		}
		move, out.Pending = m, m.Open
		if err := s.coachesFollow(ctx, tx, now, actorOf(p), m); err != nil {
			return err
		}
		return s.hooks.PeopleChanged(ctx, tx, now, m.Moved...)
	})
	if err != nil {
		return nil, s.commandError(err, "undoing a change of a coach")
	}
	if len(move.Moved) > 0 {
		s.facts(s.withDeputies(ctx, move.Coaches)...)
	}
	return out, nil
}

// SaveCoachSettings sets who can be a coach. See the contract in people.proto.
func (s *Service) SaveCoachSettings(ctx context.Context, req *corev1.SaveCoachSettingsRequest) (*corev1.SaveCoachSettingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	if err := s.stepUp(ctx, p); err != nil {
		return nil, err
	}
	out := &corev1.SaveCoachSettingsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveCoachSettings", out, func(tx pgx.Tx, now time.Time) error {
		if err := SaveCoachSettings(ctx, tx, now, s.today(), actorOf(p), req.GetRoleRequired(), req.GetExpectedVersion()); err != nil {
			return err
		}
		return changed(ctx, tx, now, p.UserID)
	})
	if err != nil {
		return nil, s.commandError(err, "saving who can be a coach")
	}
	return out, nil
}

// SetCoachRole gives a teacher the role coach or takes it away. See the contract in people.proto.
func (s *Service) SetCoachRole(ctx context.Context, req *corev1.SetCoachRoleRequest) (*corev1.SetCoachRoleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	out := &corev1.SetCoachRoleResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetCoachRole", out, func(tx pgx.Tx, now time.Time) error {
		if err := SetCoachRole(ctx, tx, now, actorOf(p), req.GetId(), req.GetCoach()); err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetId())
	})
	if err != nil {
		return nil, s.commandError(err, "changing the role coach")
	}
	return out, nil
}

// SaveClass creates or changes a class in the settings (slice 1D.17). The old and the new class teacher
// are told, and the students without an own coach assignment get the coach change; the open pages and
// the live streams of the two teachers follow.
func (s *Service) SaveClass(ctx context.Context, req *corev1.SaveClassRequest) (*corev1.SaveClassResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var opened *ClassFields
	if o := req.GetOpened(); o != nil {
		f := classFields(o)
		opened = &f
	}
	var saved ClassSaved
	out := &corev1.SaveClassResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveClass", out, func(tx pgx.Tx, now time.Time) error {
		out.SavedAt = timestamppb.New(now)
		batch := notify.NewBatch(p.UserID, now)
		r, err := SaveClass(ctx, tx, now, s.today(), actorOf(p), ClassSave{ID: req.GetClassId(), ClassFields: classFields(req),
			ConfirmNoCoach: req.GetConfirmNoCoach(), Opened: opened}, batch)
		if err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		if err := changed(ctx, tx, now, r.ID); err != nil {
			return err
		}
		for _, id := range r.Moved {
			if err := s.studentChanged(ctx, tx, now, id); err != nil {
				return err
			}
		}
		left := map[string][]string{}
		for _, id := range r.Moved {
			left[id] = nonEmpty(append(slices.Clone(r.Coaches), r.Left[id]...)...)
		}
		if err := s.hooks.coachesLeft(ctx, tx, now, actorOf(p), left); err != nil {
			return err
		}
		if err := s.hooks.PeopleChanged(ctx, tx, now, r.Moved...); err != nil {
			return err
		}
		active, _, _, err := Classes(ctx, tx, s.today())
		if err != nil {
			return err
		}
		for _, c := range active {
			if c.ID == r.ID {
				out.Class = schoolClass(c)
			}
		}
		saved = r
		return nil
	})
	if err != nil {
		return nil, s.commandError(err, "saving a class")
	}
	s.facts(s.withDeputies(ctx, saved.Facts)...)
	s.wake()
	return out, nil
}

// ArchiveClass archives a class without students; the lists and forms drop it live.
func (s *Service) ArchiveClass(ctx context.Context, req *corev1.ArchiveClassRequest) (*corev1.ArchiveClassResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ArchiveClassResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ArchiveClass", out, func(tx pgx.Tx, now time.Time) error {
		if err := ArchiveClass(ctx, tx, now, s.today(), actorOf(p), req.GetClassId()); err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetClassId())
	})
	if err != nil {
		return nil, s.commandError(err, "archiving a class")
	}
	return out, nil
}

// RestoreClass brings an archived class back.
func (s *Service) RestoreClass(ctx context.Context, req *corev1.RestoreClassRequest) (*corev1.RestoreClassResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.RestoreClassResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RestoreClass", out, func(tx pgx.Tx, now time.Time) error {
		if err := RestoreClass(ctx, tx, now, actorOf(p), req.GetClassId()); err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetClassId())
	})
	if err != nil {
		return nil, s.commandError(err, "restoring a class")
	}
	return out, nil
}
