// Package plans serves schulkern.epochs.v1.PlanService (slice 2B.1; REQ-CUST-ACAD-008; UJ-15.S1, S3,
// S4, S24, UJ-14.S11, E22; DATA-MODEL §4): the week planner of a student. GetWeekGrid lists the time
// windows and every released offering of an epoch, GetPlan the student's enrolments with the band and the
// total in WS, Enrol picks an offering (swapping the choice it replaces) and Withdraw removes an enrolment
// inside the enrolment window. A student plans her own epoch; a draft or cancelled offering does not exist
// for her (NOT_FOUND). A pick with a warning (a rule, a clash, a closed window, a trial) is saved as
// PENDING; decisions and submitting join with their slices.
package plans

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/series"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The stored states of an enrolment (enrolments.status).
const (
	Pending   = "PENDING"
	Requested = "REQUESTED"
	Confirmed = "CONFIRMED"
	// Waitlisted: the draw left the student without a place (slice 2B.5).
	Waitlisted = "WAITLISTED"
	Cancelled  = "CANCELLED"
)

var enrolmentStatuses = map[string]epochsv1.EnrolmentStatus{
	Pending: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING, Requested: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED,
	Confirmed: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, Waitlisted: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED,
	"REJECTED": epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REJECTED, Cancelled: epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CANCELLED,
}

var planStates = map[string]epochsv1.PlanState{
	"DRAFT": epochsv1.PlanState_PLAN_STATE_DRAFT, "SUBMITTED": epochsv1.PlanState_PLAN_STATE_SUBMITTED,
	"CONFIRMED": epochsv1.PlanState_PLAN_STATE_CONFIRMED,
}

// Service implements PlanService.
type Service struct {
	epochsv1.UnimplementedPlanServiceServer
	pool  Conn
	clock clock.Clock
	log   *slog.Logger
	// factsChanged tells the live streams of these accounts that what they may see changed (AuthzFactsChanged); nil in a
	// test that has no stream.
	factsChanged func(ctx context.Context, userIDs []string)
	// overrides holds the requests to the owners of soft rules (slice 2D.4): this service registers its kinds there.
	overrides *override.Registry
	// halfDays is what the installation knows about the half-days of the students (milestone 5B); nil knows nothing.
	halfDays *halfdays.Hooks
}

// Conn is what the service needs from the database: a pool, or the transaction of a caller that runs
// the service inside it (the demo seed, whose reset is one transaction); a transaction nests as a
// savepoint.
type Conn interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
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
	return dbfail.Internal(s.log, "plans", what, err)
}

// studentFor is the student whose plan the call is about and whether the caller may change it. Without a
// requested ID it is the caller's own record. A guardian names the child: she reads the plan of every
// child whose timetable her link shows (also information only, never one for bills or pickup alone). Who of the family changes it is the rule of the student's level
// (enrolledByOf): the student herself, or a guardian with custody or academic view whose link is not information
// only, or neither (PROFILES §3, "Epoch plan: build and submit"). Staff act on a student's behalf (slice 2C.3): the student's coach, the secretary and the
// school admin; the answer says so (staff). Anyone else is PERMISSION_DENIED, as for a student who does
// not exist.
func studentFor(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, p session.Principal, requested string) (id string, canAct, staff bool, err error) {
	if requested != "" && !isUUID(requested) {
		return "", false, false, status.Error(codes.InvalidArgument, "student_id")
	}
	err = db.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", false, false, err
	}
	if err == nil && (requested == "" || requested == id) {
		by, err := enrolledByOf(ctx, db, now, id)
		return id, by == epochsv1.EnrolledBy_ENROLLED_BY_STUDENT, false, err
	}
	if requested == "" {
		return "", false, false, status.Error(codes.PermissionDenied, "student")
	}
	rel, err := people.GuardianRelations(ctx, db, catalog.Day(now), p.UserID)
	if err != nil {
		return "", false, false, err
	}
	// A plan says when and where the student is: whoever a pickup restriction names reads none, in no role (REQ-CUST-SAFE-012).
	if rel.WhereaboutsWithheld(requested) {
		return "", false, false, status.Error(codes.PermissionDenied, "student")
	}
	// In her view as staff she is no guardian, also of her own child: she acts as the coach or the office, or not at all (UJ-11.S5).
	guardian := p.Roles.Has(authz.RoleGuardian) && rel.Guardian[requested].SeesTimetable()
	if guardian {
		by, err := enrolledByOf(ctx, db, now, requested)
		if err != nil {
			return "", false, false, err
		}
		if rel.ActsFor(requested) && by == epochsv1.EnrolledBy_ENROLLED_BY_GUARDIAN {
			return requested, true, false, nil
		}
	}
	// A guardian who may only read still has the rights she has as staff.
	ok, err := actsForStudent(ctx, db, now, p, requested, false)
	if err != nil {
		return "", false, false, err
	}
	if ok {
		// Staff read the plan of every student; changing it on her behalf has its own rule.
		write, err := actsForStudent(ctx, db, now, p, requested, true)
		return requested, write, true, err
	}
	if !guardian {
		return "", false, false, status.Error(codes.PermissionDenied, "student")
	}
	return requested, false, false, nil
}

// actsForStudent tells whether staff may read the student's plan (write false) or change it on her behalf
// (write true): the secretary and the school admin read every student's plan, also of one who left (reports
// need it), and change it for a student whose enrolment is active today or starts later, never one that
// ended; a teacher does both for her coachees (PROFILES §3, "Epoch plan: build and submit").
func actsForStudent(ctx context.Context, db people.Querier, now time.Time, p session.Principal, student string, write bool) (bool, error) {
	var exists bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, student).Scan(&exists); err != nil || !exists {
		return false, err
	}
	if p.Roles&authz.Office != 0 {
		if !write {
			return true, nil
		}
		var enrolled bool
		err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND active_period && daterange($2::date, NULL))`,
			student, catalog.Day(now).Format(time.DateOnly)).Scan(&enrolled)
		return enrolled, err
	}
	if p.Roles.Has(authz.RoleTeacher) {
		return asCoach(ctx, db, now, student, p.UserID)
	}
	return false, nil
}

// studentOf is studentFor for a call that changes the plan as the student or her guardian: a plan the
// caller may only read, and staff acting for the student, are PERMISSION_DENIED (the calls that staff
// make use actorOf).
func studentOf(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, p session.Principal, requested string) (string, error) {
	id, canAct, staff, err := studentFor(ctx, db, now, p, requested)
	if err == nil && (!canAct || staff) {
		return "", status.Error(codes.PermissionDenied, "student")
	}
	return id, err
}

// actorOf is studentFor for a call that changes the plan and that staff may make on the student's behalf
// (enrol, withdraw, submit): the student, and whether staff act for her.
func actorOf(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, p session.Principal, requested string) (id string, staff bool, err error) {
	id, canAct, staff, err := studentFor(ctx, db, now, p, requested)
	if err == nil && !canAct {
		return "", false, status.Error(codes.PermissionDenied, "student")
	}
	return id, staff, err
}

// readStudent is studentFor for a call that only reads.
func readStudent(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, p session.Principal, requested string) (string, error) {
	id, _, _, err := studentFor(ctx, db, now, p, requested)
	return id, err
}

// teacherReads tells whether the caller reads the student's plan as a teacher who is not her coach: every
// teacher and the school admin, for a student enrolled today (slice 2D.9; REQ-CUST-ACAD-041; ADR-27, *Every
// teacher reads every student's school data*), never one whom a pickup restriction names for her (REQ-CUST-SAFE-012). It writes nothing:
// no audit row, no notice.
func teacherReads(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, p session.Principal, student string) (bool, error) {
	if p.Roles&(authz.RoleTeacher|authz.RoleSchoolAdmin) == 0 || !isUUID(student) {
		return false, nil
	}
	var enrolled bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date)
		AND NOT pickup_restricted($1::uuid, $3::uuid, daterange($2::date, NULL))`,
		student, catalog.Day(now).Format(time.DateOnly), p.UserID).Scan(&enrolled)
	return enrolled, err
}

