// Package offerings serves the offering RPCs of schulkern.epochs.v1.CatalogService (slice 2A.4;
// REQ-CUST-ACAD-007, REQ-CUST-ACAD-012; UJ-14.S15, E5, E7; DATA-MODEL §4): a module offered for an
// epoch at a weekday and its one or two consecutive time windows (or without a fixed time), in a room,
// with a minimum and a maximum of places (slice 2A.5). A
// teacher offers any module of the catalog with herself as its teacher and changes and releases the
// offerings she teaches; the school admin all (PROFILES §3, "Epochs: catalog and offerings"). A draft
// exists only for its teachers, the office and the school admin (NOT_FOUND for everyone else). Saving
// a draft, changing it and releasing an offering tell nobody (PROFILES §3, "live only"): each writes
// the live event OfferingChanged, to the teachers and the office for a draft, to everyone once
// released. The feature's CatalogService joins these methods with those of package catalog.
package offerings

import (
	"context"
	"errors"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EventType is the type of the live event of an offering.
const EventType = "schulkern.epochs.v1.OfferingChanged"

// MaxParticipants is the highest maximum of places.
const MaxParticipants = 999

// The stored states (module_offerings.status).
const (
	Draft     = "DRAFT"
	Released  = "RELEASED"
	Cancelled = "CANCELLED"
)

var statuses = map[string]epochsv1.OfferingStatus{
	Draft: epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT, Released: epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED,
	Cancelled: epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED,
}

// Service implements the offering RPCs of CatalogService.
type Service struct {
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, clock: c, log: log}
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// done maps an error to the answer: a status error as it is, anything else is INTERNAL (logged
// without detail).
func (s *Service) done(what string, err error) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	s.log.Error("offerings: "+what+" failed", "class", "database")
	return status.Error(codes.Internal, "internal")
}

// querier reads in a transaction or the pool.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// office: the secretary and the school admin see every offering, drafts included.
func office(p session.Principal) bool { return p.Roles&authz.Office != 0 }

// selectOfferings reads offerings as the caller ($1) sees them; a condition adds $2, ….
const selectOfferings = `
	SELECT o.offering_id::text, o.module_id::text, m.title, m.code, o.epoch_id::text, e.number,
	       coalesce(o.weekday, 0), coalesce(o.first_window, 0), coalesce(o.last_window, 0),
	       coalesce(to_char(fw.starts_at, 'HH24:MI'), ''), coalesce(to_char(lw.ends_at, 'HH24:MI'), ''),
	       coalesce(o.room_id::text, ''), coalesce(r.name, ''), coalesce(o.max_participants, 0), coalesce(o.min_participants, 0), o.status,
	       coalesce((o.workload_ws * 10)::integer, 0), o.row_version,
	       coalesce((SELECT array_agg(u.first_name || ' ' || u.last_name ORDER BY u.last_name, u.first_name)
	                 FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id
	                 WHERE t.offering_id = o.offering_id), '{}'),
	       EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $1::uuid)
	FROM module_offerings o
	JOIN modules m ON m.module_id = o.module_id
	JOIN epochs e ON e.epoch_id = o.epoch_id
	LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.position = o.first_window
	LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.position = o.last_window
	LEFT JOIN rooms r ON r.room_id = o.room_id`

// row is an offering with what decides who may see and change it.
type row struct {
	offering *epochsv1.Offering
	status   string
	teaches  bool
}

// visible: a draft only for its teachers and the office.
func (r row) visible(p session.Principal) bool {
	return r.status != Draft || r.teaches || office(p)
}

