package contacts

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EventChanged is the type of the live event of a changed list.
var EventChanged = string((&corev1.EmergencyContactsChanged{}).ProtoReflect().Descriptor().FullName())

// Service implements EmergencyContactService.
type Service struct {
	corev1.UnimplementedEmergencyContactServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	duty  *duty.Hooks
}

// NewService returns the service. hooks may be nil.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, hooks *duty.Hooks) *Service {
	return &Service{pool: pool, clock: c, log: log, duty: hooks}
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

var errDenied = status.Error(codes.PermissionDenied, "student")

// rights are what a person may do with a student's list: a guardian with custody keeps it; the student herself, her class teacher, her
// coach, their substitute and the office read it.
func (s *Service) rights(ctx context.Context, db people.Querier, now time.Time, p session.Principal, studentID string) (read, edit bool, err error) {
	day := duty.DayOf(now)
	custodians, err := people.CustodiansOf(ctx, db, day, studentID)
	if err != nil {
		return false, false, err
	}
	// A teacher in her view as staff reads her own child's list like any other of her class.
	if p.Roles.Has(authz.RoleGuardian) && slices.ContainsFunc(custodians, func(c people.Custodian) bool { return c.UserID == p.UserID }) {
		return true, true, nil
	}
	var own, exists bool
	if err := db.QueryRow(ctx, `SELECT count(*) > 0, coalesce(bool_or(user_id = $2::uuid), false) FROM students WHERE student_id = $1::uuid`, studentID, p.UserID).Scan(&exists, &own); err != nil {
		return false, false, err
	}
	if !exists || own || p.Roles&authz.Office != 0 {
		return exists, false, nil
	}
	if p.Roles.Has(authz.RoleTeacher) {
		r, err := people.ResponsibleFor(ctx, db, day, day, studentID)
		if err != nil || r.Is(p.UserID) {
			return err == nil, false, err
		}
	}
	whom, err := s.duty.StandsInFor(ctx, db, now, p.UserID)
	return slices.Contains(whom, studentID), false, err
}

// done maps an error to the answer.
func (s *Service) done(what string, err error) error {
	var invalid InvalidError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &invalid):
		return status.Error(codes.InvalidArgument, invalid.Field)
	case errors.Is(err, ErrStale):
		return status.Error(codes.Aborted, "stale")
	case errors.Is(err, ErrUnknown):
		return status.Error(codes.NotFound, "contact")
	case errors.Is(err, ErrGuardian):
		return status.Error(codes.FailedPrecondition, "guardian")
	case errors.Is(err, ErrLast):
		return status.Error(codes.FailedPrecondition, "last")
	case errors.Is(err, ErrFirst):
		return status.Error(codes.FailedPrecondition, "first")
	case errors.Is(err, ErrFull):
		return status.Error(codes.FailedPrecondition, "full")
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "contacts", what, err)
}

// ListEmergencyContacts reads the list of a student.
func (s *Service) ListEmergencyContacts(ctx context.Context, req *corev1.ListEmergencyContactsRequest) (*corev1.ListEmergencyContactsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	p = p.InView(req.GetView())
	now := s.clock.Now()
	out := &corev1.ListEmergencyContactsResponse{}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		read, edit, err := s.rights(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if !read {
			return errDenied
		}
		l, err := Of(ctx, tx, duty.DayOf(now), req.GetStudentId())
		out.List, out.CanEdit = l.Proto(), edit
		if err != nil || !edit {
			return err
		}
		roles, err := Roles(ctx, tx, duty.DayOf(now))
		for _, r := range roles {
			out.Roles = append(out.Roles, &corev1.ContactRoleOption{Id: r.ID, Name: r.Name})
		}
		return err
	})
	if err != nil {
		return nil, s.done("reading the list", err)
	}
	return out, nil
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4) for a guardian with custody and tells the open pages.
func (s *Service) command(ctx context.Context, key, method, studentID string,
	do func(tx pgx.Tx, now, day time.Time, userID string) (List, error)) (*corev1.EmergencyContacts, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if !isUUID(studentID) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	if !isUUID(key) {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	day := duty.DayOf(now)
	var list *corev1.EmergencyContacts
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		_, edit, err := s.rights(ctx, tx, now, p, studentID)
		if err != nil {
			return err
		}
		if !edit {
			return errDenied
		}
		var owner, stored string
		err = tx.QueryRow(ctx, `SELECT user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).Scan(&owner, &stored)
		if err == nil {
			// Done before: the answer is the list as it is now, nothing of it was kept with the key.
			if owner != p.UserID || stored != method {
				return status.Error(codes.InvalidArgument, "idempotency_key")
			}
			l, err := Of(ctx, tx, day, studentID)
			list = l.Proto()
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		l, err := do(tx, now, day, p.UserID)
		if err != nil {
			return err
		}
		if err := people.AskAgain(ctx, tx); err != nil {
			return err
		}
		list = l.Proto()
		if err := Announce(ctx, tx, now, day, studentID, l.Version); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at) VALUES ($1::uuid, $2::uuid, $3, '', $4)`,
			key, p.UserID, method, now)
		return err
	})
	return list, s.done(method, err)
}

