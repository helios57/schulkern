// Package plans serves schulkern.epochs.v1.PlanService (slice 2B.1; REQ-CUST-ACAD-008; UJ-15.S1, S3,
// S4, S24, UJ-14.S11, E22; DATA-MODEL §4): the week planner of a student. GetWeekGrid lists the time
// windows and every released offering of an epoch, GetPlan the student's enrolments with the band and the
// total in WS, Enrol picks an offering (swapping the choice it replaces) and Withdraw removes an enrolment
// inside the enrolment window. A student plans her own epoch; a draft or cancelled offering does not exist
// for her (NOT_FOUND). The warnings of an enrolment, places and the draw, the trial and submitting join
// with their slices: until then a pick outside the window or into a window another enrolment holds is
// FAILED_PRECONDITION.
package plans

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
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The stored states of an enrolment (enrolments.status).
const (
	Pending   = "PENDING"
	Requested = "REQUESTED"
	Confirmed = "CONFIRMED"
	Cancelled = "CANCELLED"
)

var enrolmentStatuses = map[string]epochsv1.EnrolmentStatus{
	Pending: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING, Requested: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED,
	Confirmed: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, "WAITLISTED": epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED,
	"REJECTED": epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REJECTED, Cancelled: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CANCELLED,
}

var planStates = map[string]epochsv1.PlanState{
	"DRAFT": epochsv1.PlanState_PLAN_STATE_DRAFT, "SUBMITTED": epochsv1.PlanState_PLAN_STATE_SUBMITTED,
	"CONFIRMED": epochsv1.PlanState_PLAN_STATE_CONFIRMED,
}

// Service implements PlanService.
type Service struct {
	epochsv1.UnimplementedPlanServiceServer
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

// done maps an error to the answer: a status error as it is, anything else is INTERNAL (logged without
// detail).
func (s *Service) done(what string, err error) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	s.log.Error("plans: "+what+" failed", "class", "database")
	return status.Error(codes.Internal, "internal")
}

// studentOf is the student whose plan the call is about: the caller's own record. A guardian, who
// acts for a child without a login, and the staff on behalf follow with their slices.
func studentOf(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, p session.Principal, requested string) (string, error) {
	if requested != "" && !isUUID(requested) {
		return "", status.Error(codes.InvalidArgument, "student_id")
	}
	var id string
	err := db.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && requested != "" && requested != id) {
		return "", status.Error(codes.PermissionDenied, "student")
	}
	return id, err
}

// epochOf is the epoch of the plan: the one named, else the first whose enrolment window has not
// ended, else the last of the school year.
func epochOf(ctx context.Context, db catalog.DB, now time.Time, id string) (catalog.Epoch, error) {
	if id != "" && !isUUID(id) {
		return catalog.Epoch{}, status.Error(codes.InvalidArgument, "epoch_id")
	}
	year, ok, err := catalog.YearOf(ctx, db, catalog.Day(now))
	if err != nil {
		return catalog.Epoch{}, err
	}
	if !ok {
		return catalog.Epoch{}, status.Error(codes.NotFound, "epoch")
	}
	list, err := catalog.List(ctx, db, year.ID)
	if err != nil {
		return catalog.Epoch{}, err
	}
	if len(list) == 0 {
		return catalog.Epoch{}, status.Error(codes.NotFound, "epoch")
	}
	for _, e := range list {
		if id != "" && e.ID == id {
			return e, nil
		}
	}
	if id != "" {
		return catalog.Epoch{}, status.Error(codes.NotFound, "epoch")
	}
	for _, e := range list {
		if _, closes := e.Window(); closes.After(now) {
			return e, nil
		}
	}
	return list[len(list)-1], nil
}

// GetWeekGrid returns the time windows and the released offerings of an epoch.
func (s *Service) GetWeekGrid(ctx context.Context, req *epochsv1.GetWeekGridRequest) (*epochsv1.GetWeekGridResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := studentOf(ctx, s.pool, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	now := s.clock.Now()
	e, err := epochOf(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	out := &epochsv1.GetWeekGridResponse{StudentId: student, Epoch: catalog.EpochProto(e, now)}
	rows, err := s.pool.Query(ctx, `
		SELECT weekday, position, to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI'), kind = 'FIXED', coalesce(label, '')
		FROM time_windows ORDER BY weekday, position`)
	if err != nil {
		return nil, s.done("listing the windows", err)
	}
	if out.Windows, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.GridWindow, error) {
		var w epochsv1.GridWindow
		return &w, r.Scan(&w.Weekday, &w.Position, &w.StartsAt, &w.EndsAt, &w.Fixed, &w.Label)
	}); err != nil {
		return nil, s.done("listing the windows", err)
	}
	if out.Offerings, err = releasedOfferings(ctx, s.pool, e.ID); err != nil {
		return nil, s.done("listing the offerings", err)
	}
	return out, nil
}