func list(ctx context.Context, db querier, p session.Principal, where string, args ...any) ([]row, error) {
	rows, err := db.Query(ctx, selectOfferings+` `+where, append([]any{p.UserID}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(cr pgx.CollectableRow) (row, error) {
		o := &epochsv1.Offering{Fields: &epochsv1.OfferingFields{}}
		f := o.Fields
		var r row
		if err := cr.Scan(&o.Id, &o.ModuleId, &o.ModuleTitle, &o.ModuleCode, &f.EpochId, &o.EpochNumber,
			&f.Weekday, &f.FirstWindow, &f.LastWindow, &o.StartsAt, &o.EndsAt, &f.RoomId, &o.RoomName,
			&f.MaxParticipants, &f.MinParticipants, &r.status, &o.WorkloadTenths, &o.RowVersion, &o.TeacherNames, &r.teaches); err != nil {
			return r, err
		}
		f.NoFixedTime = f.Weekday == 0
		o.Status = statuses[r.status]
		o.Editable = r.teaches || p.Roles.Has(authz.RoleSchoolAdmin)
		r.offering = o
		return r, nil
	})
}

// one reads an offering as the caller sees it: NOT_FOUND for none and for a draft she may not see.
func one(ctx context.Context, db querier, p session.Principal, id string) (row, error) {
	if !isUUID(id) {
		return row{}, status.Error(codes.InvalidArgument, "offering_id")
	}
	rows, err := list(ctx, db, p, `WHERE o.offering_id = $2::uuid`, id)
	if err != nil {
		return row{}, err
	}
	if len(rows) == 0 || !rows[0].visible(p) {
		return row{}, status.Error(codes.NotFound, "offering")
	}
	return rows[0], nil
}

// ListMyOfferings returns the offerings the caller teaches and the epochs of the school year.
func (s *Service) ListMyOfferings(ctx context.Context, _ *epochsv1.ListMyOfferingsRequest) (*epochsv1.ListMyOfferingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	rows, err := list(ctx, s.pool, p, `WHERE EXISTS (SELECT 1 FROM module_offering_teachers t
		WHERE t.offering_id = o.offering_id AND t.user_id = $1::uuid) ORDER BY lower(e.active_period), lower(m.title), m.code`)
	if err != nil {
		return nil, s.done("listing the own offerings", err)
	}
	out := &epochsv1.ListMyOfferingsResponse{}
	for _, r := range rows {
		out.Offerings = append(out.Offerings, r.offering)
	}
	year, ok, err := catalog.YearOf(ctx, s.pool, catalog.Day(now))
	if err != nil {
		return nil, s.done("reading the school year", err)
	}
	if ok {
		eps, err := catalog.List(ctx, s.pool, year.ID)
		if err != nil {
			return nil, s.done("listing the epochs", err)
		}
		for _, e := range eps {
			out.Epochs = append(out.Epochs, catalog.EpochProto(e, now))
		}
	}
	return out, nil
}

// GetOffering returns one offering.
func (s *Service) GetOffering(ctx context.Context, req *epochsv1.GetOfferingRequest) (*epochsv1.GetOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	r, err := one(ctx, s.pool, p, req.GetOfferingId())
	if err != nil {
		return nil, s.done("reading an offering", err)
	}
	return &epochsv1.GetOfferingResponse{Offering: r.offering}, nil
}

// fields are the checked fields of the form; weekday 0 is *Ohne feste Zeit*, room "" none, max 0 none.
type fields struct {
	epoch                string
	weekday, first, last int
	room                 string
	max, min             int
}

// check checks the fields of the form against the school's epochs, time windows and rooms.
func check(ctx context.Context, tx pgx.Tx, in *epochsv1.OfferingFields) (fields, error) {
	f := fields{epoch: in.GetEpochId(), room: in.GetRoomId(), max: int(in.GetMaxParticipants()), min: int(in.GetMinParticipants())}
	if !in.GetNoFixedTime() {
		f.weekday, f.first, f.last = int(in.GetWeekday()), int(in.GetFirstWindow()), int(in.GetLastWindow())
	}
	switch {
	case !isUUID(f.epoch):
		return f, status.Error(codes.InvalidArgument, "epoch")
	case in.GetNoFixedTime() && (in.GetWeekday() != 0 || in.GetFirstWindow() != 0 || in.GetLastWindow() != 0),
		!in.GetNoFixedTime() && (f.weekday < 1 || f.weekday > 5 || f.first < 1 || f.last < f.first || f.last > f.first+1):
		return f, status.Error(codes.InvalidArgument, "time")
	case f.room != "" && !isUUID(f.room):
		return f, status.Error(codes.InvalidArgument, "room")
	case f.max < 0 || f.max > MaxParticipants:
		return f, status.Error(codes.InvalidArgument, "max_participants")
	case f.min < 0 || f.min > MaxParticipants || (f.max > 0 && f.min > f.max):
		return f, status.Error(codes.InvalidArgument, "min_participants")
	}
	// The epoch and the room exist; every window from first to last is a module window of that day
	// (not a fixed block).
	var epoch, room, windows bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM epochs WHERE epoch_id = $1::uuid),
		       $2 = '' OR EXISTS (SELECT 1 FROM rooms WHERE room_id::text = $2),
		       $3 = 0 OR (SELECT count(*) FROM time_windows WHERE weekday = $3 AND position BETWEEN $4 AND $5 AND kind = 'MODULE') = $5 - $4 + 1`,
		f.epoch, f.room, f.weekday, f.first, f.last).Scan(&epoch, &room, &windows); err != nil {
		return f, err
	}
	switch {
	case !epoch:
		return f, status.Error(codes.InvalidArgument, "epoch")
	case !windows:
		return f, status.Error(codes.InvalidArgument, "time")
	case !room:
		return f, status.Error(codes.InvalidArgument, "room")
	}
	return f, nil
}

// orNull is the stored value of an optional number or ID: NULL for the zero value.
func orNull[T comparable](v T) any {
	var zero T
	if v == zero {
		return nil
	}
	return v
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4): the answer is stored in
// processed_commands in the change's own transaction, so a repeated request gets the first answer.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message,
	do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return status.Error(codes.InvalidArgument, "idempotency_key")
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := do(tx, now); err != nil {
			return err
		}
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
}

// changed writes the live event of an offering: a draft to its teachers and the office, a released
// or cancelled one to everyone.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, o *epochsv1.Offering) error {
	// A message of three strings always marshals.
	payload, _ := proto.Marshal(&epochsv1.OfferingChanged{OfferingId: o.Id, ModuleId: o.ModuleId, EpochId: o.Fields.EpochId})
	scopes := []string{events.ScopeSchool}
	if o.Status == epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT {
		if err := tx.QueryRow(ctx, `
			SELECT $2::text || array_agg($3::text || user_id::text ORDER BY user_id) FROM module_offering_teachers WHERE offering_id = $1::uuid`,
			o.Id, events.ScopeOffice, events.UserScope("")).Scan(&scopes); err != nil {
			return err
		}
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: o.Id, RowVersion: o.RowVersion, Payload: payload})
}

// CreateOffering creates a draft of a module with the caller as its teacher.
func (s *Service) CreateOffering(ctx context.Context, req *epochsv1.CreateOfferingRequest) (*epochsv1.CreateOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetModuleId()) {
		return nil, status.Error(codes.InvalidArgument, "module_id")
	}
	out := &epochsv1.CreateOfferingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CreateOffering", out, func(tx pgx.Tx, now time.Time) error {
		var workload *string
		err := tx.QueryRow(ctx, `SELECT workload_ws::text FROM modules WHERE module_id = $1::uuid`, req.GetModuleId()).Scan(&workload)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "module")
		}
		if err != nil {
			return err
		}
		f, err := check(ctx, tx, req.GetFields())
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `
			WITH o AS (
			    INSERT INTO module_offerings (module_id, epoch_id, weekday, first_window, last_window, room_id, workload_ws,
			                                  max_participants, min_participants, created_at, updated_at)
			    VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6::uuid, $7::numeric, $8, $11, $9, $9)
			    RETURNING offering_id)
			INSERT INTO module_offering_teachers (offering_id, user_id) SELECT offering_id, $10::uuid FROM o
			RETURNING offering_id::text`,
			req.GetModuleId(), f.epoch, orNull(f.weekday), orNull(f.first), orNull(f.last), orNull(f.room), workload,
			orNull(f.max), now, p.UserID, orNull(f.min)).Scan(&id); err != nil {
			return err
		}
		r, err := one(ctx, tx, p, id)
		if err != nil {
			return err
		}
		out.Offering = r.offering
		return changed(ctx, tx, now, r.offering)
	})
	if err != nil {
		return nil, s.done("creating an offering", err)
	}
	return out, nil
}

// lockFor reads an offering for a change by the caller: NOT_FOUND as for GetOffering,
// PERMISSION_DENIED for someone who neither teaches it nor is the school admin, FAILED_PRECONDITION
// "cancelled" for a cancelled one.
func lockFor(ctx context.Context, tx pgx.Tx, p session.Principal, id string) (row, error) {
	if !isUUID(id) {
		return row{}, status.Error(codes.InvalidArgument, "offering_id")
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM module_offerings WHERE offering_id = $1::uuid FOR UPDATE`, id); err != nil {
		return row{}, err
	}
	r, err := one(ctx, tx, p, id)
	if err != nil {
		return r, err
	}
	if !r.offering.Editable {
		return r, status.Error(codes.PermissionDenied, "not_teacher")
	}
	if r.status == Cancelled {
		return r, status.Error(codes.FailedPrecondition, "cancelled")
	}
	return r, nil
}

