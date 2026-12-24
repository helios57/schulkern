package plans

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EnrolmentAdminService (slice 2B.6; REQ-CUST-ACAD-009, REQ-CUST-GOV-021; UJ-17.S38, S39, UJ-02.S9,
// UJ-17.S68; DATA-MODEL §4, "Places"): the office sees the enrolments of an epoch and helps where places
// are short; the school admin moves a participant (slice 2D.3, move.go). The overview and an offering's participants and waitlist are read by the secretary and the
// school admin; adding a student to a waitlist and enrolling over the maximum (the warning CAPACITY,
// with the school admin's reason) are the school admin's alone (PROFILES §3). Everyone concerned is
// told in the same transaction: the student, her guardians, her coach and the offering's teachers.

// WarnCapacity is the warning of a place over the maximum of an offering.
const WarnCapacity = "CAPACITY"

// MaxReason is the longest reason of an override.
const MaxReason = 500

// The notice of the office's enrolment, and its two outcomes in Params.Before.
const (
	KindStaffEnrolment = "epochs.staff_enrolment"
	outcomeOver        = "over"
	outcomeWaitlist    = "waitlist"
	// KindPromoted tells that a freed place went to the first waitlisted student.
	KindPromoted = "epochs.promoted"
	// KindMoved tells that the school admin moved a student into another offering (slice 2D.3): subject the
	// student, related the new offering, Params.Before the title she left, After the new one, Message the message.
	KindMoved = "epochs.enrolment_moved"
)

// AdminService implements EnrolmentAdminService.
type AdminService struct {
	epochsv1.UnimplementedEnrolmentAdminServiceServer
	s *Service
}

// NewAdminService returns the service; it shares the planner's database, clock and command store.
func NewAdminService(s *Service) *AdminService { return &AdminService{s: s} }

func forOffice(p session.Principal) error {
	if p.Roles&authz.Office == 0 {
		return status.Error(codes.PermissionDenied, "office")
	}
	return nil
}

func forAdmin(p session.Principal) error {
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		return status.Error(codes.PermissionDenied, "school admin")
	}
	return nil
}

