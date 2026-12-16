package people

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The RPCs of slice 2D.19: a coach's deputy (UJ-17.S81, E59, E60, E61; REQ-CUST-GOV-030).

func deputyProto(d Deputy) *corev1.CoachDeputy {
	return &corev1.CoachDeputy{Id: d.ID, UserId: d.UserID, Name: d.Name, FirstDay: dateProto(&d.First), LastDay: dateProto(&d.Last)}
}

// SetCoachDeputy appoints a deputy for a coach or changes one. See the contract in people.proto.
func (s *Service) SetCoachDeputy(ctx context.Context, req *corev1.SetCoachDeputyRequest) (*corev1.SetCoachDeputyResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	first, ok1 := localDate(req.GetFirstDay())
	last, ok2 := localDate(req.GetLastDay())
	if !ok1 || !ok2 {
		return nil, status.Error(codes.InvalidArgument, "period")
	}
	var change DeputyChange
	out := &corev1.SetCoachDeputyResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetCoachDeputy", out, func(tx pgx.Tx, now time.Time) error {
		batch := notify.NewBatch(p.UserID, now)
		c, err := SetCoachDeputy(ctx, tx, now, s.today(), actorOf(p), DeputyInput{ID: req.GetDeputyId(), CoachUserID: req.GetCoachUserId(),
			DeputyUserID: req.GetDeputyUserId(), First: first, Last: last}, batch)
		if err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		if err := deputyChanged(ctx, tx, now, c); err != nil {
			return err
		}
		change = c
		out.Deputy = deputyProto(c.Deputy)
		return nil
	})
	if err != nil {
		return nil, s.deputyError(err, "setting a coach's deputy")
	}
	s.facts(change.Users...)
	s.wake()
	return out, nil
}

// RemoveCoachDeputy removes a coach's deputy whose period has not ended. See the contract in people.proto.
func (s *Service) RemoveCoachDeputy(ctx context.Context, req *corev1.RemoveCoachDeputyRequest) (*corev1.RemoveCoachDeputyResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var change DeputyChange
	out := &corev1.RemoveCoachDeputyResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemoveCoachDeputy", out, func(tx pgx.Tx, now time.Time) error {
		batch := notify.NewBatch(p.UserID, now)
		c, err := RemoveCoachDeputy(ctx, tx, now, s.today(), actorOf(p), req.GetDeputyId(), batch)
		if err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		if err := deputyChanged(ctx, tx, now, c); err != nil {
			return err
		}
		change = c
		return nil
	})
	if err != nil {
		return nil, s.deputyError(err, "removing a coach's deputy")
	}
	s.facts(change.Users...)
	s.wake()
	return out, nil
}

// withDeputies adds to the accounts of a coach change the deputies of those coaches today (REALTIME-AND-TRANSPORT §3:
// AuthzFactsChanged for the coaches before and after and their deputies of the day). A database that cannot tell leaves
// them out: their streams keep the scopes they have.
func (s *Service) withDeputies(ctx context.Context, users []string) []string {
	ids := slices.DeleteFunc(slices.Clone(users), func(id string) bool { return !isUUID(id) })
	if len(ids) == 0 {
		return users
	}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT deputy_user_id::text FROM coach_deputies WHERE coach_user_id = ANY($1::uuid[]) AND period @> $2::date`,
		ids, s.today().Format(time.DateOnly))
	if err != nil {
		return users
	}
	deputies, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return users
	}
	return append(slices.Clone(users), deputies...)
}

// deputyChanged sends the live event of a deputy's change to the office and to the deputies and the coach concerned:
// Klassen und Coaches and the deputy's Coachees and Start load again (IDs only).
func deputyChanged(ctx context.Context, tx pgx.Tx, now time.Time, c DeputyChange) error {
	payload, err := proto.Marshal(&corev1.PeopleChanged{})
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, u := range c.Users {
		scopes = append(scopes, events.UserScope(u))
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: c.Deputy.CoachUserID, RowVersion: 1, Payload: payload})
}

// deputyError maps the errors of the deputy's RPCs: the overlap names the deputy already set, a locked teacher is a
// failed precondition, the rest as for every command.
func (s *Service) deputyError(err error, what string) error {
	var overlap *DeputyOverlapError
	switch {
	case errors.As(err, &overlap):
		if overlap.ID == "" {
			return status.Error(codes.InvalidArgument, "deputy_overlap")
		}
		// The deputy already set and her days: deputy_overlap:<id>|<name>|<first day>|<last day>.
		return status.Error(codes.InvalidArgument, "deputy_overlap:"+strings.Join([]string{overlap.ID, overlap.Name,
			overlap.First.Format(time.DateOnly), overlap.Last.Format(time.DateOnly)}, "|"))
	case errors.Is(err, ErrTeacherLocked):
		return status.Error(codes.FailedPrecondition, "teacher_locked")
	}
	return s.commandError(err, what)
}
