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

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The RPCs of slice 2D.19: a coach's deputy (UJ-17.S81, E59, E60, E61; REQ-CUST-GOV-030).

func deputyProto(d Deputy) *corev1.CoachDeputy {
	return &corev1.CoachDeputy{Id: d.ID, UserId: d.UserID, Name: d.Name, FirstDay: dateProto(&d.First), LastDay: dateProto(&d.Last), Selected: d.Selected,
		StudentIds: d.Students, TellFamilies: d.Tell, ToldStudentIds: d.Told}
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
	if n := len(req.GetStudentIds()); n > maxDeputyStudents || !all(req.GetStudentIds(), isUUID) {
		return nil, status.Error(codes.InvalidArgument, "student_ids")
	}
	var change DeputyChange
	out := &corev1.SetCoachDeputyResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetCoachDeputy", out, func(tx pgx.Tx, now time.Time) error {
		if err := mayDeputize(ctx, tx, p, req.GetCoachUserId(), req.GetDeputyId()); err != nil {
			return err
		}
		batch := notify.NewBatch(p.UserID, now)
		c, err := SetCoachDeputy(ctx, tx, now, s.today(), actorOf(p), DeputyInput{ID: req.GetDeputyId(), CoachUserID: req.GetCoachUserId(),
			DeputyUserID: req.GetDeputyUserId(), First: first, Last: last,
			Selected: len(req.GetStudentIds()) > 0, Students: req.GetStudentIds(), Tell: req.GetTellFamilies()}, batch)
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
		if err := mayDeputize(ctx, tx, p, "", req.GetDeputyId()); err != nil {
			return err
		}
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

// maxDeputyStudents is how many single coachees an appointment names at most.
const maxDeputyStudents = 200

// mayDeputize lets the office appoint a deputy for every coach and a teacher for herself alone (issue #519): PERMISSION_DENIED "coach" for another
// coach's, also through the ID of an appointment. An unknown ID is left to the command (NOT_FOUND) for the office only.
func mayDeputize(ctx context.Context, tx pgx.Tx, p session.Principal, coach, id string) error {
	if p.Roles&authz.Office != 0 {
		return nil
	}
	if id != "" {
		coach = ""
		if isUUID(id) {
			if err := tx.QueryRow(ctx, `SELECT coach_user_id::text FROM coach_deputies WHERE deputy_id = $1::uuid`, id).Scan(&coach); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
	}
	if coach != p.UserID {
		return status.Error(codes.PermissionDenied, "coach")
	}
	return nil
}

// GetOwnDeputies returns what a coach needs to enter her own deputy. See the contract in people.proto.
func (s *Service) GetOwnDeputies(ctx context.Context, _ *corev1.GetOwnDeputiesRequest) (*corev1.GetOwnDeputiesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !p.Roles.Has(authz.RoleTeacher) {
		return nil, status.Error(codes.PermissionDenied, "coach")
	}
	out := &corev1.GetOwnDeputiesResponse{}
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		list, err := ReadDeputies(ctx, tx, s.today())
		if err != nil {
			return err
		}
		for _, d := range list {
			if d.CoachUserID == p.UserID {
				out.Deputies = append(out.Deputies, deputyProto(d))
			}
		}
		if out.Teachers, err = deputyChoices(ctx, tx, `
			SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE roles_at(user_id, roles, $3) & $1 <> 0 AND status <> 'LOCKED' AND user_id <> $2::uuid
			ORDER BY last_name, first_name, user_id`, int32(authz.RoleTeacher), p.UserID, s.clock.Now()); err != nil {
			return err
		}
		mine, err := OwnCoachees(ctx, tx, s.today(), p.UserID)
		if err != nil {
			return err
		}
		out.Coachees, err = deputyChoices(ctx, tx, `
			SELECT student_id::text, first_name || ' ' || last_name FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY last_name, first_name, student_id`, mine)
		return err
	}); err != nil {
		return nil, s.commandError(err, "reading the own deputies")
	}
	return out, nil
}

func deputyChoices(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]*corev1.DeputyChoice, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.DeputyChoice, error) {
		c := &corev1.DeputyChoice{}
		return c, r.Scan(&c.Id, &c.Name)
	})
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
	if _, refused := status.FromError(err); refused {
		return err // mayDeputize
	}
	return s.commandError(err, what)
}