// epochOf is the epoch of the plan: the one named, else the epoch being planned (catalog.Planning).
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
	if id == "" {
		e, _ := catalog.Planning(list, now)
		return e, nil
	}
	for _, e := range list {
		if e.ID == id {
			return e, nil
		}
	}
	return catalog.Epoch{}, status.Error(codes.NotFound, "epoch")
}

// epochByID is the epoch with the ID in any school year (a read, or the epoch_over check of a self module of an
// earlier year); without an ID it is the planning epoch of epochOf.
func epochByID(ctx context.Context, db catalog.DB, now time.Time, id string) (catalog.Epoch, error) {
	if id == "" {
		return epochOf(ctx, db, now, id)
	}
	if !isUUID(id) {
		return catalog.Epoch{}, status.Error(codes.InvalidArgument, "epoch_id")
	}
	e, err := catalog.Find(ctx, db, id)
	if errors.Is(err, catalog.ErrNotFound) {
		return catalog.Epoch{}, status.Error(codes.NotFound, "epoch")
	}
	return e, err
}

// GetWeekGrid returns the time windows and the released offerings of an epoch.
func (s *Service) GetWeekGrid(ctx context.Context, req *epochsv1.GetWeekGridRequest) (*epochsv1.GetWeekGridResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	student, err := readStudent(ctx, s.pool, now, p, req.GetStudentId())
	if status.Code(err) == codes.PermissionDenied {
		// Every teacher reads any student's grid, her personal offerings included (slice 2D.9; ADR-27).
		var ok bool
		if ok, err = teacherReads(ctx, s.pool, now, p, req.GetStudentId()); err == nil && !ok {
			err = status.Error(codes.PermissionDenied, "student")
		}
		student = req.GetStudentId()
	}
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	e, err := epochByID(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	out := &epochsv1.GetWeekGridResponse{StudentId: student, Epoch: catalog.EpochProto(e, now), Now: now.In(clock.Zurich).Format("15:04")}
	// The epochs of its school year, for the switcher of *Meine Woche* (the epoch was found, so there are some).
	year, err := catalog.List(ctx, s.pool, e.YearID)
	if err != nil {
		return nil, s.done("listing the epochs", err)
	}
	for _, y := range year {
		out.Epochs = append(out.Epochs, catalog.EpochProto(y, now))
	}
	coaching, err := s.coachingSeen(ctx, p, now, student, e)
	if err != nil {
		return nil, s.done("reading the coaching appointments", err)
	}
	if err = drawStudentGrid(ctx, s.pool, now, out, student, e, coaching); err != nil {
		return nil, s.done("listing the offerings", err)
	}
	return out, nil
}

// releasedOfferings lists the released offerings of an epoch by weekday and window with their teachers,
// subject and colour and the confirmed and requested students (the offerings the student sees).
func releasedOfferings(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, epochID, studentID string, today time.Time) ([]*epochsv1.Offering, error) {
	list, err := listReleased(ctx, db, epochID, `(o.personal_for_student_id IS NULL OR o.personal_for_student_id = $2::uuid)
		  AND `+sees("$2::uuid", "$1::uuid", "$3::date"), studentID, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	// The series each belongs to (slice 2D.22).
	return list, series.Fill(ctx, db, series.Viewer{Student: studentID, Today: today.Format(time.DateOnly)}, list...)
}

// listReleased lists the released offerings of an epoch ($1) that meet a condition over the offering o (its arguments are $2, …),
// each with the Art it shows.
func listReleased(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, epochID, where string, args ...any) ([]*epochsv1.Offering, error) {
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, o.module_id::text, m.title, m.code, e.number,
		       coalesce(o.weekday, 0), coalesce(o.first_window, 0), coalesce(o.last_window, 0),
		       coalesce(to_char(o.starts_at, 'HH24:MI'), to_char(fw.starts_at, 'HH24:MI'), ''),
		       coalesce(to_char(o.ends_at, 'HH24:MI'), to_char(lw.ends_at, 'HH24:MI'), ''),
		       coalesce(to_char(o.starts_at, 'HH24:MI'), ''), coalesce(to_char(o.ends_at, 'HH24:MI'), ''),
		       coalesce(o.max_participants, 0), coalesce((o.workload_ws * 10)::integer, 0),
		       coalesce(o.group_label, ''), coalesce(o.topic, ''), coalesce(s.name, ''), coalesce(s.colour, 0), `+modules.LivedKind+`,
		       (SELECT count(*) FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'CONFIRMED' AND NOT en.trial)::integer,
		       (SELECT count(*) FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'REQUESTED')::integer,
		       o.row_version,
		       coalesce((SELECT array_agg(u.first_name || ' ' || u.last_name ORDER BY u.last_name, u.first_name)
		                 FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id
		                 WHERE t.offering_id = o.offering_id), '{}'),
		       coalesce(r.name, ''), o.grid_id::text, gr.name, m.excluded_from_evaluation
		FROM module_offerings o
		JOIN time_grids gr ON gr.time_grid_id = o.grid_id
		JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN subjects s ON s.subject_id = m.subject_id
		LEFT JOIN rooms r ON r.room_id = o.room_id
		JOIN epochs e ON e.epoch_id = o.epoch_id
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
		WHERE o.epoch_id = $1::uuid AND o.status = 'RELEASED'
		  AND `+where+`
		ORDER BY coalesce(o.weekday, 9), coalesce(o.first_window, 0), m.title, coalesce(o.group_label, ''), o.offering_id`, append([]any{epochID}, args...)...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.Offering, error) {
		o := &epochsv1.Offering{Fields: &epochsv1.OfferingFields{}, Status: epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED}
		f := o.Fields
		var kind string
		if err := r.Scan(&o.Id, &o.ModuleId, &o.ModuleTitle, &o.ModuleCode, &o.EpochNumber, &f.Weekday, &f.FirstWindow, &f.LastWindow,
			&o.StartsAt, &o.EndsAt, &f.OwnStart, &f.OwnEnd, &f.MaxParticipants, &o.WorkloadTenths, &f.GroupLabel, &f.Topic,
			&o.SubjectName, &o.SubjectColour, &kind, &o.Enrolled, &o.Requested, &o.RowVersion, &o.TeacherNames, &o.RoomName, &f.GridId, &o.GridName,
			&o.ExcludedFromEvaluation); err != nil {
			return nil, err
		}
		o.ModuleKind = modules.KindOf(kind)
		f.EpochId, f.WorkloadTenths, f.NoFixedTime = epochID, o.WorkloadTenths, f.Weekday == 0
		return o, nil
	})
	if err != nil {
		return nil, err
	}
	// The Art each shows (slice 2D.11).
	return list, kinds.Fill(ctx, db, list...)
}

// GetPlan returns the student's plan of an epoch.
func (s *Service) GetPlan(ctx context.Context, req *epochsv1.GetPlanRequest) (*epochsv1.GetPlanResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	student, canAct, staff, err := studentFor(ctx, s.pool, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	e, err := epochByID(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	plan, err := planOf(ctx, s.pool, s.clock.Now(), student, e.ID)
	if err != nil {
		return nil, s.done("reading the plan", err)
	}
	if err := s.hintHalfDays(ctx, s.pool, now, p.UserID, plan, e); err != nil {
		return nil, s.done("reading the half-days", err)
	}
	coach, err := coachNameOf(ctx, s.pool, student, now)
	if err != nil {
		return nil, s.done("reading the coach", err)
	}
	out := &epochsv1.GetPlanResponse{Plan: plan, CanAct: canAct, CoachName: coach, OnBehalf: staff}
	if out.EnrolledBy, err = enrolledByOf(ctx, s.pool, now, student); err != nil {
		return nil, s.done("reading who enrols", err)
	}
	if out.CoachUserId, err = coachOf(ctx, s.pool, student, now); err != nil {
		return nil, s.done("reading the coach", err)
	}
	// The family decides a trial until the coach confirms the plan (slice 2F.8); staff's right is set with `decides` below.
	out.CanDecideTrial = canAct && !staff && plan.State != epochsv1.PlanState_PLAN_STATE_CONFIRMED
	if !e.YearPlanningFrom.IsZero() {
		out.YearPlanningFrom = catalog.DateProto(e.YearPlanningFrom)
	}
	if out.Level, err = levelIn(ctx, s.pool, now, student, e.ID); err != nil {
		return nil, s.done("reading the level", err)
	}
	if staff {
		// The grids shown to her besides her own, and for staff who act for her the choice to show another (slice 2D.13).
		current, err := inCurrentYear(ctx, s.pool, now, e)
		if err != nil {
			return nil, s.done("reading the school year", err)
		}
		out.CurrentYear = current
		if out.GridUnlocks, err = gridUnlocksOf(ctx, s.pool, now, student, e, canAct && current); err != nil {
			return nil, s.done("reading the grid unlocks", err)
		}
		if err := s.pool.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, student).
			Scan(&out.StudentName); err != nil {
			return nil, s.done("reading the student", err)
		}
		if out.Decides, err = decidesFor(ctx, s.pool, now, p, student); err != nil {
			return nil, s.done("reading the right to decide", err)
		}
		out.CanDecideTrial = out.Decides
	}
	return out, nil
}

// decidesFor tells whether the caller may accept an enrolment of the student with a warning herself: the
// school admin and the student's coach (the offering's teachers decide as well, which only the offering
// tells).
func decidesFor(ctx context.Context, db people.Querier, now time.Time, p session.Principal, student string) (bool, error) {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true, nil
	}
	return asCoach(ctx, db, now, student, p.UserID)
}

// planOf reads the plan; without a saved one it is a draft with the band a new plan would get.
func planOf(ctx context.Context, db querier, now time.Time, studentID, epochID string) (*epochsv1.Plan, error) {
	// The answer is keyed by the ID as the database writes it.
	if id, err := uuid.Parse(studentID); err == nil {
		studentID = id.String()
	}
	plans, err := plansOf(ctx, db, now, []string{studentID}, epochID)
	if err != nil {
		return nil, err
	}
	plan := plans[studentID]
	switch {
	case plan.Id == "" && plan.TargetMaxTenths == 0:
		t, err := newTarget(ctx, db, now, studentID, epochID)
		if err != nil {
			return nil, err
		}
		plan.TargetMinTenths, plan.TargetMaxTenths, plan.TargetIndividual = int32(t.lo), int32(t.hi), t.individual
	case plan.TargetIndividual:
		// A target that equals a band of her level by value is that band: the flag is stale (a plan set through the previous
		// binary, or bands changed since).
		bands, _, err := bandsOf(ctx, db, now, studentID, epochID)
		if err != nil {
			return nil, err
		}
		plan.TargetIndividual = bandIndex(bands, plan) == 0
	}
	return plan, nil
}

// plansOf reads the plans of several students of an epoch, by student, in three queries: one without a saved plan has a draft without an ID and
// without a target, and a target is as it was saved (planOf settles both for one student).
func plansOf(ctx context.Context, db querier, now time.Time, students []string, epochID string) (map[string]*epochsv1.Plan, error) {
	out := map[string]*epochsv1.Plan{}
	for _, id := range students {
		out[id] = &epochsv1.Plan{StudentId: id, EpochId: epochID, State: epochsv1.PlanState_PLAN_STATE_DRAFT}
	}
	rows, err := db.Query(ctx, `
		SELECT student_id::text, plan_id::text, state, (target_min_ws * 10)::integer, (target_max_ws * 10)::integer, target_individual, submitted_at, coalesce(coach_note, ''), returned_at IS NOT NULL, override_reason IS NOT NULL,
		       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = returned_by), ''),
		       CASE WHEN state = 'CONFIRMED' THEN coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = confirmed_by), '') ELSE '' END,
		       plan_unseen(plan_id) AND student_family(student_id, nullif(current_setting('schulkern.reader', true), '')::uuid, $3::date),
		       EXISTS (SELECT 1 FROM enrolments en WHERE en.plan_id = epoch_plans.plan_id)
		FROM epoch_plans WHERE student_id = ANY($1::uuid[]) AND epoch_id = $2::uuid`, students, epochID, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	of := map[string]*epochsv1.Plan{}
	var ids []string
	if _, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var state string
		var submitted *time.Time
		var unseen, begun bool
		p := &epochsv1.Plan{EpochId: epochID}
		if err := r.Scan(&p.StudentId, &p.Id, &state, &p.TargetMinTenths, &p.TargetMaxTenths, &p.TargetIndividual, &submitted, &p.CoachNote, &p.Returned, &p.Override,
			&p.ReturnedByName, &p.ConfirmedByName, &unseen, &begun); err != nil {
			return struct{}{}, err
		}
		if unseen {
			// Nothing in it is there for her family yet: an empty plan, and one nobody has begun when the family never picked anything.
			empty := &epochsv1.Plan{StudentId: p.StudentId, EpochId: epochID, State: epochsv1.PlanState_PLAN_STATE_DRAFT,
				TargetMinTenths: p.TargetMinTenths, TargetMaxTenths: p.TargetMaxTenths, TargetIndividual: p.TargetIndividual}
			if begun {
				empty.Id = p.Id
			}
			out[p.StudentId] = empty
			return struct{}{}, nil
		}
		p.State = planStates[state]
		if submitted != nil {
			at := submitted.In(clock.Zurich)
			p.SubmittedOn = &commonv1.LocalDate{Year: int32(at.Year()), Month: int32(at.Month()), Day: int32(at.Day())}
			p.SubmittedAt = at.Format("15:04")
		}
		out[p.StudentId], of[p.Id] = p, p
		ids = append(ids, p.Id)
		return struct{}{}, nil
	}); err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		if err := withEnrolments(ctx, db, now, ids, of); err != nil {
			return nil, err
		}
	}
	return out, withSelfModules(ctx, db, out, students, epochID)
}

// withEnrolments adds the enrolments to the plans with the IDs, the oldest first, and counts them.
func withEnrolments(ctx context.Context, db querier, now time.Time, ids []string, of map[string]*epochsv1.Plan) error {
	rows, err := db.Query(ctx, `
		SELECT en.plan_id::text, en.enrolment_id::text, en.offering_id::text, en.status, en.warnings, coalesce(en.student_note, ''), coalesce((o.workload_ws * 10)::integer, 0),
		       coalesce(en.alternative_offering_id::text, ''), dr.offering_id = en.offering_id OR dr.series_id IS NOT NULL
		       OR (en.draw_run_id IS NULL AND o.max_participants > 0 AND `+offerings.SettledSQL("en.offering_id", "$2")+`),
		       dr.offering_id <> en.offering_id AND dr.series_id IS NULL,
		       en.trial,
		       `+rankSQL+`,
		       coalesce(en.decision_comment, ''), coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = en.decided_by), ''),
		       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = en.entered_by), ''),
		       EXISTS (SELECT 1 FROM override_requests q WHERE q.status = 'PENDING' AND q.kind = '`+KindWithdrawRequest+`'
		               AND q.student_id = pl.student_id AND q.target_id = en.offering_id),
		       `+modules.LivedKind+` = 'STUDY_TIME' OR m.excluded_from_evaluation, m.excluded_from_evaluation, en.quiet
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN draw_runs dr ON dr.draw_run_id = en.draw_run_id
		WHERE en.plan_id = ANY($1::uuid[]) AND en.status <> 'CANCELLED'
		ORDER BY en.created_at, en.enrolment_id`, ids, now)
	if err != nil {
		return err
	}
	copied := map[string][]*epochsv1.Enrolment{}
	if _, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var en epochsv1.Enrolment
		var id, st string
		var ws int32
		var drawn, moved *bool
		// uncounted: study time and a module that does not count in the evaluation are no module of the meter; the latter is in no sum.
		var uncounted, excluded bool
		if err := r.Scan(&id, &en.Id, &en.OfferingId, &st, &en.Warnings, &en.StudentNote, &ws, &en.AlternativeOfferingId, &drawn, &moved,
			&en.Trial, &en.WaitlistPosition, &en.DecisionComment, &en.DecidedByName, &en.EnteredByName, &en.RemovalRequested, &uncounted, &excluded, &en.Quiet); err != nil {
			return struct{}{}, err
		}
		plan := of[id]
		en.Status = enrolmentStatuses[st]
		en.Drawn, en.MovedByDraw = drawn != nil && *drawn, moved != nil && *moved
		if st == Rejected {
			// A rejected enrolment holds no window and counts no WS; the card of its offering shows it.
			plan.Rejected = append(plan.Rejected, &en)
			return struct{}{}, nil
		}
		if excluded {
			ws = 0
		}
		if (st == Requested || st == Confirmed) && !en.Trial {
			plan.TotalTenths += ws
		}
		if !en.Trial && !uncounted {
			plan.ModuleCount++
		}
		if st == Confirmed && en.Trial {
			plan.TrialTenths += ws
		}
		plan.Enrolments = append(plan.Enrolments, &en)
		if en.Quiet {
			copied[id] = append(copied[id], &en)
		}
		return struct{}{}, nil
	}); err != nil {
		return err
	}
	for id, list := range copied {
		if err := hintClashes(ctx, db, id, list); err != nil {
			return err
		}
	}
	return nil
}

// hintClashes says of the enrolments that came with a copy what else in the plan is at the same time. The family has chosen without knowing of them, so
// nobody has asked about such a clash: the coach decides it before she confirms the plan (REQ-CUST-ACAD-104).
func hintClashes(ctx context.Context, db querier, planID string, copied []*epochsv1.Enrolment) error {
	plan, err := planChoices(ctx, db, planID)
	if err != nil {
		return err
	}
	for _, en := range copied {
		i := slices.IndexFunc(plan, func(c choice) bool { return c.id == en.Id })
		if i < 0 {
			continue
		}
		for _, c := range plan {
			if c.id == en.Id || c.firmness() == 0 || !c.takes(plan[i]) {
				continue
			}
			title := c.title
			if title == "" {
				if title, err = titleOf(ctx, db, c.offeringID); err != nil {
					return err
				}
			}
			en.ClashesWith = append(en.ClashesWith, title)
		}
	}
	return nil
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4): the answer is stored in
// processed_commands in the change's own transaction, so a repeated request gets the first answer. A
// transaction PostgreSQL aborts for a deadlock runs again from the start (catalog.Retried); everything it wrote,
// notices and events included, went with the abort.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message,
	do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	return catalog.Retried(func() error {
		proto.Reset(out)
		return s.once(ctx, p, key, method, out, now, do)
	})
}

// once is one attempt of a command.
func (s *Service) once(ctx context.Context, p session.Principal, key, method string, out proto.Message, now time.Time,
	do func(tx pgx.Tx, now time.Time) error) error {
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
		if err := people.AskAgain(ctx, tx); err != nil {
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

// choice is an active enrolment of the plan with the real times of its offering.
type choice struct {
	id, offeringID, status string
	// trial marks a trial enrolment (*Schnuppern*).
	trial bool
	// title is the title of a self module (an offering's title is read from its module when it is named).
	title                string
	weekday, first, last int
	starts, ends         string
	// site is the site the offering takes place at; away holds the travel minutes from it to each other site that has some
	// (slice 2E.9; both stay empty for a self module and while the school has no travel times).
	site string
	away map[string]int
}

// takes tells whether two choices overlap in real time: the same weekday and each starts before the
// other ends (touching ends are no clash); an offering without a fixed time never clashes. Two offerings at different sites
// whose gap on that day is shorter than the travel time between the sites clash too (slice 2E.9).
func (c choice) takes(o choice) bool {
	if c.weekday == 0 || c.weekday != o.weekday || c.starts == "" || o.starts == "" {
		return false
	}
	if c.starts < o.ends && o.starts < c.ends {
		return true
	}
	if c.site == "" || o.site == "" || c.site == o.site {
		return false
	}
	need := c.away[o.site]
	// They do not overlap, so one ends before the other starts: the gap is the larger of the two differences.
	gap := max(minutesOf(o.starts)-minutesOf(c.ends), minutesOf(c.starts)-minutesOf(o.ends))
	return need > 0 && gap < need
}

// minutesOf is "HH:MM" as minutes of the day.
func minutesOf(hhmm string) int {
	h, _ := strconv.Atoi(hhmm[:2])
	m, _ := strconv.Atoi(hhmm[3:])
	return h*60 + m
}

// withTravel gives each choice its site and the travel minutes from it (slice 2E.9). Nothing is read while no pair of sites has a time.
func withTravel(ctx context.Context, tx querier, cs ...*choice) error {
	rows, err := tx.Query(ctx, `SELECT site_a::text, site_b::text, minutes FROM site_travel`)
	if err != nil {
		return err
	}
	type pair struct {
		a, b string
		n    int
	}
	pairs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p pair, err error) {
		err = r.Scan(&p.a, &p.b, &p.n)
		return p, err
	})
	if err != nil || len(pairs) == 0 {
		return err
	}
	for _, c := range cs {
		for _, p := range pairs {
			switch c.site {
			case p.a:
				c.add(p.b, p.n)
			case p.b:
				c.add(p.a, p.n)
			}
		}
	}
	return nil
}

func (c *choice) add(site string, minutes int) {
	if c.away == nil {
		c.away = map[string]int{}
	}
	c.away[site] = minutes
}

// choiceSQL reads the offering of an enrolment with its real times (a window's, or its own).
const choiceSQL = `
	SELECT en.enrolment_id::text, en.offering_id::text, en.status, en.trial, coalesce(o.weekday, 0), coalesce(o.first_window, 0),
	       coalesce(o.last_window, 0), coalesce(to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), ''),
	       coalesce(to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'), ''), coalesce(offering_site_id(o.grid_id, o.room_id)::text, '')
	FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id
	LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
	LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window`

// activeChoices locks and reads the active enrolments of a plan.
func activeChoices(ctx context.Context, tx pgx.Tx, planID string) ([]choice, error) {
	return readChoices(ctx, tx, planID, true)
}

// readChoices reads the active enrolments of a plan, locked or (a preview) not.
func readChoices(ctx context.Context, tx querier, planID string, lock bool) ([]choice, error) {
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE OF en"
	}
	rows, err := tx.Query(ctx, choiceSQL+` WHERE en.plan_id = $1::uuid AND en.status <> 'CANCELLED'`+forUpdate, planID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c choice, err error) {
		err = r.Scan(&c.id, &c.offeringID, &c.status, &c.trial, &c.weekday, &c.first, &c.last, &c.starts, &c.ends, &c.site)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	ptrs := make([]*choice, len(out))
	for i := range out {
		ptrs[i] = &out[i]
	}
	return out, withTravel(ctx, tx, ptrs...)
}

// sameGrid tells whether two offerings are on the same time grid.
func sameGrid(ctx context.Context, tx pgx.Tx, a, b string) (same bool, err error) {
	err = tx.QueryRow(ctx, `SELECT (SELECT grid_id FROM module_offerings WHERE offering_id = $1::uuid) = (SELECT grid_id FROM module_offerings WHERE offering_id = $2::uuid)`, a, b).Scan(&same)
	return same, err
}

// choiceOf reads the real times of an offering (a window's, or its own).
func choiceOf(ctx context.Context, tx pgx.Tx, offeringID string) (me choice, err error) {
	err = tx.QueryRow(ctx, `
		SELECT coalesce(o.weekday, 0), coalesce(o.first_window, 0), coalesce(o.last_window, 0),
		       coalesce(to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), ''), coalesce(to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'), ''),
		       coalesce(offering_site_id(o.grid_id, o.room_id)::text, '')
		FROM module_offerings o
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
		WHERE o.offering_id = $1::uuid`, offeringID).Scan(&me.weekday, &me.first, &me.last, &me.starts, &me.ends, &me.site)
	if err != nil {
		return me, err
	}
	return me, withTravel(ctx, tx, &me)
}

// openWindow checks that the enrolment window of the epoch has opened, or that the year planning has opened the epoch
// before it (slice 2D.21); a pick after the window closed is saved with the warning WINDOW_CLOSED (slice 2B.4) and
// reports true.
func openWindow(e catalog.Epoch, now time.Time) (closed bool, err error) {
	opens, closes := e.Window()
	// From the date of the year planning an epoch takes enrolments before its window opens, as inside it (slice 2D.21).
	if now.Before(opens) && !e.YearPlanningOpen(now) {
		return false, status.Error(codes.FailedPrecondition, "window_not_open")
	}
	return !now.Before(closes), nil
}

// Enrol picks an offering for the student. With a warning the enrolment is saved as PENDING with the
// optional note (slice 2B.4); an offering the student may not see does not exist for her.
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
	note := strings.TrimSpace(req.GetStudentNote())
	if utf8.RuneCountInString(note) > MaxNote {
		return nil, status.Error(codes.InvalidArgument, "student_note")
	}
	out := &epochsv1.EnrolResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "Enrol", out, func(tx pgx.Tx, now time.Time) error {
		return s.enrolIn(ctx, tx, now, p, req, out)
	})
	if err != nil {
		return nil, s.done("enrolling", err)
	}
	return out, nil
}

// enrolOne is the body of Enrol for one offering in the transaction of its command; EnrolSeries (slice 2D.22) runs it once per
// epoch. series is nil for a pick of the caller: an offering of a whole-year series is then not enrolled alone (errWholeYear,
// slice 2D.23). A pick of a series action names the flag its caller read, and an offering whose series changed since is refused. again is
// set for a pick by an undo (RestoreEnrolments): the causes that were allowed when the module was removed, which it need not be asked about
// again. Such a pick takes no other choice out.
func (s *Service) enrolOne(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *epochsv1.EnrolRequest, out *epochsv1.EnrolResponse, series *bool, again causes) error {
	note := strings.TrimSpace(req.GetStudentNote())
	student, staff, err := actorOf(ctx, tx, now, p, req.GetStudentId())
	if err != nil {
		return err
	}
	// A trial and an alternative stay with the student and her guardians, unless nobody of the family enrols (PROFILES §3, on behalf).
	if staff && again == nil && (req.GetTrial() || req.GetAlternativeOfferingId() != "") {
		if coach, err := onlyCoach(ctx, tx, now, student); err != nil {
			return err
		} else if !coach {
			return status.Error(codes.PermissionDenied, "on_behalf")
		}
	}
	// An offering the student may not see does not exist for her: a draft, a cancelled one, a
	// personal one of another student.
	visible := func() (epochID, moduleID string, max int, err error) {
		err = tx.QueryRow(ctx, `
			SELECT epoch_id::text, module_id::text, coalesce(max_participants, 0)
			FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'
			  AND (personal_for_student_id IS NULL OR personal_for_student_id = $2::uuid)
			  AND student_sees_offering($2::uuid, offering_id, $3::date)`, req.GetOfferingId(), student, catalog.Day(now).Format(time.DateOnly)).
			Scan(&epochID, &moduleID, &max)
		if errors.Is(err, pgx.ErrNoRows) {
			err = status.Error(codes.NotFound, "offering")
			// Staff see every released offering; one of a grid that does not show to the student has the way forward.
			var released bool
			if staff && tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'
				  AND (personal_for_student_id IS NULL OR personal_for_student_id = $2::uuid))`, req.GetOfferingId(), student).Scan(&released) == nil && released {
				err = status.Error(codes.FailedPrecondition, "other_grid")
			}
		}
		return epochID, moduleID, max, err
	}
	epochID, _, _, err := visible()
	if err != nil {
		return err
	}
	// Staff enrol only in an epoch of the school year that holds today (as an unlock, slice 2D.13): an earlier year's
	// plans are read-only (slice 2D.19).
	if staff {
		named, err := epochByID(ctx, tx, now, epochID)
		if err != nil {
			return err
		}
		current, err := inCurrentYear(ctx, tx, now, named)
		if err != nil {
			return err
		}
		if !current {
			return status.Error(codes.FailedPrecondition, "year_over")
		}
	}
	e, err := epochOf(ctx, tx, now, epochID)
	if err != nil {
		return err
	}
	// A confirmed plan is binding: this answer comes before every other business refusal (slice 2D.6; staff
	// are not refused). The plan row is the first lock, as in lock.go.
	if !staff {
		if err := notBound(ctx, tx, `SELECT state FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid FOR UPDATE`, student, epochID); err != nil {
			return err
		}
	}
	closed, err := openWindow(e, now)
	if err != nil {
		return err
	}
	// The lock order of lock.go: the plan (made here when it is the first pick), then the offering and
	// the one the pick replaces, then the enrolments.
	planID, err := planFor(ctx, tx, now, student, epochID)
	if err != nil {
		return err
	}
	replacedOffering := ""
	if id := req.GetReplaceEnrolmentId(); id != "" {
		if err := tx.QueryRow(ctx, `SELECT offering_id::text FROM enrolments WHERE enrolment_id = $1::uuid AND plan_id = $2::uuid`, id, planID).
			Scan(&replacedOffering); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	if err := lockOfferings(ctx, tx, req.GetOfferingId(), replacedOffering); err != nil {
		return err
	}
	// Read again under the lock: the offering may have been cancelled in the meantime.
	epochID, moduleID, max, err := visible()
	if err != nil {
		return err
	}
	// The mark *Nur für alle Epochen* is read under the offering's lock, which the change of a series also takes (slice 2D.23).
	if _, whole, err := seriesFlag(ctx, tx, req.GetOfferingId()); err != nil {
		return err
	} else if series == nil && whole {
		return errWholeYear
	} else if series != nil && *series != whole {
		return status.Error(codes.Aborted, "series_changed")
	}
	// Staff who may decide about this enrolment (the student's coach, the offering's teachers, the school
	// admin) accept their own entry in the same call; the secretary's waits for them (slice 2C.3).
	decider := false
	if staff {
		if decider, err = deciderOf(ctx, tx, now, p, student, req.GetOfferingId()); err != nil {
			return err
		}
	}
	active, err := activeChoices(ctx, tx, planID)
	if err != nil {
		return err
	}
	me, err := choiceOf(ctx, tx, req.GetOfferingId())
	if err != nil {
		return err
	}
	remove := map[string]bool{}
	replaced := req.GetReplaceEnrolmentId() == ""
	revived := false
	for _, m := range active {
		switch {
		case m.offeringID == req.GetOfferingId() && m.status == Rejected:
			// A rejection stands for the student and her guardians; staff who decide enrol her again and the
			// new entry takes the rejected one's place (ADR-23: an override, never a dead end).
			if !decider {
				return status.Error(codes.FailedPrecondition, "rejected")
			}
			revived = true
		case m.offeringID == req.GetOfferingId():
			// Picked already: the same answer again.
			if out.Plan, err = s.answer(ctx, tx, now, p.UserID, student, epochID); err != nil {
				return err
			}
			for _, en := range out.Plan.Enrolments {
				if en.Id == m.id {
					out.Enrolment = en
				}
			}
			return nil
		case m.id == req.GetReplaceEnrolmentId() && m.status == Rejected:
			// A rejection stands: replacing it would cancel it, and the next pick of the offering
			// would bring it back as a new request.
			return status.Error(codes.FailedPrecondition, "rejected")
		case m.id == req.GetReplaceEnrolmentId():
			// After the window the coach decides about a removal (PROFILES §3); only a pending
			// enrolment holds no place and goes at any time.
			if closed && m.status != Pending {
				return status.Error(codes.FailedPrecondition, "window_closed")
			}
			remove[m.id], replaced = true, true
		}
	}
	if !replaced {
		return status.Error(codes.NotFound, "enrolment")
	}
	// A choice that stood alone in a second window this two-window offering now covers goes with it
	// (UJ-15.S3); any other overlap is the warning CLASH.
	var beside []choice
	for _, m := range active {
		if remove[m.id] || !m.takes(me) || m.status == Rejected {
			continue
		}
		if !closed && !req.GetTrial() && me.last > me.first && m.first > me.first && m.last <= me.last && m.first > 0 {
			// Window positions compare only inside one grid: a choice of another grid at the same time is the warning CLASH.
			same, err := sameGrid(ctx, tx, m.offeringID, req.GetOfferingId())
			if err != nil {
				return err
			}
			// One epoch of a whole-year series is never taken along; a series action over several epochs and an undo take nothing along either,
			// because nobody was told what would go: each clashes.
			_, whole, err := seriesFlag(ctx, tx, m.offeringID)
			if err != nil {
				return err
			}
			if same && !whole && series == nil && again == nil {
				remove[m.id] = true
				continue
			}
		}
		if m.status != Pending && m.status != Requested && m.status != Confirmed {
			continue
		}
		beside = append(beside, m)
	}
	// An approved self module holds its window like any other choice (UJ-15.S21).
	busy, err := selfBusy(ctx, tx, planID)
	if err != nil {
		return err
	}
	for _, m := range busy {
		if me.takes(m) {
			beside = append(beside, m)
		}
	}
	rules, err := rulesFor(ctx, tx, student, moduleID, e, catalog.Day(now))
	if err != nil {
		return err
	}
	warnings := warningsOf(rules, len(beside) > 0, closed)
	// A member of a whole-year series is never replaced or subsumed: only RemoveFromSeries ends it (REQ-CUST-ACAD-047).
	var going []string
	for _, m := range active {
		if remove[m.id] {
			going = append(going, m.offeringID)
		}
	}
	if len(going) > 0 {
		if err := refuseWholeYear(ctx, tx, going...); err != nil {
			return err
		}
	}
	var rm *undoMemory
	if len(going) > 0 {
		if rm, err = newMemory(ctx, tx, now, student, planID, slices.Collect(maps.Keys(remove))...); err != nil {
			return err
		}
		out.RemovalId = rm.id
	}
	var freed, touched []string
	for _, m := range active {
		if !remove[m.id] {
			continue
		}
		cause, err := removalCause(ctx, tx, m.id, m.status == Confirmed && !m.trial, !catalog.Day(now).Before(e.First))
		if err != nil {
			return err
		}
		if err := rm.cancel(ctx, tx, now, p.UserID, m.id, cause); err != nil {
			return err
		}
		out.RemovedEnrolmentIds = append(out.RemovedEnrolmentIds, m.id)
		touched = append(touched, m.offeringID)
		if m.status == Confirmed {
			freed = append(freed, m.offeringID)
		}
	}
	// A confirmed place that goes back to a drawn offering goes to its waitlist (slice 2B.6).
	for _, id := range freed {
		if err := s.promoteBy(ctx, tx, now, p.UserID, id); err != nil {
			return err
		}
	}
	if staff {
		err = s.touched(ctx, tx, now, student, append(touched, req.GetOfferingId())...)
	} else {
		err = s.changed(ctx, tx, p, now, planID, student, append(touched, req.GetOfferingId())...)
	}
	if err != nil {
		return err
	}
	state := stateOfPick(warnings, max)
	// A trial takes effect at once, whatever it meets: CONFIRMED, never PENDING, holding no place (slice 2F.8;
	// REQ-CUST-ACAD-021). Staff who decide accept a regular entry with a warning in the same step (CONFIRMED, or
	// REQUESTED before the draw of a limited offering).
	// Not by an undo: nobody has seen its warnings.
	acceptNow := decider && len(warnings) > 0 && !req.GetTrial() && again == nil
	if acceptNow {
		state = Requested
		if max == 0 {
			state = Confirmed
		}
	}
	if req.GetTrial() {
		state = Confirmed
	}
	// A removed enrolment that was accepted is accepted again while the acceptance covers everything that stands against it now (causes.go):
	// the decision stays and the state is the one an acceptance has now. A clash with another choice, or another rule, is asked about anew.
	standing := causesOf(rules, beside, closed)
	var covers, before []string
	var accepted bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(accepted_causes, '{}'), warnings, decided_by IS NOT NULL FROM enrolments
		WHERE plan_id = $1::uuid AND offering_id = $2::uuid AND status = 'CANCELLED'`, planID, req.GetOfferingId()).
		Scan(&covers, &before, &accepted); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	keep := accepted && len(warnings) > 0 && len(standing.beyond(storedCauses(covers))) == 0 && !req.GetTrial()
	// What stood against it when it was removed was allowed then and is no question of an undo: it asks only for a place again.
	allowed := again != nil && len(standing.beyond(again)) == 0
	if allowed && !keep {
		// Of its old warnings only those that still have a cause: no exception for the maximum on a row that asks for a place.
		kinds := standing.beyond(nil)
		warnings = slices.DeleteFunc(before, func(w string) bool { return !slices.Contains(kinds, w) })
	}
	if keep || allowed {
		state = Confirmed
		if max > 0 && !req.GetTrial() {
			state = Requested
		}
	}
	// A local: the command may run again after a deadlock, and every attempt starts from the request's note.
	stored, comment := note, ""
	if state != Pending {
		stored = ""
	}
	if acceptNow && !keep {
		comment = note
	}
	enteredBy, decidedBy := "", ""
	if staff {
		enteredBy = p.UserID
	}
	if acceptNow && !keep {
		decidedBy = p.UserID
	}
	// After the draw a free place is taken directly and a full offering waitlists at the end of its list.
	position := 0
	if state == Requested {
		if state, position, err = afterDraw(ctx, tx, req.GetOfferingId(), student, max, now); err != nil {
			return err
		}
	}
	alternative := ""
	if state == Requested || state == Waitlisted {
		alternative = req.GetAlternativeOfferingId()
		// The undo has checked it already, and keeps one she has through this very enrolment.
		if alternative != "" && again == nil {
			if err := checkAlternative(ctx, tx, catalog.Day(now), student, req.GetOfferingId(), alternative); err != nil {
				return err
			}
		}
	}
	// What came with a copy is not in `active` for the family: her own pick of the offering takes its row, and is hers from now on.
	if !staff {
		if _, err := tx.Exec(ctx, `SELECT enrolment_picked($1::uuid, $2::uuid)`, planID, req.GetOfferingId()); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO enrolments (plan_id, offering_id, status, warnings, student_note, alternative_offering_id, draw_position, trial,
		                        entered_by, decided_by, decided_at, decision_comment, accepted_causes, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, NULLIF($5, ''), NULLIF($6, '')::uuid, NULLIF($7, 0), $8, NULLIF($11::text, '')::uuid,
		        NULLIF($12::text, '')::uuid, CASE WHEN $12::text <> '' THEN $9::timestamptz END, NULLIF($13::text, ''), CASE WHEN $12::text <> '' THEN $14::text[] END, $9, $9)
		ON CONFLICT (plan_id, offering_id) DO UPDATE SET status = EXCLUDED.status, warnings = EXCLUDED.warnings, trial = EXCLUDED.trial,
		       student_note = EXCLUDED.student_note, alternative_offering_id = EXCLUDED.alternative_offering_id,
		       draw_position = EXCLUDED.draw_position, draw_run_id = NULL, cancelled_at = NULL, cancel_reason = NULL,
		       override_reason = NULL, override_by = NULL, override_at = NULL,
		       accepted_causes = CASE WHEN $10 THEN enrolments.accepted_causes ELSE EXCLUDED.accepted_causes END,
		       entered_by = EXCLUDED.entered_by,
		       decided_by = CASE WHEN $10 THEN enrolments.decided_by ELSE EXCLUDED.decided_by END,
		       decided_at = CASE WHEN $10 THEN enrolments.decided_at ELSE EXCLUDED.decided_at END,
		       decision_comment = CASE WHEN $10 THEN enrolments.decision_comment ELSE EXCLUDED.decision_comment END,
		       quiet = $15 AND enrolments.quiet AND `+planOpen+`, updated_at = EXCLUDED.updated_at, row_version = enrolments.row_version + 1`,
		planID, req.GetOfferingId(), state, append([]string{}, warnings...), stored, alternative, position, req.GetTrial(), now, keep,
		enteredBy, decidedBy, comment, standing.stored(), staff && again != nil); err != nil {
		return err
	}
	if rm != nil {
		if _, err := tx.Exec(ctx, `UPDATE enrolments SET undo_instead = (SELECT enrolment_id FROM enrolments WHERE plan_id = $2::uuid AND offering_id = $3::uuid)
			WHERE undo_id = $1::uuid`, rm.id, planID, req.GetOfferingId()); err != nil {
			return err
		}
	}
	if staff {
		var cancelled []string
		for _, m := range active {
			if remove[m.id] {
				cancelled = append(cancelled, m.offeringID)
			}
		}
		if err := s.onBehalf(ctx, tx, p, now, student, req.GetOfferingId(), cancelled, behalfEntry{
			pending: state == Pending, warned: decidedBy != "", comment: comment, revived: revived}); err != nil {
			return err
		}
	}
	if out.Plan, err = s.answer(ctx, tx, now, p.UserID, student, epochID); err != nil {
		return err
	}
	for _, en := range out.Plan.Enrolments {
		if en.OfferingId == req.GetOfferingId() {
			out.Enrolment = en
		}
	}
	out.Coaching, err = coachesAt(ctx, tx, e, student, me)
	return err
}