// releasedOfferings lists the released offerings of an epoch by weekday and window with their teachers,
// subject and colour and the confirmed and requested students (the offerings every student may see).
func releasedOfferings(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, epochID string) ([]*epochsv1.Offering, error) {
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, o.module_id::text, m.title, m.code, e.number,
		       coalesce(o.weekday, 0), coalesce(o.first_window, 0), coalesce(o.last_window, 0),
		       coalesce(to_char(o.starts_at, 'HH24:MI'), to_char(fw.starts_at, 'HH24:MI'), ''),
		       coalesce(to_char(o.ends_at, 'HH24:MI'), to_char(lw.ends_at, 'HH24:MI'), ''),
		       coalesce(to_char(o.starts_at, 'HH24:MI'), ''), coalesce(to_char(o.ends_at, 'HH24:MI'), ''),
		       coalesce(o.max_participants, 0), coalesce((o.workload_ws * 10)::integer, 0),
		       coalesce(o.group_label, ''), coalesce(o.topic, ''), coalesce(s.name, ''), coalesce(s.colour, 0), m.kind,
		       (SELECT count(*) FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'CONFIRMED')::integer,
		       (SELECT count(*) FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'REQUESTED')::integer,
		       o.row_version,
		       coalesce((SELECT array_agg(u.first_name || ' ' || u.last_name ORDER BY u.last_name, u.first_name)
		                 FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id
		                 WHERE t.offering_id = o.offering_id), '{}')
		FROM module_offerings o
		JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN subjects s ON s.subject_id = m.subject_id
		JOIN epochs e ON e.epoch_id = o.epoch_id
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.position = o.last_window
		WHERE o.epoch_id = $1::uuid AND o.status = 'RELEASED'
		ORDER BY coalesce(o.weekday, 9), coalesce(o.first_window, 0), m.title, coalesce(o.group_label, ''), o.offering_id`, epochID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.Offering, error) {
		o := &epochsv1.Offering{Fields: &epochsv1.OfferingFields{}, Status: epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED}
		f := o.Fields
		var kind string
		if err := r.Scan(&o.Id, &o.ModuleId, &o.ModuleTitle, &o.ModuleCode, &o.EpochNumber, &f.Weekday, &f.FirstWindow, &f.LastWindow,
			&o.StartsAt, &o.EndsAt, &f.OwnStart, &f.OwnEnd, &f.MaxParticipants, &o.WorkloadTenths, &f.GroupLabel, &f.Topic,
			&o.SubjectName, &o.SubjectColour, &kind, &o.Enrolled, &o.Requested, &o.RowVersion, &o.TeacherNames); err != nil {
			return nil, err
		}
		o.ModuleKind = modules.KindOf(kind)
		f.EpochId, f.WorkloadTenths, f.NoFixedTime = epochID, o.WorkloadTenths, f.Weekday == 0
		return o, nil
	})
}

// GetPlan returns the student's plan of an epoch.
func (s *Service) GetPlan(ctx context.Context, req *epochsv1.GetPlanRequest) (*epochsv1.GetPlanResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := studentOf(ctx, s.pool, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	e, err := epochOf(ctx, s.pool, s.clock.Now(), req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	plan, err := planOf(ctx, s.pool, student, e.ID)
	if err != nil {
		return nil, s.done("reading the plan", err)
	}
	return &epochsv1.GetPlanResponse{Plan: plan}, nil
}

// planOf reads the plan; without a saved one it is a draft with the band a new plan would get.
func planOf(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, studentID, epochID string) (*epochsv1.Plan, error) {
	plan := &epochsv1.Plan{StudentId: studentID, EpochId: epochID, State: epochsv1.PlanState_PLAN_STATE_DRAFT}
	var state string
	err := db.QueryRow(ctx, `
		SELECT plan_id::text, state, (target_min_ws * 10)::integer, (target_max_ws * 10)::integer
		FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, studentID, epochID).
		Scan(&plan.Id, &state, &plan.TargetMinTenths, &plan.TargetMaxTenths)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		lo, hi, err := newBand(ctx, db, studentID)
		if err != nil {
			return nil, err
		}
		plan.TargetMinTenths, plan.TargetMaxTenths = int32(lo), int32(hi)
		return plan, nil
	case err != nil:
		return nil, err
	}
	plan.State = planStates[state]
	rows, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, en.offering_id::text, en.status, en.warnings, coalesce((o.workload_ws * 10)::integer, 0)
		FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id
		WHERE en.plan_id = $1::uuid AND en.status <> 'CANCELLED'
		ORDER BY en.created_at, en.enrolment_id`, plan.Id)
	if err != nil {
		return nil, err
	}
	var tenths []int
	if plan.Enrolments, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.Enrolment, error) {
		var en epochsv1.Enrolment
		var st string
		var ws int
		if err := r.Scan(&en.Id, &en.OfferingId, &st, &en.Warnings, &ws); err != nil {
			return nil, err
		}
		en.Status = enrolmentStatuses[st]
		if st == Requested || st == Confirmed {
			tenths = append(tenths, ws)
		}
		return &en, nil
	}); err != nil {
		return nil, err
	}
	for _, t := range tenths {
		plan.TotalTenths += int32(t)
	}
	return plan, nil
}

// newBand is the band of a plan that is made now: the one of the student's latest plan, else the
// school's lowest band (DATA-MODEL §4, workload), in tenths of a WS.
func newBand(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, studentID string) (lo, hi int, err error) {
	err = db.QueryRow(ctx, `
		SELECT (target_min_ws * 10)::integer, (target_max_ws * 10)::integer FROM epoch_plans
		WHERE student_id = $1::uuid ORDER BY created_at DESC, plan_id DESC LIMIT 1`, studentID).Scan(&lo, &hi)
	if errors.Is(err, pgx.ErrNoRows) {
		err = db.QueryRow(ctx, `SELECT (workload_bands[1] * 10)::integer, (workload_bands[2] * 10)::integer FROM school_settings LIMIT 1`).
			Scan(&lo, &hi)
	}
	return lo, hi, err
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

// held is an enrolment of the plan as far as the windows are concerned.
type held struct {
	id                  string
	weekday, first, end int
}

func (h held) overlaps(weekday, first, last int) bool {
	return h.weekday != 0 && h.weekday == weekday && h.first <= last && first <= h.end
}

// openWindow checks that now lies inside the enrolment window of the epoch.
func openWindow(e catalog.Epoch, now time.Time) error {
	opens, closes := e.Window()
	switch {
	case now.Before(opens):
		return status.Error(codes.FailedPrecondition, "window_not_open")
	case !now.Before(closes):
		return status.Error(codes.FailedPrecondition, "window_closed")
	}
	return nil
}

// Enrol picks an offering for the student.
func (s *Service) Enrol(ctx context.Context, req *epochsv1.EnrolRequest) (*epochsv1.EnrolResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	if req.GetReplaceEnrolmentId() != "" && !isUUID(req.GetReplaceEnrolmentId()) {
		return nil, status.Error(codes.InvalidArgument, "replace_enrolment_id")
	}
	out := &epochsv1.EnrolResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "Enrol", out, func(tx pgx.Tx, now time.Time) error {
		student, err := studentOf(ctx, tx, p, req.GetStudentId())
		if err != nil {
			return err
		}
		// An offering the student may not see does not exist for her: a draft, a cancelled one.
		var epochID string
		var weekday, first, last, max int
		err = tx.QueryRow(ctx, `
			SELECT epoch_id::text, coalesce(weekday, 0), coalesce(first_window, 0), coalesce(last_window, 0), coalesce(max_participants, 0)
			FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'`, req.GetOfferingId()).
			Scan(&epochID, &weekday, &first, &last, &max)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "offering")
		}
		if err != nil {
			return err
		}
		e, err := epochOf(ctx, tx, now, epochID)
		if err != nil {
			return err
		}
		if err := openWindow(e, now); err != nil {
			return err
		}
		lo, hi, err := newBand(ctx, tx, student)
		if err != nil {
			return err
		}
		var planID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3::numeric / 10, $4::numeric / 10, $5, $5)
			ON CONFLICT (student_id, epoch_id) DO UPDATE SET updated_at = EXCLUDED.updated_at, row_version = epoch_plans.row_version + 1
			RETURNING plan_id::text`, student, epochID, lo, hi, now).Scan(&planID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT en.enrolment_id::text, en.offering_id::text, coalesce(o.weekday, 0), coalesce(o.first_window, 0), coalesce(o.last_window, 0)
			FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id
			WHERE en.plan_id = $1::uuid AND en.status <> 'CANCELLED' FOR UPDATE OF en`, planID)
		if err != nil {
			return err
		}
		type mine struct {
			held
			offeringID string
		}
		active, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m mine, err error) {
			err = r.Scan(&m.id, &m.offeringID, &m.weekday, &m.first, &m.end)
			return m, err
		})
		if err != nil {
			return err
		}
		remove := map[string]bool{}
		replaced := req.GetReplaceEnrolmentId() == ""
		for _, m := range active {
			switch {
			case m.offeringID == req.GetOfferingId():
				// Picked already: the same answer again.
				out.Enrolment = &epochsv1.Enrolment{Id: m.id, OfferingId: m.offeringID}
				return nil
			case m.id == req.GetReplaceEnrolmentId():
				remove[m.id], replaced = true, true
			}
		}
		if !replaced {
			return status.Error(codes.NotFound, "enrolment")
		}
		// A choice that stood alone in a second window this offering now covers goes with it.
		for _, m := range active {
			if remove[m.id] || !m.overlaps(weekday, first, last) {
				continue
			}
			if last > first && m.first > first && m.end <= last {
				remove[m.id] = true
				continue
			}
			return status.Error(codes.FailedPrecondition, "slot_taken")
		}
		for id := range remove {
			if _, err := tx.Exec(ctx, `
				UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = 'REMOVED', updated_at = $2,
				       row_version = row_version + 1 WHERE enrolment_id = $1::uuid`, id, now); err != nil {
				return err
			}
		}
		state := Confirmed
		if max > 0 {
			state = Requested
		}
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $4)
			ON CONFLICT (plan_id, offering_id) DO UPDATE SET status = EXCLUDED.status, warnings = '{}', cancelled_at = NULL,
			       cancel_reason = NULL, updated_at = EXCLUDED.updated_at, row_version = enrolments.row_version + 1
			RETURNING enrolment_id::text`, planID, req.GetOfferingId(), state, now).Scan(&id); err != nil {
			return err
		}
		out.Enrolment = &epochsv1.Enrolment{Id: id, OfferingId: req.GetOfferingId(), Status: enrolmentStatuses[state]}
		out.Plan, err = planOf(ctx, tx, student, epochID)
		return err
	})
	if err != nil {
		return nil, s.done("enrolling", err)
	}
	return out, nil
}

// Withdraw removes an enrolment inside the enrolment window.
func (s *Service) Withdraw(ctx context.Context, req *epochsv1.WithdrawRequest) (*epochsv1.WithdrawResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetEnrolmentId()) {
		return nil, status.Error(codes.InvalidArgument, "enrolment_id")
	}
	out := &epochsv1.WithdrawResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "Withdraw", out, func(tx pgx.Tx, now time.Time) error {
		student, err := studentOf(ctx, tx, p, req.GetStudentId())
		if err != nil {
			return err
		}
		var epochID string
		err = tx.QueryRow(ctx, `
			SELECT pl.epoch_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			WHERE en.enrolment_id = $1::uuid AND pl.student_id = $2::uuid AND en.status <> 'CANCELLED' FOR UPDATE OF en`,
			req.GetEnrolmentId(), student).Scan(&epochID)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "enrolment")
		}
		if err != nil {
			return err
		}
		e, err := epochOf(ctx, tx, now, epochID)
		if err != nil {
			return err
		}
		if err := openWindow(e, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = 'REMOVED', updated_at = $2,
			       row_version = row_version + 1 WHERE enrolment_id = $1::uuid`, req.GetEnrolmentId(), now); err != nil {
			return err
		}
		out.Plan, err = planOf(ctx, tx, student, epochID)
		return err
	})
	if err != nil {
		return nil, s.done("withdrawing", err)
	}
	return out, nil
}