// GetEnrolmentOverview lists the limited released offerings of an epoch with their counts (board
// Enrolments).
func (a *AdminService) GetEnrolmentOverview(ctx context.Context, req *epochsv1.GetEnrolmentOverviewRequest) (*epochsv1.GetEnrolmentOverviewResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	// Every teacher reads the overview too (slice 2D.12; ADR-27); the reminder and the cancel stay the school admin's.
	if p.Roles&(authz.Office|authz.RoleTeacher) == 0 {
		return nil, status.Error(codes.PermissionDenied, "office")
	}
	if id := req.GetEpochId(); id != "" && !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	now := a.s.clock.Now()
	out := &epochsv1.GetEnrolmentOverviewResponse{ReadOnly: !p.Roles.Has(authz.RoleSchoolAdmin)}
	err = pgx.BeginFunc(ctx, a.s.pool, func(tx pgx.Tx) error {
		year, ok, err := catalog.YearOf(ctx, tx, catalog.Day(now))
		if err != nil || !ok {
			return err
		}
		list, err := catalog.List(ctx, tx, year.ID)
		if err != nil {
			return err
		}
		eps := make([]*epochsv1.Epoch, len(list))
		for i, e := range list {
			eps[i] = catalog.EpochProto(e, now)
		}
		id := req.GetEpochId()
		if planning, ok := catalog.Planning(list, now); id == "" && ok {
			id = planning.ID
		}
		for _, e := range eps {
			if e.Id == id {
				out.Epoch = e
			}
		}
		if out.Epoch == nil {
			return nil
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(DISTINCT student_id)::integer FROM student_enrollments WHERE active_period @> $1::date`,
			catalog.Day(now).Format(time.DateOnly)).Scan(&out.StudentCount); err != nil {
			return err
		}
		if out.Offerings, err = offerings.Limited(ctx, tx, now, p, id); err != nil {
			return err
		}
		for _, o := range out.Offerings {
			if !o.Drawn && o.Requested > o.Fields.GetMaxParticipants() {
				out.Overbooked++
			}
		}
		if out.Reminder, err = lastReminder(ctx, tx, id); err != nil {
			return err
		}
		if err := planTiles(ctx, tx, catalog.Day(now), id, out); err != nil {
			return err
		}
		reach, err := remindable(ctx, tx, catalog.Day(now), id)
		if err != nil {
			return err
		}
		for _, s := range reach.students {
			if len(s.family) > 0 {
				out.RemindableStudents++
			}
		}
		out.RemindableCoaches = int32(len(reach.coaches()))
		return nil
	})
	if err != nil {
		return nil, a.s.done("reading the enrolment overview", err)
	}
	if out.Epoch == nil && req.GetEpochId() != "" {
		return nil, status.Error(codes.NotFound, "epoch")
	}
	return out, nil
}

// planTiles fills the state of the plans of the students enrolled today (UJ-17.S32): the confirmed and
// the submitted ones, and the students without a plan, that is without an active enrolment in it, with
// class and coach, by name.
func planTiles(ctx context.Context, tx pgx.Tx, today time.Time, epochID string, out *epochsv1.GetEnrolmentOverviewResponse) error {
	rows, err := tx.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''),
		       coalesce(co.first_name || ' ' || co.last_name, ''), coalesce(pl.state, ''),
		       coalesce((SELECT count(*) FROM enrolments en WHERE en.plan_id = pl.plan_id AND en.status NOT IN ('CANCELLED', 'REJECTED')), 0)
		FROM (SELECT DISTINCT student_id FROM student_enrollments WHERE active_period @> $1::date) e
		JOIN students st ON st.student_id = e.student_id
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $1::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN users co ON co.user_id = coalesce(se.coach_user_id, c.class_teacher_user_id)
		LEFT JOIN epoch_plans pl ON pl.student_id = st.student_id AND pl.epoch_id = $2::uuid
		ORDER BY st.last_name, st.first_name, st.student_id`, today.Format(time.DateOnly), epochID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var w epochsv1.StudentWithoutPlan
		var state string
		var active int
		if err := rows.Scan(&w.StudentId, &w.Name, &w.ClassName, &w.CoachName, &state, &active); err != nil {
			return err
		}
		switch {
		case state == "CONFIRMED":
			out.PlansConfirmed++
		case state == "SUBMITTED":
			out.PlansSubmitted++
		case active == 0:
			out.WithoutPlan = append(out.WithoutPlan, &w)
		default:
			out.PlansDraft++
		}
	}
	return rows.Err()
}

// GetOfferingEnrolments is the participant list and the waitlist of one offering for the office.
func (a *AdminService) GetOfferingEnrolments(ctx context.Context, req *epochsv1.GetOfferingEnrolmentsRequest) (*epochsv1.GetOfferingEnrolmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forOffice(p); err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	out, err := a.roster(ctx, a.s.pool, p, a.s.clock.Now(), req.GetOfferingId())
	if err != nil {
		return nil, a.s.done("reading the enrolments of an offering", err)
	}
	return out, nil
}

// again reads the roster a command answers with once more for somebody a child is kept from (people.Again); everybody else's answer stands.
func (a *AdminService) again(ctx context.Context, p session.Principal, offeringID string, r *epochsv1.GetOfferingEnrolmentsResponse) (*epochsv1.GetOfferingEnrolmentsResponse, error) {
	kept, named := people.Again(ctx)
	if !named || r == nil {
		return r, nil
	}
	return a.roster(kept, a.s.pool, p, a.s.clock.Now(), offeringID)
}

// roster reads an offering's enrolments: the confirmed students, the waitlist in lottery order (staff
// additions last), the number waiting for a decision, the draw's time and, for the school admin, the
// students she can add.
func (a *AdminService) roster(ctx context.Context, db querier, p session.Principal, now time.Time, offeringID string) (*epochsv1.GetOfferingEnrolmentsResponse, error) {
	o, err := offerings.Get(ctx, db, now, p, offeringID)
	if err != nil {
		return nil, err
	}
	today := catalog.Day(now).Format(time.DateOnly)
	out := &epochsv1.GetOfferingEnrolmentsResponse{Offering: o, CanAct: p.Roles.Has(authz.RoleSchoolAdmin)}
	rows, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''),
		       coalesce(co.first_name || ' ' || co.last_name, ''), en.status, en.override_reason IS NOT NULL,
		       coalesce(eb.first_name || ' ' || eb.last_name, ''), en.trial, en.draw_run_id IS NULL,
		       coalesce((SELECT am.title || coalesce(' · ' || ao.group_label, '') FROM enrolments mv
		                 JOIN module_offerings ao ON ao.offering_id = mv.offering_id JOIN modules am ON am.module_id = ao.module_id
		                 WHERE mv.plan_id = en.plan_id AND mv.draw_run_id = en.draw_run_id AND mv.offering_id <> en.offering_id
		                   AND mv.status = 'CONFIRMED'
		                   AND NOT EXISTS (SELECT 1 FROM draw_runs sr WHERE sr.draw_run_id = en.draw_run_id AND sr.series_id IS NOT NULL)
		                 ORDER BY mv.created_at, mv.enrolment_id LIMIT 1), ''),
		       coalesce(en.draw_run_id = (SELECT d.draw_run_id FROM draw_runs d WHERE d.offering_id = en.offering_id
		                                  OR (d.series_id IS NOT NULL AND d.series_id = o.series_id)), false)
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		JOIN module_offerings o ON o.offering_id = en.offering_id
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN users co ON co.user_id = coalesce(se.coach_user_id, c.class_teacher_user_id)
		LEFT JOIN users eb ON eb.user_id = en.entered_by
		WHERE en.offering_id = $1::uuid AND en.status IN ('CONFIRMED', 'WAITLISTED')
		ORDER BY en.status = 'WAITLISTED', en.status = 'WAITLISTED' AND stands_behind(en.offering_id, en.plan_id),
		         CASE WHEN en.status = 'WAITLISTED' THEN en.draw_position END NULLS LAST,
		         st.last_name, st.first_name, en.enrolment_id`, offeringID, today)
	if err != nil {
		return nil, err
	}
	people, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.Participant, error) {
		var x epochsv1.Participant
		var state string
		var undrawn bool
		err := r.Scan(&x.EnrolmentId, &x.StudentId, &x.Name, &x.ClassName, &x.CoachName, &state, &x.OverMaximum, &x.EnteredByName, &x.Trial, &undrawn, &x.MovedTo, &x.Drawn)
		x.Status = enrolmentStatuses[state]
		// Added after the draw: by staff, or by a decision on a late enrolment (no draw run decided it).
		x.AfterDraw = state == Waitlisted && undrawn
		return &x, err
	})
	if err != nil {
		return nil, err
	}
	position := map[string]int32{}
	for _, x := range people {
		if x.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED {
			x.WaitlistPosition = int32(len(out.Waitlist) + 1)
			position[x.StudentId] = x.WaitlistPosition
			out.Waitlist = append(out.Waitlist, x)
		} else {
			out.Participants = append(out.Participants, x)
		}
	}
	var ran *time.Time
	var requests, places, moved *int32
	var movedTo []string
	if err := db.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'PENDING' AND NOT trial)::integer,
		       d.run_at, d.requests, d.places,
		       d.moved, d.moved_to
		FROM (SELECT 1) one LEFT JOIN draw_runs d ON d.offering_id = $1::uuid
		     OR (d.series_id IS NOT NULL AND d.series_id = (SELECT series_id FROM module_offerings WHERE offering_id = $1::uuid))`, offeringID).Scan(&out.Pending, &ran, &requests, &places, &moved, &movedTo); err != nil {
		return nil, err
	}
	if ran != nil {
		at := ran.In(clock.Zurich)
		out.DrawnOn = &commonv1.LocalDate{Year: int32(at.Year()), Month: int32(at.Month()), Day: int32(at.Day())}
		out.DrawnAt = at.Format("15:04")
		if err := db.QueryRow(ctx, `SELECT e.draw_seed FROM draw_runs d JOIN epochs e ON e.epoch_id = d.epoch_id
			WHERE d.offering_id = $1::uuid OR (d.series_id IS NOT NULL AND d.series_id = (SELECT series_id FROM module_offerings WHERE offering_id = $1::uuid))`, offeringID).Scan(&out.DrawSeed); err != nil {
			return nil, err
		}
		// The result as the draw wrote it: draw_runs keeps the requests, the free places and the moves of the
		// run (the count and the alternatives' titles), so nothing done to the enrolments later changes it.
		won := min(*requests, *places)
		out.DrawResult = &epochsv1.DrawResult{Confirmed: won, Waitlisted: *requests - won, Moved: *moved, MovedTo: movedTo}
	}
	if !out.CanAct {
		return out, nil
	}
	// The students the school admin can add, with the state of each here (a personal offering names only its student).
	// The pool is everyone enrolled today (the picker of several students and its whole-class panel); the candidates are those
	// of them without a place here.
	out.Pool, err = poolOf(ctx, db, offeringID, today, o.Fields.GetEpochId(), o.PersonalStudentId, "", nil)
	if err != nil {
		return nil, err
	}
	for _, x := range out.Pool {
		x.WaitlistPosition = position[x.StudentId]
	}
	for _, x := range out.Pool {
		if x.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
			out.Candidates = append(out.Candidates, x)
		}
	}
	// Where a participant can be moved (slice 2D.3): the school admin moves, and only a released offering has participants to move.
	if out.CanAct && o.Status == epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		out.MoveTargets, err = moveTargets(ctx, db, catalog.Day(now), offeringID, "")
	}
	return out, err
}