// Withdraw removes an enrolment. Inside the enrolment window the student, her guardian or staff remove it at once;
// after the window the rule is the coach's (PROFILES §3, *Soft Rules and Their Owners*): the answer lists the warning
// WINDOW_CLOSED and removes nothing, the student or guardian sends the removal to the coach as a request (slice
// 2D.4; UJ-15.E2), and the coach or the school admin removes it with a reason. A pending enrolment holds no place and
// goes at any time; a plan the coach confirmed is binding for the student and her guardians (plan_confirmed).
func (s *Service) Withdraw(ctx context.Context, req *epochsv1.WithdrawRequest) (*epochsv1.WithdrawResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetEnrolmentId()) {
		return nil, status.Error(codes.InvalidArgument, "enrolment_id")
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.GetRequestReason())) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "request_reason")
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.GetOverrideReason())) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	}
	out := &epochsv1.WithdrawResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "Withdraw", out, func(tx pgx.Tx, now time.Time) error {
		if done, err := s.removeReported(ctx, tx, now, p, req, out); err != nil || done {
			return err
		}
		if err := wholeYearFirst(ctx, tx, now, p, req.GetStudentId(), req.GetEnrolmentId()); err != nil {
			return err
		}
		student, staff, err := s.withdrawActor(ctx, tx, now, p, req)
		if err != nil {
			return err
		}
		return s.withdrawIn(ctx, tx, now, p, student, staff, req, nil, nil, out)
	})
	// A warning is an answer, not a change: it was held back, nothing is stored, and the same key may come again with a reason.
	if err != nil && !errors.Is(err, errWarned) {
		return nil, s.done("withdrawing", err)
	}
	return out, nil
}

