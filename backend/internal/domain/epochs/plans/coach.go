package plans

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// CoachService (slice 2C.1; REQ-CUST-ACAD-008, REQ-CUST-GOV-021; UJ-16.S2, S3, S4, E4; DATA-MODEL §4,
// "Plan states", "Workload"; PROFILES §3, "Confirm an epoch plan, send it back, set the target band"): the
// coach lists her coachees with the state of the plan and the workload against the band, reads one plan,
// confirms it (below the school's minimum only with a reason: the override of ADR-23), sends it back with
// a note and sets the target band. Her coachees are the students whose coach she is (the class teacher
// when a student has none); the school admin may act for any student. Everyone else, and a teacher for
// another teacher's student, is PERMISSION_DENIED. The student, her guardians with custody or academic
// view and, when the school admin acted, the coach are told in the same transaction.

// The notices of the coach's decisions (subject the student, Params.Before the epoch's number).
const (
	KindPlanConfirmed = "epochs.plan_confirmed"
	KindPlanReturned  = "epochs.plan_returned"
	// KindPlanBand: before and after are the band as "min-max" in tenths of a WS ("220-240"), from is the number of the epoch it holds from.
	KindPlanBand = "epochs.plan_band"
	// KindPlanBandOwn: the same for a change to an individual target (*Eigene Vorgabe*, slice 2D.25).
	KindPlanBandOwn = "epochs.plan_band_individual"
)

// WarnWorkloadLow is the soft rule of a plan below the school's minimum.
const WarnWorkloadLow = "WORKLOAD_LOW"

// CoachService implements CoachService.
type CoachService struct {
	epochsv1.UnimplementedCoachServiceServer
	s *Service
}

// NewCoachService returns the service; it shares the planner's database, clock and command store.
func NewCoachService(s *Service) *CoachService { return &CoachService{s: s} }

// coachee checks that the caller may act for the student: her coachee, or the caller is the school
// admin. It returns the student's name and class. day is the day of her enrolment: today, or see readingDay.
func (c *CoachService) coachee(ctx context.Context, db people.Querier, p session.Principal, day, now time.Time, student string) (name, class string, err error) {
	if !isUUID(student) {
		return "", "", status.Error(codes.InvalidArgument, "student_id")
	}
	var coach *string
	err = db.QueryRow(ctx, `
		SELECT st.first_name || ' ' || st.last_name, c.name, coalesce(se.coach_user_id, c.class_teacher_user_id)::text
		FROM students st JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		JOIN classes c ON c.class_id = se.class_id WHERE st.student_id = $1::uuid`,
		student, day.Format(time.DateOnly)).Scan(&name, &class, &coach)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", status.Error(codes.PermissionDenied, "coachee")
	}
	if err != nil {
		return "", "", err
	}
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		ok, err := asCoachAt(ctx, db, day, now, student, p.UserID)
		if err != nil {
			return "", "", err
		}
		if coach == nil || !ok {
			return "", "", status.Error(codes.PermissionDenied, "coachee")
		}
	}
	return name, class, nil
}

// readingDay is the day whose coach reads the plans of an epoch: today, or in the summer, when nobody is enrolled, the last day of the school
// year for an epoch that has begun (catalog.SchoolDay, slice 2F.10): the coach tells the parents of the last epoch then. Nothing is
// changed on that day: the plans of the past school year are read-only, except for what a teacher reported (removeReported).
func (c *CoachService) readingDay(ctx context.Context, now time.Time, e catalog.Epoch) (time.Time, error) {
	day, err := catalog.SchoolDay(ctx, c.s.pool, catalog.Day(now))
	if err != nil || e.First.After(day) {
		return catalog.Day(now), err
	}
	return day, nil
}