// poolOf lists the students enrolled today with the state each holds in the offering (UNSPECIFIED without one); a personal
// offering names only its student, and the list of a class teacher or a coach is limited to her own classes (`classTeacher`, a
// user ID) and her coachees (`coachees`, student IDs; non-nil whenever `classTeacher` is set).
func poolOf(ctx context.Context, db querier, offeringID, today, epochID, personal, classTeacher string, coachees []string) ([]*epochsv1.Candidate, error) {
	rows, err := db.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''), coalesce(en.status, ''), ($5 = '' OR c.class_teacher_user_id IS NOT DISTINCT FROM $5::uuid)
		FROM students st
		JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN epoch_plans pl ON pl.student_id = st.student_id AND pl.epoch_id = $3::uuid
		LEFT JOIN enrolments en ON en.plan_id = pl.plan_id AND en.offering_id = $1::uuid AND en.status NOT IN ('CANCELLED', 'REJECTED')
		WHERE ($4 = '' OR st.student_id = $4::uuid) AND ($5 = '' OR c.class_teacher_user_id = $5::uuid OR st.student_id = ANY($6::uuid[]))
		ORDER BY st.last_name, st.first_name, st.student_id`, offeringID, today, epochID, personal, classTeacher, coachees)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.Candidate, error) {
		var x epochsv1.Candidate
		var state string
		err := r.Scan(&x.StudentId, &x.Name, &x.ClassName, &state, &x.WholeClass)
		x.Status = enrolmentStatuses[state]
		return &x, err
	})
}

// offeringLock is an offering locked for a change by the office.
type offeringLock struct {
	id, epoch, module, title, personal string
	max                                int
	version                            int64
}

// lockOffering locks a released offering and checks the student: NOT_FOUND for an offering that does not
// exist for her (a draft, a personal offering of another student) or a student not enrolled today.
func lockOffering(ctx context.Context, tx pgx.Tx, now time.Time, offeringID, studentID string) (offeringLock, error) {
	l := offeringLock{id: offeringID}
	err := tx.QueryRow(ctx, `
		SELECT o.epoch_id::text, o.module_id::text, m.title || coalesce(' · ' || o.group_label, ''),
		       coalesce(o.personal_for_student_id::text, ''), coalesce(o.max_participants, 0), o.row_version
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.offering_id = $1::uuid AND o.status = 'RELEASED'
		  AND (o.personal_for_student_id IS NULL OR o.personal_for_student_id = $2::uuid)
		FOR UPDATE OF o`, offeringID, studentID).
		Scan(&l.epoch, &l.module, &l.title, &l.personal, &l.max, &l.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, status.Error(codes.NotFound, "offering")
	}
	if err != nil {
		return l, err
	}
	var enrolled bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date)`,
		studentID, catalog.Day(now).Format(time.DateOnly)).Scan(&enrolled); err != nil {
		return l, err
	}
	if !enrolled {
		return l, status.Error(codes.NotFound, "student")
	}
	if err := refuseOtherGrid(ctx, tx, now, offeringID, studentID); err != nil {
		return l, err
	}
	if l.max == 0 {
		return l, status.Error(codes.FailedPrecondition, "not_limited")
	}
	return l, nil
}