// withdrawActor is the student of a removal and whether staff act for her. Besides the student, her guardians and the staff who
// act on her behalf (actorOf), the offering's teachers decide a trial while the plan is not confirmed (slice 2F.8; PROFILES §3,
// "Decide a trial"). Once the coach confirmed the plan only she and the school admin remove from it: the offering's teachers
// and the secretary are PERMISSION_DENIED `plan_confirmed`. The plan is read under its lock, so a confirmation cannot slip in.
func (s *Service) withdrawActor(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *epochsv1.WithdrawRequest) (student string, staff bool, err error) {
	first, found, err := refOf(ctx, tx, req.GetEnrolmentId())
	if err != nil {
		return "", false, err
	}
	if !found || (req.GetStudentId() != "" && req.GetStudentId() != first.student) {
		return actorOf(ctx, tx, now, p, req.GetStudentId())
	}
	if err := lockForEnrolment(ctx, tx, req.GetEnrolmentId(), first.student); err != nil {
		return "", false, err
	}
	ref, found, err := refOf(ctx, tx, req.GetEnrolmentId())
	if err != nil || !found {
		return actorOf(ctx, tx, now, p, req.GetStudentId())
	}
	st, err := standingOf(ctx, tx, now, p, ref)
	if err != nil {
		return "", false, err
	}
	switch {
	case ref.trial && (st == standingTeacher || st == standingOffice):
		// A trial is decided by the teachers of the offering, the coach, the school admin and the family, nobody else.
		if st == standingTeacher && ref.planState != "CONFIRMED" {
			return ref.student, true, nil
		}
		if _, err := trialActor(st, ref.planState); err != nil {
			return "", false, err
		}
	case ref.planState == "CONFIRMED" && (st == standingTeacher || st == standingOffice):
		return "", false, status.Error(codes.PermissionDenied, ReasonPlanConfirmed)
	}
	return actorOf(ctx, tx, now, p, req.GetStudentId())
}