// ListCoachees lists the caller's coachees with the state of their plan for an epoch.
func (c *CoachService) ListCoachees(ctx context.Context, req *epochsv1.ListCoacheesRequest) (*epochsv1.ListCoacheesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := c.s.clock.Now()
	e, err := epochByID(ctx, c.s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, c.s.done("finding the epoch", err)
	}
	out := &epochsv1.ListCoacheesResponse{Epoch: catalog.EpochProto(e, now)}
	if out.Epochs, err = epochChoices(ctx, c.s.pool, now); err != nil {
		return nil, c.s.done("listing the epochs", err)
	}
	// Each list holds only the students authz lets her act for as their coach today (authz.Relations.CoachOf); in the summer, for an
	// epoch that has begun, those at the end of the school year (readingDay).
	day, err := c.readingDay(ctx, now, e)
	if err != nil {
		return nil, c.s.done("finding the school year", err)
	}
	ids, err := coacheeIDsAt(ctx, c.s.pool, day, now, p.UserID)
	if err != nil {
		return nil, c.s.done("listing the coachees", err)
	}
	allowed := func(list []*epochsv1.Coachee) []*epochsv1.Coachee {
		return slices.DeleteFunc(list, func(x *epochsv1.Coachee) bool { _, ok := slices.BinarySearch(ids, x.StudentId); return !ok })
	}
	if out.Coachees, err = c.coacheesOf(ctx, p.UserID, e.ID, day); err != nil {
		return nil, c.s.done("listing the coachees", err)
	}
	out.Coachees = allowed(out.Coachees)
	// The coaches she stands in for today, each with the coach's coachees (slice 2D.19).
	rows, err := c.s.pool.Query(ctx, `
		SELECT d.coach_user_id::text, u.first_name || ' ' || u.last_name, upper(d.period) - 1
		FROM coach_deputies d JOIN users u ON u.user_id = d.coach_user_id
		WHERE d.deputy_user_id = $1::uuid AND d.period @> $2::date
		ORDER BY u.last_name, u.first_name, u.user_id`, p.UserID, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return nil, c.s.done("listing the deputies", err)
	}
	type standIn struct {
		coach, name string
		last        time.Time
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (standIn, error) {
		var x standIn
		return x, r.Scan(&x.coach, &x.name, &x.last)
	})
	if err != nil {
		return nil, c.s.done("listing the deputies", err)
	}
	for _, x := range list {
		d := &epochsv1.DeputyCoachees{CoachUserId: x.coach, CoachName: x.name, LastDay: catalog.DateProto(x.last)}
		if d.Coachees, err = c.coacheesOf(ctx, x.coach, e.ID, day); err != nil {
			return nil, c.s.done("listing the coachees", err)
		}
		d.Coachees = allowed(d.Coachees)
		out.DeputyFor = append(out.DeputyFor, d)
	}
	return out, nil
}