// lockForOffice takes the student's plan and then the offering, the lock order of lock.go, and checks both
// as lockOffering does. A missing plan is made only after the check, so an unknown student is NOT_FOUND,
// never a broken reference; a new plan row is the student's own, which only a command making the same plan
// at the same instant waits for (a deadlock there is retried).
func lockForOffice(ctx context.Context, tx pgx.Tx, now time.Time, offeringID, studentID string) (offeringLock, string, error) {
	if _, err := tx.Exec(ctx, `
		SELECT 1 FROM epoch_plans WHERE student_id = $2::uuid
		  AND epoch_id = (SELECT epoch_id FROM module_offerings WHERE offering_id = $1::uuid) FOR UPDATE`, offeringID, studentID); err != nil {
		return offeringLock{}, "", err
	}
	l, err := lockOffering(ctx, tx, now, offeringID, studentID)
	if err != nil {
		return l, "", err
	}
	planID, err := planFor(ctx, tx, now, studentID, l.epoch)
	return l, planID, err
}

// refuseOtherGrid is the one rule of every staff entry on a student's behalf (Enrol, EnrolOverMaximum, AddToWaitlist,
// as the several-at-once panel's *other_grid* skip): an offering of a grid that does not show to the student is
// FAILED_PRECONDITION "other_grid", which names the way forward (unlock the grid for her first, REQ-CUST-ACAD-042),
// never NOT_FOUND: staff see every released offering (ADR-23).
func refuseOtherGrid(ctx context.Context, tx pgx.Tx, now time.Time, offeringID, studentID string) error {
	var sees bool
	if err := tx.QueryRow(ctx, `SELECT student_sees_offering($2::uuid, $1::uuid, $3::date)`, offeringID, studentID,
		catalog.Day(now).Format(time.DateOnly)).Scan(&sees); err != nil {
		return err
	}
	if !sees {
		return status.Error(codes.FailedPrecondition, "other_grid")
	}
	return nil
}