// errWarned ends the transaction of a Withdraw that only answered with a warning: nothing is written, nothing is stored
// for the idempotency key.
var errWarned = errors.New("plans: held back by a warning")

// ownsRemoval tells whether the caller owns the rule of a removal after the window: the student's coach of the day and
// the school admin.
func ownsRemoval(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true, nil
	}
	if !p.Roles.Has(authz.RoleTeacher) {
		return false, nil
	}
	return asCoach(ctx, tx, now, student, p.UserID)
}

// withdrawIn is Withdraw in the caller's transaction, also for the replay of an approved request (skip are the people who asked,
// whom the approval already told). rm is the removal of several enrolments it is part of; nil for one of its own.
func (s *Service) withdrawIn(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, staff bool,
	req *epochsv1.WithdrawRequest, skip []string, rm *undoMemory, out *epochsv1.WithdrawResponse) error {
	// The plan and the offering first (lock.go), so the promotion below sees what Enrol and DecideEnrolment committed.
	if err := lockForEnrolment(ctx, tx, req.GetEnrolmentId(), student); err != nil {
		return err
	}
	var planID, epochID, state, offeringID, planState string
	var trial bool
	err := tx.QueryRow(ctx, `
		SELECT pl.plan_id::text, pl.epoch_id::text, en.status, en.offering_id::text, pl.state, en.trial
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE en.enrolment_id = $1::uuid AND pl.student_id = $2::uuid AND en.status <> 'CANCELLED' FOR UPDATE OF en`,
		req.GetEnrolmentId(), student).Scan(&planID, &epochID, &state, &offeringID, &planState, &trial)
	if errors.Is(err, pgx.ErrNoRows) {
		return status.Error(codes.NotFound, "enrolment")
	}
	if err != nil {
		return err
	}
	// A confirmed plan is binding, also after the window: the answer is the way to the coach, never a closed
	// window and never an offer of a removal request (slice 2D.6; owner, 2026-12-10). Staff are not refused.
	if !staff {
		if err := notBound(ctx, tx, `SELECT state FROM epoch_plans WHERE plan_id = $1::uuid FOR UPDATE`, planID); err != nil {
			return err
		}
	}
	// After the coach confirmed the plan only she (also her deputy) and the school admin remove from it (slice 2F.8; PROFILES §3):
	// not the secretary, who enrols on behalf, and not an offering's teacher who is no coach of the student.
	confirmed := staff && planState == "CONFIRMED"
	if confirmed {
		owner, err := ownsRemoval(ctx, tx, now, p, student)
		if err != nil {
			return err
		}
		if !owner {
			return status.Error(codes.PermissionDenied, ReasonPlanConfirmed)
		}
	}
	// One epoch of a whole-year series is never removed alone (slice 2D.23; REQ-CUST-ACAD-047): for every caller, staff on behalf
	// included, the way forward is RemoveFromSeries.
	if err := refuseWholeYear(ctx, tx, offeringID); err != nil {
		return err
	}
	// A rejection stands: withdrawing and enrolling again would get around it.
	if state == Rejected {
		return status.Error(codes.FailedPrecondition, "rejected")
	}
	e, err := epochOf(ctx, tx, now, epochID)
	if err != nil {
		return err
	}
	// A pending enrolment holds no place: the student takes it back at any time. Any other removal needs the open
	// window; after it the coach owns the rule (a soft rule: a warning, a request to the coach, an override).
	reason := strings.TrimSpace(req.GetOverrideReason())
	overridden := false
	var answer error
	var held []string
	// A trial is removed entirely at any time, without a window, a request or a workload warning (slice 2F.8; REQ-CUST-ACAD-021).
	if state != Pending && !trial {
		closed, err := openWindow(e, now)
		if err != nil {
			return err
		}
		// A removal from a confirmed plan that leaves the total below the minimum of the student's target warns the coach
		// (WORKLOAD_LOW, REQ-CUST-ACAD-008, REQ-CUST-ACAD-048): nothing is removed until she gives her reason.
		low := false
		if confirmed && (rm == nil || !rm.undoing) {
			if low, err = s.leavesLow(ctx, tx, now, student, epochID, offeringID, state, out); err != nil {
				return err
			}
		}
		if closed {
			held = append(held, WarnWindowClosed)
		}
		if low {
			held = append(held, WarnWorkloadLow)
		}
		// The coach (also her deputy) removes from a plan she confirmed at once, without a reason: a workload below the minimum
		// is a hint in the answer, never a second round-trip (owner, 2026-12-18). The school admin keeps the reason.
		coach := false
		if confirmed && (closed || low) {
			if coach, err = asCoach(ctx, tx, now, student, p.UserID); err != nil {
				return err
			}
		}
		if coach && low {
			out.Warnings = []string{WarnWorkloadLow}
		}
		if (closed || low) && !coach {
			owner, err := ownsRemoval(ctx, tx, now, p, student)
			if err != nil {
				return err
			}
			switch {
			case reason != "" && !owner:
				return status.Error(codes.PermissionDenied, "override")
			case reason != "":
				overridden = true
			// The owner of the rule does not ask herself: she gets the warning and removes it with her reason.
			case req.GetSendRequest() && !owner:
				// A message of two strings always marshals.
				payload, _ := proto.Marshal(&epochsv1.WithdrawRequest{StudentId: student, EnrolmentId: req.GetEnrolmentId()})
				id, created, err := s.overrides.Ask(ctx, tx, now, override.New{Kind: KindWithdrawRequest, Payload: payload, Warnings: []string{WarnWindowClosed},
					StudentID: student, TargetID: offeringID, Requester: p.UserID, Reason: strings.TrimSpace(req.GetRequestReason())})
				if err != nil {
					return err
				}
				if created {
					// The student's circle and the office see the request on the plan at once.
					if err := s.requestChanged(ctx, tx, now, student, p.UserID); err != nil {
						return err
					}
				}
				out.Requested, out.RequestId = true, id
			default:
				out.Warnings, answer = held, errWarned
			}
			if !overridden {
				// An answer, not a removal: the plan as it is; a warning is held back, a request is kept.
				if out.Plan, err = s.answer(ctx, tx, now, p.UserID, student, epochID); err != nil {
					return err
				}
				return answer
			}
		}
	}
	cause, err := removalCause(ctx, tx, req.GetEnrolmentId(), state == Confirmed && !trial, !catalog.Day(now).Before(e.First))
	if err != nil {
		return err
	}
	if rm == nil {
		if rm, err = newMemory(ctx, tx, now, student, planID, req.GetEnrolmentId()); err != nil {
			return err
		}
	}
	out.RemovalId = rm.id
	if err := rm.cancel(ctx, tx, now, p.UserID, req.GetEnrolmentId(), cause); err != nil {
		return err
	}
	if state == Confirmed && !trial {
		if err := s.promoteBy(ctx, tx, now, p.UserID, offeringID); err != nil {
			return err
		}
		// The removal of the last open module completes the epoch's completions (slice 2F.10; REQ-CUST-ACAD-018).
		if err := evaluation.SettleAlone(ctx, tx, p.UserID, now, planID); err != nil {
			return err
		}
	}
	// A decided request is the removal it asked for, also if the window is open again by the time it is replayed.
	overridden = overridden || (len(skip) > 0 && reason != "")
	switch {
	case trial && staff:
		// Entirely removed: the family, the coach and the offering's teachers are told, the plan keeps its state.
		if err := s.touched(ctx, tx, now, student, offeringID); err != nil {
			return err
		}
		if err := s.onTrialDecided(ctx, tx, p, now, student, offeringID, outcomeTrialRemoved, false); err != nil {
			return err
		}
	case overridden:
		// Only the workload warning is written to the audit row: the closed window is the usual case of this path.
		var auditWarnings []string
		if slices.Contains(held, WarnWorkloadLow) {
			auditWarnings = held
		}
		if err := s.touched(ctx, tx, now, student, offeringID); err != nil {
			return err
		}
		if err := s.removedAfterWindow(ctx, tx, p, now, student, offeringID, reason, skip, auditWarnings); err != nil {
			return err
		}
	case staff:
		if err := s.touched(ctx, tx, now, student, offeringID); err != nil {
			return err
		}
		if err := s.onBehalfRemoved(ctx, tx, p, now, student, offeringID); err != nil {
			return err
		}
	default:
		if err := s.changed(ctx, tx, p, now, planID, student, offeringID); err != nil {
			return err
		}
	}
	out.Plan, err = s.answer(ctx, tx, now, p.UserID, student, epochID)
	return err
}