// coacheesOf lists the coach's coachees of today with the state of their plan for the epoch.
func (c *CoachService) coacheesOf(ctx context.Context, coach, epoch string, now time.Time) ([]*epochsv1.Coachee, error) {
	own, err := catalog.AllLevelBands(ctx, c.s.pool)
	if err != nil {
		return nil, err
	}
	rows, err := c.s.pool.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, c.name, coalesce(pl.state, 'DRAFT'),
		       coalesce((SELECT count(*) FROM enrolments en WHERE en.plan_id = pl.plan_id AND en.status NOT IN ('CANCELLED', 'REJECTED')), 0)::integer,
		       coalesce((SELECT sum((o.workload_ws * 10)::integer) FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id
		                 JOIN modules m ON m.module_id = o.module_id AND NOT m.excluded_from_evaluation
		                 WHERE en.plan_id = pl.plan_id AND en.status IN ('REQUESTED', 'CONFIRMED') AND NOT en.trial), 0)::integer
		       + coalesce((SELECT sum((sm.workload_ws * 10)::integer) FROM self_modules sm
		                   WHERE sm.student_id = st.student_id AND sm.epoch_id = $2::uuid AND sm.state = 'APPROVED'), 0)::integer,
		       pl.target_min_ws * 10, pl.target_max_ws * 10, coalesce(pl.returned_at IS NOT NULL AND pl.state = 'DRAFT', false),
		       coalesce((SELECT count(*) FROM enrolments en WHERE en.plan_id = pl.plan_id AND en.status = 'PENDING'), 0)::integer,
		       coalesce(pl.override_reason IS NOT NULL, false), coalesce(pl.target_individual, false),
		       student_level_in_epoch(st.student_id, $2::uuid, $3::date)::text
		FROM student_enrollments se JOIN students st ON st.student_id = se.student_id JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN epoch_plans pl ON pl.student_id = st.student_id AND pl.epoch_id = $2::uuid
		WHERE se.active_period @> $3::date AND coalesce(se.coach_user_id, c.class_teacher_user_id) = $1::uuid
		ORDER BY st.last_name, st.first_name, st.student_id`, coach, epoch, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	var out []*epochsv1.Coachee
	defer rows.Close()
	for rows.Next() {
		var x epochsv1.Coachee
		var state string
		var active int
		var lo, hi *int32
		var level *string
		if err := rows.Scan(&x.StudentId, &x.Name, &x.ClassName, &state, &active, &x.TotalTenths, &lo, &hi, &x.Returned,
			&x.OpenDecisions, &x.Override, &x.TargetIndividual, &level); err != nil {
			return nil, err
		}
		x.State, x.HasPlan = planStates[state], active > 0
		var bands []settings.Band
		if level != nil {
			bands = own[*level]
		}
		if len(bands) == 0 {
			bands = catalog.DefaultBands()
		}
		x.Bands = bandProtos(bands)
		if lo != nil {
			x.TargetMinTenths, x.TargetMaxTenths = *lo, *hi
			// A target that equals a band of her level is that band, whatever the flag says.
			x.TargetIndividual = x.TargetIndividual && bandIndexOf(x.Bands, *lo, *hi) == 0
		} else {
			// The one query per coachee without a plan reads the target a new plan would get.
			t, err := newTarget(ctx, c.s.pool, now, x.StudentId, epoch)
			if err != nil {
				return nil, err
			}
			x.TargetMinTenths, x.TargetMaxTenths, x.TargetIndividual = int32(t.lo), int32(t.hi), t.individual
		}
		x.MinimumTenths = int32(lowestBand(bands).From)
		if x.TargetIndividual {
			x.MinimumTenths = x.TargetMinTenths
		}
		x.BelowMinimum = x.HasPlan && x.TotalTenths < x.MinimumTenths
		out = append(out, &x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, c.coachingOf(ctx, now, out)
}

// coachingOf fills the grid of each coachee, whether it takes appointments and whether she has no coaching yet (slice 2F.9e, REQ-CUST-ACAD-054): her grid takes
// appointments and none of them has a day from the current week on.
func (c *CoachService) coachingOf(ctx context.Context, now time.Time, list []*epochsv1.Coachee) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	for i, x := range list {
		ids[i] = x.StudentId
	}
	today := catalog.Day(now)
	rows, err := c.s.pool.Query(ctx, `
		SELECT s.student_id::text, g::text, coalesce((SELECT enabled FROM coaching_grid_settings WHERE grid_id = g), false)
		FROM students s CROSS JOIN LATERAL (SELECT student_week_grid_id(s.student_id, $2::date) AS g) x WHERE s.student_id = ANY($1::uuid[])`,
		ids, today.Format(time.DateOnly))
	if err != nil {
		return err
	}
	type facts struct {
		grid string
		on   bool
	}
	grids := map[string]facts{}
	var id string
	var f facts
	if _, err := pgx.ForEachRow(rows, []any{&id, &f.grid, &f.on}, func() error { grids[id] = f; return nil }); err != nil {
		return err
	}
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	held, err := loadAppts(ctx, c.s.pool, `coalesce(a.last_day, (SELECT upper(y.period) - 1 FROM academic_years y WHERE y.period @> a.first_day), a.first_day) >= $1::date
		AND EXISTS (SELECT 1 FROM coaching_appointment_students x WHERE x.appointment_id = a.appointment_id AND x.student_id = ANY($2::uuid[]))`,
		false, monday.Format(time.DateOnly), ids)
	if err != nil {
		return err
	}
	off, err := holidays(ctx, c.s.pool)
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for _, a := range held {
		if slices.ContainsFunc(a.days(off), func(d time.Time) bool { return !d.Before(monday) }) {
			for _, s := range a.students {
				has[s] = true
			}
		}
	}
	for _, x := range list {
		x.GridId, x.CoachingEnabled = grids[x.StudentId].grid, grids[x.StudentId].on
		x.CoachingMissing = grids[x.StudentId].on && !has[x.StudentId]
	}
	return nil
}

// GetCoacheePlan reads one coachee's plan as a week.
func (c *CoachService) GetCoacheePlan(ctx context.Context, req *epochsv1.GetCoacheePlanRequest) (*epochsv1.GetCoacheePlanResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := c.s.clock.Now()
	e, err := epochByID(ctx, c.s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, c.s.done("finding the epoch", err)
	}
	day, err := c.readingDay(ctx, now, e)
	if err != nil {
		return nil, c.s.done("finding the school year", err)
	}
	if _, _, err := c.coachee(ctx, c.s.pool, p, day, now, req.GetStudentId()); err != nil {
		return nil, c.s.done("finding the coachee", err)
	}
	coaching, err := c.s.coachingSeen(ctx, p, now, req.GetStudentId(), e)
	if err != nil {
		return nil, c.s.done("reading the coaching appointments", err)
	}
	out, err := planView(ctx, c.s.pool, now, req.GetStudentId(), e, coaching)
	if err != nil {
		return nil, c.s.done("reading the plan", err)
	}
	if err := c.s.hintHalfDays(ctx, c.s.pool, now, p.UserID, out.Plan, e); err != nil {
		return nil, c.s.done("reading the half-days", err)
	}
	if !out.ReadOnly {
		if out.GridUnlocks, err = gridUnlocksOf(ctx, c.s.pool, now, req.GetStudentId(), e, true); err != nil {
			return nil, c.s.done("reading the grid unlocks", err)
		}
		if out.LastYearTarget, err = lastYearTarget(ctx, c.s.pool, req.GetStudentId(), e.ID, out.Plan); err != nil {
			return nil, c.s.done("reading the target of the year before", err)
		}
	}
	// What a teacher asked with *Bitte abmelden* in this plan, for the coach's *Abmelden* (slice 2F.9); never part of what the family reads.
	removals, err := removalsOf(ctx, c.s.pool, []string{req.GetStudentId()})
	if err != nil {
		return nil, c.s.done("reading the removal requests", err)
	}
	for _, r := range removals {
		out.RemovalRequests = append(out.RemovalRequests, &epochsv1.RemovalRequest{EnrolmentId: r.enrolment, TeacherName: r.teacher, Comment: r.comment})
	}
	return out, nil
}

// planView is the coach's view of a student's plan of an epoch of any school year (slice 2C.1, 2D.9;
// REQ-CUST-ACAD-009, -040): her name, the class of her enrolment in the epoch's school year, her coach of today,
// her week grid with the released offerings she sees (her personal ones included), the plan, the bands and
// whether it takes actions: a plan of an earlier or later school year is read-only (only the current school
// year is changed, PROTO §3 PlanService). The appointments are those the reader sees; they may need an extra window of the grid.
func planView(ctx context.Context, db catalog.DB, now time.Time, student string, e catalog.Epoch, coaching []*epochsv1.CoachingAppointment) (*epochsv1.GetCoacheePlanResponse, error) {
	out := &epochsv1.GetCoacheePlanResponse{StudentId: student,
		Grid: &epochsv1.GetWeekGridResponse{StudentId: student, Epoch: catalog.EpochProto(e, now)}}
	who, err := namesIn(ctx, db, e, student)
	if err != nil {
		return nil, err
	}
	if len(who) != 1 {
		return nil, pgx.ErrNoRows
	}
	for _, x := range who {
		out.Name, out.FirstName, out.ClassName = x.name, x.first, x.class
	}
	if out.CoachName, err = coachNameOf(ctx, db, student, now); err != nil {
		return nil, err
	}
	year, ok, err := catalog.YearOf(ctx, db, catalog.Day(now))
	if err != nil {
		return nil, err
	}
	out.ReadOnly = !ok || year.ID != e.YearID
	// Her level of today and how she has it (slice 2D.15), and the one of this epoch when it differs; nil while she is not enrolled.
	if out.Level, err = levelIn(ctx, db, now, student, e.ID); err != nil {
		return nil, err
	}
	// The grids unlocked for her in the school year of the epoch (slice 2D.13); the choice is added for the coach and the school admin.
	if out.GridUnlocks, err = gridUnlocksOf(ctx, db, now, student, e, false); err != nil {
		return nil, err
	}
	if err = drawStudentGrid(ctx, db, now, out.Grid, student, e, coaching); err != nil {
		return nil, err
	}
	if out.Plan, err = planOf(ctx, db, now, student, e.ID); err != nil {
		return nil, err
	}
	var lowest int32
	if out.Bands, lowest, err = bandsOf(ctx, db, now, student, e.ID); err != nil {
		return nil, err
	}
	out.MinimumTenths = minimumOf(out.Plan, lowest)
	out.Band = 0
	if !out.Plan.TargetIndividual {
		out.Band = bandIndex(out.Bands, out.Plan)
	}
	out.HasPlan = len(out.Plan.Enrolments) > 0
	return out, nil
}

// named is a student as the plan of an epoch names her.
type named struct{ name, first, class string }

// namesIn reads the names of the students with the class of the epoch's school year: the enrolment that overlaps that year, the latest first;
// without one the latest enrolment.
func namesIn(ctx context.Context, db catalog.DB, e catalog.Epoch, students ...string) (map[string]named, error) {
	rows, err := db.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, st.first_name, coalesce(c.name, '')
		FROM students st
		LEFT JOIN LATERAL (SELECT se.class_id FROM student_enrollments se JOIN academic_years y ON y.academic_year_id = $2::uuid
		                   WHERE se.student_id = st.student_id
		                   ORDER BY (se.active_period && y.period) DESC, lower(se.active_period) DESC LIMIT 1) se ON true
		LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE st.student_id = ANY($1::uuid[])`, students, e.YearID)
	if err != nil {
		return nil, err
	}
	out := map[string]named{}
	var id string
	var n named
	_, err = pgx.ForEachRow(rows, []any{&id, &n.name, &n.first, &n.class}, func() error { out[id] = n; return nil })
	return out, err
}