// planFor makes or finds the student's plan for the epoch (a new one takes the target of her latest plan or the lowest band of her level, newTarget).
func planFor(ctx context.Context, tx pgx.Tx, now time.Time, studentID, epochID string) (string, error) {
	// Nearly every call finds the plan: only a new one needs a target.
	var planID string
	err := tx.QueryRow(ctx, `
		UPDATE epoch_plans SET updated_at = $3, row_version = row_version + 1
		WHERE student_id = $1::uuid AND epoch_id = $2::uuid RETURNING plan_id::text`, studentID, epochID, now).Scan(&planID)
	if !errors.Is(err, pgx.ErrNoRows) {
		return planID, err
	}
	t, err := newTarget(ctx, tx, now, studentID, epochID)
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, target_individual, target_level_id, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3::numeric / 10, $4::numeric / 10, $5, NULLIF($6, '')::uuid, $7, $7)
		ON CONFLICT (student_id, epoch_id) DO UPDATE SET updated_at = EXCLUDED.updated_at, row_version = epoch_plans.row_version + 1
		RETURNING plan_id::text`, studentID, epochID, t.lo, t.hi, t.individual, t.level, now).Scan(&planID)
	return planID, err
}

// held locks and reads the student's enrolment in the offering: its ID and state ("" for none).
func held(ctx context.Context, tx pgx.Tx, planID, offeringID string) (id, state string, err error) {
	return heldBy(ctx, tx, planID, offeringID, true)
}

// heldBy reads it, locked or (a preview) not.
func heldBy(ctx context.Context, tx pgx.Tx, planID, offeringID string, lock bool) (id, state string, err error) {
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE"
	}
	err = tx.QueryRow(ctx, `SELECT enrolment_id::text, status FROM enrolments WHERE plan_id = $1::uuid AND offering_id = $2::uuid`+forUpdate,
		planID, offeringID).Scan(&id, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	return id, state, err
}

// confirmed counts the confirmed students of an offering (trials hold no place).
func confirmed(ctx context.Context, tx pgx.Tx, offeringID string) (n int, err error) {
	err = tx.QueryRow(ctx, `SELECT count(*)::integer FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND NOT trial`, offeringID).Scan(&n)
	return n, err
}

// EnrolOverMaximum enrols a student in a full offering with a reason. The school admin and the offering's teachers own
// the rule and enrol at once (UJ-17.S45); the student's coach, who may not override it, sends the same call as a request
// to the offering's teachers (send_request, slice 2D.4; UJ-16.S24), who approve it in the participant list or decline it,
// and the school admin decides it as well.
func (a *AdminService) EnrolOverMaximum(ctx context.Context, req *epochsv1.EnrolOverMaximumRequest) (*epochsv1.EnrolOverMaximumResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) || !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	reason := strings.TrimSpace(req.GetReason())
	if reason == "" || utf8.RuneCountInString(reason) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "reason")
	}
	out := &epochsv1.EnrolOverMaximumResponse{}
	err = a.s.command(ctx, p, req.GetIdempotencyKey(), "EnrolOverMaximum", out, func(tx pgx.Tx, now time.Time) error {
		// Who may do what is settled before anything is locked.
		owner := p.Roles.Has(authz.RoleSchoolAdmin)
		if !owner && p.Roles.Has(authz.RoleTeacher) {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid)`,
				req.GetOfferingId(), p.UserID).Scan(&owner); err != nil {
				return err
			}
		}
		if !owner {
			// Not the owner of the rule: her coach's request goes to the owner; anyone else is refused.
			if !req.GetSendRequest() {
				return status.Error(codes.PermissionDenied, "override")
			}
			if ok, err := actsForStudent(ctx, tx, now, p, req.GetStudentId(), true); err != nil || !ok {
				if err == nil {
					err = status.Error(codes.PermissionDenied, "student")
				}
				return err
			}
		}
		l, planID, err := lockForOffice(ctx, tx, now, req.GetOfferingId(), req.GetStudentId())
		if err != nil {
			return err
		}
		// A place in one epoch of a whole-year series would split the year: the series has one set of places (REQ-CUST-ACAD-047).
		if err := refuseWholeYear(ctx, tx, l.id); err != nil {
			return err
		}
		taken, err := confirmed(ctx, tx, l.id)
		if err != nil {
			return err
		}
		if taken < l.max {
			return status.Error(codes.FailedPrecondition, "not_full")
		}
		enrolment, state, err := held(ctx, tx, planID, l.id)
		if err != nil {
			return err
		}
		if state == Confirmed {
			return status.Error(codes.AlreadyExists, "enrolled")
		}
		if owner {
			if err := a.enrolOver(ctx, tx, p, now, l, planID, enrolment, req.GetStudentId(), reason, nil, taken); err != nil {
				return err
			}
			out.Offering, err = a.roster(ctx, tx, p, now, l.id)
			return err
		}
		// A message of two strings always marshals.
		payload, _ := proto.Marshal(&epochsv1.EnrolOverMaximumRequest{OfferingId: l.id, StudentId: req.GetStudentId()})
		id, _, err := a.s.overrides.Ask(ctx, tx, now, override.New{Kind: KindOverMaximumRequest, Payload: payload, Warnings: []string{WarnCapacity},
			StudentID: req.GetStudentId(), TargetID: l.id, Requester: p.UserID, Reason: reason})
		if err != nil {
			return err
		}
		out.Requested, out.RequestId = true, id
		return nil
	})
	if err != nil {
		return nil, a.s.done("enrolling over the maximum", err)
	}
	if out.Offering, err = a.again(ctx, p, req.GetOfferingId(), out.Offering); err != nil {
		return nil, a.s.done("enrolling over the maximum", err)
	}
	return out, nil
}