// leavesLow tells whether removing the enrolment (in state `state`) takes a confirmed plan below the minimum of its target, and
// fills the new total and the minimum of the answer. An enrolment that counts no WS (PENDING, WAITLISTED) leaves the total as it is.
func (s *Service) leavesLow(ctx context.Context, tx pgx.Tx, now time.Time, student, epochID, offeringID, state string, out *epochsv1.WithdrawResponse) (bool, error) {
	if state != Requested && state != Confirmed {
		return false, nil
	}
	plan, err := planOf(ctx, tx, now, student, epochID)
	if err != nil {
		return false, err
	}
	_, lowest, err := bandsOf(ctx, tx, now, student, epochID)
	if err != nil {
		return false, err
	}
	var ws int32
	if err := tx.QueryRow(ctx, `
		SELECT CASE WHEN m.excluded_from_evaluation THEN 0 ELSE coalesce((o.workload_ws * 10)::integer, 0) END
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid`, offeringID).Scan(&ws); err != nil {
		return false, err
	}
	if ws == 0 {
		return false, nil // the total stays as it is: study time, or a module that does not count
	}
	minimum := minimumOf(plan, lowest)
	total := plan.TotalTenths - ws
	if total >= minimum {
		return false, nil
	}
	out.TotalTenths, out.MinTenths = total, minimum
	return true, nil
}

// requestChanged tells the plan's live streams of a removal request: the requester, the student's circle, the office and
// every teacher.
func (s *Service) requestChanged(ctx context.Context, tx pgx.Tx, now time.Time, student, requester string) error {
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	scopes := []string{events.UserScope(requester)}
	for _, u := range circle {
		scopes = append(scopes, events.UserScope(u))
	}
	return planChanged(ctx, tx, now, scopes, student)
}