// UpdateOffering changes the time, room and places of an offering.
func (s *Service) UpdateOffering(ctx context.Context, req *epochsv1.UpdateOfferingRequest) (*epochsv1.UpdateOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.UpdateOfferingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "UpdateOffering", out, func(tx pgx.Tx, now time.Time) error {
		r, err := lockFor(ctx, tx, p, req.GetOfferingId())
		if err != nil {
			return err
		}
		f, err := check(ctx, tx, req.GetFields())
		if err != nil {
			return err
		}
		if r.status != Draft && f.epoch != r.offering.Fields.EpochId {
			return status.Error(codes.FailedPrecondition, "epoch_fixed")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE module_offerings SET epoch_id = $2::uuid, weekday = $3, first_window = $4, last_window = $5,
			       room_id = $6::uuid, max_participants = $7, min_participants = $9, updated_at = $8, row_version = row_version + 1
			WHERE offering_id = $1::uuid`,
			r.offering.Id, f.epoch, orNull(f.weekday), orNull(f.first), orNull(f.last), orNull(f.room), orNull(f.max), now, orNull(f.min)); err != nil {
			return err
		}
		if r, err = one(ctx, tx, p, r.offering.Id); err != nil {
			return err
		}
		out.Offering = r.offering
		return changed(ctx, tx, now, r.offering)
	})
	if err != nil {
		return nil, s.done("changing an offering", err)
	}
	return out, nil
}

// ReleaseOffering releases a draft; a released offering stays as it is.
func (s *Service) ReleaseOffering(ctx context.Context, req *epochsv1.ReleaseOfferingRequest) (*epochsv1.ReleaseOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ReleaseOfferingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ReleaseOffering", out, func(tx pgx.Tx, now time.Time) error {
		r, err := lockFor(ctx, tx, p, req.GetOfferingId())
		if err != nil {
			return err
		}
		if r.status != Draft {
			out.Offering = r.offering
			return nil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE module_offerings SET status = $2, released_at = $3, updated_at = $3, row_version = row_version + 1
			WHERE offering_id = $1::uuid`, r.offering.Id, Released, now); err != nil {
			return err
		}
		if r, err = one(ctx, tx, p, r.offering.Id); err != nil {
			return err
		}
		out.Offering = r.offering
		return changed(ctx, tx, now, r.offering)
	})
	if err != nil {
		return nil, s.done("releasing an offering", err)
	}
	return out, nil
}