// replayOverMaximum runs the stored enrolment as the decider, with her reason (slice 2D.4): the school admin or a teacher
// of the offering.
func (a *AdminService) replayOverMaximum(ctx context.Context, tx pgx.Tx, now time.Time, decider session.Principal, r override.Request, reason string, skip []string) error {
	l, planID, err := lockForOffice(ctx, tx, now, r.TargetID, r.StudentID)
	if err != nil {
		return err
	}
	if err := refuseWholeYear(ctx, tx, l.id); err != nil {
		return err
	}
	taken, err := confirmed(ctx, tx, l.id)
	if err != nil {
		return err
	}
	if taken < l.max {
		// A place was freed meanwhile: the enrolment needs no exception any more, so it is not replayed as one.
		return status.Error(codes.FailedPrecondition, "not_full")
	}
	enrolment, state, err := held(ctx, tx, planID, l.id)
	if err != nil {
		return err
	}
	if state == Confirmed {
		return status.Error(codes.AlreadyExists, "enrolled")
	}
	return a.enrolOver(ctx, tx, decider, now, l, planID, enrolment, r.StudentID, reason, skip, taken)
}

// enrolOver enrols the student in the full offering over its maximum with the reason, audits and tells everyone
// concerned except `skip`.
func (a *AdminService) enrolOver(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, l offeringLock, planID, enrolment, student, reason string, skip []string, taken int) error {
	// The warnings of the pick are kept as the badge: the decider accepts them in the same step.
	e, err := epochOf(ctx, tx, now, l.epoch)
	if err != nil {
		return err
	}
	rules, err := rulesFor(ctx, tx, student, l.module, e, catalog.Day(now))
	if err != nil {
		return err
	}
	clash, err := clashes(ctx, tx, planID, l.id)
	if err != nil {
		return err
	}
	warnings := append(warningsOf(rules, clash, false), WarnCapacity)
	if enrolment == "" {
		_, err = tx.Exec(ctx, `
			INSERT INTO enrolments (plan_id, offering_id, status, warnings, entered_by, override_reason, override_by, override_at, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'CONFIRMED', $3, $4::uuid, $5, $4::uuid, $6, $6, $6)`, planID, l.id, warnings, p.UserID, reason, now)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE enrolments SET status = 'CONFIRMED', warnings = $2, trial = false, student_note = NULL, alternative_offering_id = NULL,
			       draw_position = NULL, cancelled_at = NULL, cancel_reason = NULL, decided_by = NULL, decided_at = NULL,
			       decision_comment = NULL, entered_by = $3::uuid, override_reason = $4,
			       override_by = $3::uuid, override_at = $5, updated_at = $5, row_version = row_version + 1
			WHERE enrolment_id = $1::uuid`, enrolment, warnings, p.UserID, reason, now)
	}
	if err != nil {
		return err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.EnrolledOverMaximum,
		SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: l.id, Field: "offering",
		Before: fmt.Sprintf("%d / %d", taken, l.max), After: fmt.Sprintf("%s (%d / %d)", l.title, taken+1, l.max),
		Reason: reason, Override: true}); err != nil {
		return err
	}
	return a.tell(ctx, tx, p, now, student, outcomeOver, l, skip...)
}

// clashes tells whether another active enrolment of the plan overlaps the offering in real time.
func clashes(ctx context.Context, tx pgx.Tx, planID, offeringID string) (bool, error) {
	active, err := activeChoices(ctx, tx, planID)
	if err != nil {
		return false, err
	}
	me, err := choiceOf(ctx, tx, offeringID)
	if err != nil {
		return false, err
	}
	busy, err := selfBusy(ctx, tx, planID)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(busy, me.takes) || slices.ContainsFunc(active, func(m choice) bool {
		return m.offeringID != offeringID && m.takes(me) && (m.status == Pending || m.status == Requested || m.status == Confirmed)
	}), nil
}

// AddToWaitlist puts a student at the end of the waitlist of a drawn offering.
func (a *AdminService) AddToWaitlist(ctx context.Context, req *epochsv1.AddToWaitlistRequest) (*epochsv1.AddToWaitlistResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forAdmin(p); err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) || !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	out := &epochsv1.AddToWaitlistResponse{}
	err = a.s.command(ctx, p, req.GetIdempotencyKey(), "AddToWaitlist", out, func(tx pgx.Tx, now time.Time) error {
		l, planID, err := lockForOffice(ctx, tx, now, req.GetOfferingId(), req.GetStudentId())
		if err != nil {
			return err
		}
		if err := refuseWholeYear(ctx, tx, l.id); err != nil {
			return err
		}
		// Before anybody stands on its waitlist an offering keeps who has priority there.
		if _, err := offerings.SettlePriority(ctx, tx, now, l.id); err != nil {
			return err
		}
		ran, err := decided(ctx, tx, l.id, now)
		if err != nil {
			return err
		}
		var last int
		if err := tx.QueryRow(ctx, `
			SELECT coalesce((SELECT max(draw_position) FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED'), 0)`, l.id).Scan(&last); err != nil {
			return err
		}
		if !ran {
			return status.Error(codes.FailedPrecondition, "not_drawn")
		}
		// A free place goes to the next accepted enrolment; only a full offering has a waitlist.
		var max, taken int
		if err := tx.QueryRow(ctx, `
			SELECT coalesce(o.max_participants, 0),
			       (SELECT count(*) FROM enrolments c WHERE c.offering_id = o.offering_id AND c.status = 'CONFIRMED' AND NOT c.trial)::integer
			FROM module_offerings o WHERE o.offering_id = $1::uuid`, l.id).Scan(&max, &taken); err != nil {
			return err
		}
		if taken < max {
			return status.Error(codes.FailedPrecondition, "not_full")
		}
		enrolment, state, err := held(ctx, tx, planID, l.id)
		if err != nil {
			return err
		}
		if state != "" && state != Cancelled && state != "REJECTED" {
			return status.Error(codes.AlreadyExists, "enrolled")
		}
		if enrolment == "" {
			_, err = tx.Exec(ctx, `
				INSERT INTO enrolments (plan_id, offering_id, status, warnings, draw_position, entered_by, created_at, updated_at)
				VALUES ($1::uuid, $2::uuid, 'WAITLISTED', '{}', $3, $4::uuid, $5, $5)`, planID, l.id, last+1, p.UserID, now)
		} else {
			_, err = tx.Exec(ctx, `
				UPDATE enrolments SET status = 'WAITLISTED', warnings = '{}', trial = false, student_note = NULL, alternative_offering_id = NULL,
				       draw_position = $2, cancelled_at = NULL, cancel_reason = NULL, decided_by = NULL, decided_at = NULL,
				       decision_comment = NULL, override_reason = NULL, override_by = NULL, override_at = NULL,
				       entered_by = $3::uuid, updated_at = $4, draw_run_id = NULL,
				       row_version = row_version + 1
				WHERE enrolment_id = $1::uuid`, enrolment, last+1, p.UserID, now)
		}
		if err != nil {
			return err
		}
		if err := a.tell(ctx, tx, p, now, req.GetStudentId(), outcomeWaitlist, l); err != nil {
			return err
		}
		out.Offering, err = a.roster(ctx, tx, p, now, l.id)
		return err
	})
	if err != nil {
		return nil, a.s.done("adding to the waitlist", err)
	}
	if out.Offering, err = a.again(ctx, p, req.GetOfferingId(), out.Offering); err != nil {
		return nil, a.s.done("adding to the waitlist", err)
	}
	return out, nil
}

// tell writes the notice of the office's enrolment to everyone concerned (the student, her guardians
// with custody or academic view, her coach, the offering's teachers; never the actor) and sends the
// offering's live event to everyone who sees it.
func (a *AdminService) tell(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, outcome string, l offeringLock, skip ...string) error {
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid`, l.id)
	if err != nil {
		return err
	}
	teachers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	quiet, err := a.s.quietFamily(ctx, tx, now, student, l.id)
	if err != nil {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindStaffEnrolment, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: l.id,
		Params: notify.Params{Before: outcome, After: l.title}}, without(append(circle, teachers...), append(skip, quiet...))...); err != nil {
		return err
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	// The office's counts of plans (the dashboard, the person page) follow the entry like every other plan change.
	if err := officeFollows(ctx, tx, now, student); err != nil {
		return err
	}
	return offeringChanged(ctx, tx, now, l.id, l.module, l.epoch, l.personal, l.version)
}

// PlanFor makes or finds the student's plan for the epoch (slice 2F.4: a goal written before any module was chosen makes a draft plan).
func PlanFor(ctx context.Context, tx pgx.Tx, now time.Time, studentID, epochID string) (string, error) {
	return planFor(ctx, tx, now, studentID, epochID)
}