// epochChoices lists every epoch of every school year for the coach's epoch choice: the current school year
// first (the one that holds today, else the next one), then the later ones, then the earlier ones, latest first.
func epochChoices(ctx context.Context, db catalog.DB, now time.Time) ([]*epochsv1.EpochChoice, error) {
	years, err := catalog.Years(ctx, db)
	if err != nil {
		return nil, err
	}
	current, ok, err := catalog.YearOf(ctx, db, catalog.Day(now))
	if err != nil {
		return nil, err
	}
	at := len(years)
	for i, y := range years {
		if ok && y.ID == current.ID {
			at = i
		}
	}
	order := []catalog.Year{}
	if at < len(years) {
		order = append(order, years[at:]...)
	}
	for i := min(at, len(years)) - 1; i >= 0; i-- {
		order = append(order, years[i])
	}
	var out []*epochsv1.EpochChoice
	for _, y := range order {
		list, err := catalog.List(ctx, db, y.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range list {
			out = append(out, &epochsv1.EpochChoice{Epoch: catalog.EpochProto(e, now), YearFirstDay: catalog.DateProto(y.First),
				YearLastDay: catalog.DateProto(y.Last), CurrentYear: ok && y.ID == current.ID})
		}
	}
	return out, nil
}

// bandIndex is the number (1–3) of the band of her level the plan holds, 0 for none.
func bandIndex(bands []*epochsv1.Band, plan *epochsv1.Plan) int32 {
	return bandIndexOf(bands, plan.TargetMinTenths, plan.TargetMaxTenths)
}

// bandIndexOf is the number of the band with these values, 0 for none.
func bandIndexOf(bands []*epochsv1.Band, lo, hi int32) int32 {
	for _, b := range bands {
		if b.MinTenths == lo && b.MaxTenths == hi {
			return b.Index
		}
	}
	return 0
}

// lockedPlan locks the plan of the student for the epoch: its ID, state and the number of the epoch.
func lockedPlan(ctx context.Context, tx pgx.Tx, student, epoch string) (id, state string, err error) {
	err = tx.QueryRow(ctx, `SELECT plan_id::text, state FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid FOR UPDATE`,
		student, epoch).Scan(&id, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", status.Error(codes.FailedPrecondition, "not_submitted")
	}
	return id, state, err
}

// ConfirmPlan confirms a submitted plan.
func (c *CoachService) ConfirmPlan(ctx context.Context, req *epochsv1.ConfirmPlanRequest) (*epochsv1.ConfirmPlanResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	if utf8.RuneCountInString(reason) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	}
	note := strings.TrimSpace(req.GetNote())
	if utf8.RuneCountInString(note) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "note")
	}
	out := &epochsv1.ConfirmPlanResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "ConfirmPlan", out, func(tx pgx.Tx, now time.Time) error {
		if _, _, err := c.coachee(ctx, tx, p, catalog.Day(now), now, req.GetStudentId()); err != nil {
			return err
		}
		e, err := epochOf(ctx, tx, now, req.GetEpochId())
		if err != nil {
			return err
		}
		planID, state, err := lockedPlan(ctx, tx, req.GetStudentId(), e.ID)
		if err != nil {
			return err
		}
		if state != "SUBMITTED" {
			return status.Error(codes.FailedPrecondition, "not_submitted")
		}
		plan, err := planOf(ctx, tx, now, req.GetStudentId(), e.ID)
		if err != nil {
			return err
		}
		_, lowest, err := bandsOf(ctx, tx, now, req.GetStudentId(), e.ID)
		if err != nil {
			return err
		}
		minimum := minimumOf(plan, lowest)
		low := plan.TotalTenths < minimum
		if low && reason == "" {
			return status.Error(codes.FailedPrecondition, "workload_low")
		}
		if low {
			_, err = tx.Exec(ctx, `
				UPDATE epoch_plans SET state = 'CONFIRMED', confirmed_by = $2::uuid, confirmed_at = $3, coach_note = NULLIF($5, ''), returned_by = NULL,
				       returned_at = NULL, override_reason = $4, override_by = $2::uuid, override_at = $3, updated_at = $3, row_version = row_version + 1
				WHERE plan_id = $1::uuid`, planID, p.UserID, now, reason, note)
		} else {
			_, err = tx.Exec(ctx, `
				UPDATE epoch_plans SET state = 'CONFIRMED', confirmed_by = $2::uuid, confirmed_at = $3, coach_note = NULLIF($4, ''), returned_by = NULL,
				       returned_at = NULL, override_reason = NULL, override_by = NULL, override_at = NULL, updated_at = $3, row_version = row_version + 1
				WHERE plan_id = $1::uuid`, planID, p.UserID, now, note)
		}
		if err != nil {
			return err
		}
		if low {
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.PlanConfirmedOverride,
				SubjectKind: audit.KindStudent, SubjectID: req.GetStudentId(), RelatedID: planID, Field: WarnWorkloadLow,
				Before: tenthsText(plan.TotalTenths), After: tenthsText(minimum), Reason: reason, Override: true}); err != nil {
				return err
			}
		}
		if err := c.tell(ctx, tx, p, now, req.GetStudentId(), notify.Notice{Kind: KindPlanConfirmed, Params: notify.Params{Before: strconv.Itoa(e.Number), Message: note}}); err != nil {
			return err
		}
		out.Plan, err = c.s.answer(ctx, tx, now, p.UserID, req.GetStudentId(), e.ID)
		return err
	})
	if err != nil {
		return nil, c.s.done("confirming a plan", err)
	}
	return out, nil
}