// Announce tells the open pages in tx that the list of a student changed: those of her circle, and the lists of the children.
func Announce(ctx context.Context, tx pgx.Tx, now, day time.Time, studentID string, version int64) error {
	who, err := people.CircleOf(ctx, tx, day, studentID)
	if err != nil {
		return err
	}
	var scopes []string
	for _, id := range who {
		scopes = append(scopes, events.UserScope(id))
	}
	payload, err := proto.Marshal(&corev1.EmergencyContactsChanged{StudentId: studentID})
	if err != nil {
		return err
	}
	if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventChanged, EntityID: studentID, RowVersion: version, Payload: payload}); err != nil {
		return err
	}
	return people.AnnounceLists(ctx, tx, now)
}

// SaveEmergencyContact adds a contact or changes one.
func (s *Service) SaveEmergencyContact(ctx context.Context, req *corev1.SaveEmergencyContactRequest) (*corev1.SaveEmergencyContactResponse, error) {
	if req.GetContactId() != "" && !isUUID(req.GetContactId()) {
		return nil, status.Error(codes.InvalidArgument, "contact_id")
	}
	if req.GetRoleId() != "" && !isUUID(req.GetRoleId()) {
		return nil, status.Error(codes.InvalidArgument, "role_id")
	}
	var kinds []string
	for _, k := range req.GetPhoneKinds() {
		kinds = append(kinds, strings.TrimPrefix(k.String(), "PHONE_KIND_"))
	}
	list, err := s.command(ctx, req.GetIdempotencyKey(), "SaveEmergencyContact", req.GetStudentId(), func(tx pgx.Tx, now, day time.Time, userID string) (List, error) {
		return Save(ctx, tx, now, day, req.GetStudentId(), userID, req.GetRowVersion(), Input{ID: req.GetContactId(), Name: req.GetName(),
			Relationship: req.GetRelationship(), Phones: req.GetPhones(), Pickup: req.GetPickup(), Place: int(req.GetPlace()),
			RoleID: req.GetRoleId(), Kinds: kinds, Email: req.GetEmail()})
	})
	if err != nil {
		return nil, err
	}
	return &corev1.SaveEmergencyContactResponse{List: list, SavedAt: timestamppb.New(s.clock.Now())}, nil
}

// MoveEmergencyContact moves a contact one place up.
func (s *Service) MoveEmergencyContact(ctx context.Context, req *corev1.MoveEmergencyContactRequest) (*corev1.MoveEmergencyContactResponse, error) {
	if !isUUID(req.GetContactId()) {
		return nil, status.Error(codes.InvalidArgument, "contact_id")
	}
	list, err := s.command(ctx, req.GetIdempotencyKey(), "MoveEmergencyContact", req.GetStudentId(), func(tx pgx.Tx, now, day time.Time, userID string) (List, error) {
		return MoveUp(ctx, tx, now, day, req.GetStudentId(), userID, req.GetRowVersion(), req.GetContactId())
	})
	if err != nil {
		return nil, err
	}
	return &corev1.MoveEmergencyContactResponse{List: list}, nil
}

// RemoveEmergencyContact takes a contact off the list.
func (s *Service) RemoveEmergencyContact(ctx context.Context, req *corev1.RemoveEmergencyContactRequest) (*corev1.RemoveEmergencyContactResponse, error) {
	if !isUUID(req.GetContactId()) {
		return nil, status.Error(codes.InvalidArgument, "contact_id")
	}
	list, err := s.command(ctx, req.GetIdempotencyKey(), "RemoveEmergencyContact", req.GetStudentId(), func(tx pgx.Tx, now, day time.Time, userID string) (List, error) {
		return Remove(ctx, tx, now, day, req.GetStudentId(), userID, req.GetRowVersion(), req.GetContactId())
	})
	if err != nil {
		return nil, err
	}
	return &corev1.RemoveEmergencyContactResponse{List: list}, nil
}