// ReturnPlan sends a submitted or confirmed plan back with a note.
func (c *CoachService) ReturnPlan(ctx context.Context, req *epochsv1.ReturnPlanRequest) (*epochsv1.ReturnPlanResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	note := strings.TrimSpace(req.GetNote())
	if note == "" || utf8.RuneCountInString(note) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "note")
	}
	out := &epochsv1.ReturnPlanResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "ReturnPlan", out, func(tx pgx.Tx, now time.Time) error {
		if _, _, err := c.coachee(ctx, tx, p, catalog.Day(now), now, req.GetStudentId()); err != nil {
			return err
		}
		e, err := epochOf(ctx, tx, now, req.GetEpochId())
		if err != nil {
			return err
		}
		planID, state, err := lockedPlan(ctx, tx, req.GetStudentId(), e.ID)
		if err != nil {
			return err
		}
		if state == "DRAFT" {
			return status.Error(codes.FailedPrecondition, "not_submitted")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE epoch_plans SET state = 'DRAFT', submitted_at = NULL, confirmed_by = NULL, confirmed_at = NULL, override_reason = NULL,
			       override_by = NULL, override_at = NULL, coach_note = $2, returned_by = $3::uuid, returned_at = $4, updated_at = $4,
			       row_version = row_version + 1
			WHERE plan_id = $1::uuid`, planID, note, p.UserID, now); err != nil {
			return err
		}
		if err := c.tell(ctx, tx, p, now, req.GetStudentId(), notify.Notice{Kind: KindPlanReturned,
			Params: notify.Params{Before: strconv.Itoa(e.Number), Message: note}}); err != nil {
			return err
		}
		out.Plan, err = c.s.answer(ctx, tx, now, p.UserID, req.GetStudentId(), e.ID)
		return err
	})
	if err != nil {
		return nil, c.s.done("returning a plan", err)
	}
	return out, nil
}

// maxTarget is the highest value of a target: 99.9 WS, what numeric(3,1) holds.
const maxTarget = 999

// SetTargetBand sets the target of a plan, and of the plans of the later epochs of the school year, to one of the bands of the student's level
// or to an individual target.
func (c *CoachService) SetTargetBand(ctx context.Context, req *epochsv1.SetTargetBandRequest) (*epochsv1.SetTargetBandResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	own := req.GetTarget()
	if (req.GetBand() != 0) == (own != nil) {
		return nil, status.Error(codes.InvalidArgument, "band")
	}
	if own != nil && (own.GetFromTenths() <= 0 || own.GetToTenths() < own.GetFromTenths() || own.GetToTenths() > maxTarget) {
		return nil, status.Error(codes.InvalidArgument, "target")
	}
	out := &epochsv1.SetTargetBandResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "SetTargetBand", out, func(tx pgx.Tx, now time.Time) error {
		if _, _, err := c.coachee(ctx, tx, p, catalog.Day(now), now, req.GetStudentId()); err != nil {
			return err
		}
		e, err := epochOf(ctx, tx, now, req.GetEpochId())
		if err != nil {
			return err
		}
		if e.Last.Before(catalog.Day(now)) {
			return status.Error(codes.FailedPrecondition, "epoch_over")
		}
		level, err := levelOf(ctx, tx, now, req.GetStudentId(), e.ID)
		if err != nil {
			return err
		}
		bands, _, err := bandsOfLevel(ctx, tx, level)
		if err != nil {
			return err
		}
		lo, hi, individual := int32(0), int32(0), false
		if own != nil {
			lo, hi = own.GetFromTenths(), own.GetToTenths()
			individual = bandIndexOf(bands, lo, hi) == 0
		} else {
			if req.GetBand() < 1 || int(req.GetBand()) > len(bands) {
				return status.Error(codes.InvalidArgument, "band")
			}
			lo, hi = bands[req.GetBand()-1].MinTenths, bands[req.GetBand()-1].MaxTenths
		}
		planID, err := planFor(ctx, tx, now, req.GetStudentId(), e.ID)
		if err != nil {
			return err
		}
		from, was, err := targetFrom(ctx, tx, now, req.GetStudentId(), e.ID, target{lo: int(lo), hi: int(hi), individual: individual, level: level})
		if err != nil {
			return err
		}
		before, err := planOf(ctx, tx, now, req.GetStudentId(), e.ID)
		if err != nil {
			return err
		}
		if before.TargetMinTenths != lo || before.TargetMaxTenths != hi || before.TargetIndividual != individual {
			if _, err := tx.Exec(ctx, `
				UPDATE epoch_plans SET target_min_ws = $2::numeric / 10, target_max_ws = $3::numeric / 10, target_individual = $4,
				       target_level_id = NULLIF($5, '')::uuid, updated_at = $6, row_version = row_version + 1
				WHERE plan_id = $1::uuid`, planID, lo, hi, individual, level, now); err != nil {
				return err
			}
			from, was = e.Number, target{lo: int(before.TargetMinTenths), hi: int(before.TargetMaxTenths)}
		}
		// One notice, from the first epoch that changes.
		if from > 0 {
			kind := KindPlanBand
			if individual {
				kind = KindPlanBandOwn
			}
			if err := c.tell(ctx, tx, p, now, req.GetStudentId(), notify.Notice{Kind: kind, Params: notify.Params{
				Before: fmt.Sprintf("%d-%d", was.lo, was.hi), After: fmt.Sprintf("%d-%d", lo, hi), From: strconv.Itoa(from)}}); err != nil {
				return err
			}
		}
		out.Plan, err = c.s.answer(ctx, tx, now, p.UserID, req.GetStudentId(), e.ID)
		return err
	})
	if err != nil {
		return nil, c.s.done("setting the target band", err)
	}
	return out, nil
}

// tell writes the notice to the student's circle (herself, her guardians with custody or academic view,
// her coach; never the actor) and sends the live event to them and the office.
func (c *CoachService) tell(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student string, n notify.Notice) error {
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	n.SubjectKind, n.SubjectID = notify.SubjectStudent, student
	b := notify.NewBatch(p.UserID, now)
	if _, err := b.Add(ctx, tx, n, circle...); err != nil {
		return err
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, u := range circle {
		scopes = append(scopes, events.UserScope(u))
	}
	return planChanged(ctx, tx, now, scopes, student)
}

// tenthsText is a value in tenths of a WS as a plain number: "145" is "14.5", "160" is "16".
func tenthsText(v int32) string {
	if v%10 == 0 {
		return strconv.Itoa(int(v / 10))
	}
	return fmt.Sprintf("%d.%d", v/10, v%10)
}

// bandText is a stored band ("220-240") as the reader writes it: "22–24", "28" for a fixed value.
func bandText(l i18n.Locale, stored string) string {
	lo, hi, ok := strings.Cut(stored, "-")
	a, errA := strconv.Atoi(lo)
	b, errB := strconv.Atoi(hi)
	if !ok || errA != nil || errB != nil {
		return stored
	}
	text := func(v int) string {
		s := tenthsText(int32(v))
		if l != "en" {
			s = strings.Replace(s, ".", ",", 1)
		}
		return s
	}
	if a == b {
		return text(a)
	}
	return text(a) + "–" + text(b)
}

// CoachRenderers are the texts of the coach's three notices in the notification list: about a student,
// listed only while the reader may see her. A family reads the child's first name.
func CoachRenderers() map[string]notify.Renderer {
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlan, nil), Link: "/"}
			if v.Student == nil {
				return t
			}
			name := v.Student.Name()
			if v.Student.Sight.Own || v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			if key == i18n.NoticePlanConfirmed {
				// The plan it is about: the epoch, and for a guardian the child.
				t.Link = "/?epoch=" + v.Params.Before
				if !v.Student.Sight.Own {
					t.Link += "&student=" + v.Student.ID
				}
			}
			if v.Params.From != "" {
				name = i18n.T(l, i18n.NoticePlanBandFrom, map[string]string{"student": name, "epoch": v.Params.From})
			}
			k := key
			if k == i18n.NoticePlanConfirmed && v.Params.Message != "" {
				k = i18n.NoticePlanConfirmedNote
			}
			t.What = i18n.T(l, k, map[string]string{"student": name, "epoch": v.Params.Before, "note": v.Params.Message,
				"before": bandText(l, v.Params.Before), "after": bandText(l, v.Params.After)})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindPlanConfirmed: text(i18n.NoticePlanConfirmed),
		KindPlanReturned:  text(i18n.NoticePlanReturned),
		KindPlanBand:      text(i18n.NoticePlanBand),
		KindPlanBandOwn:   text(i18n.NoticePlanBandOwn),
	}
}
