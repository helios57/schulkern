package plans

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// TeacherService (slice 2C.2; REQ-CUST-ACAD-008; UJ-16.S1, S8; boards TeacherWeek, TeacherModule): the
// teacher's week (her offerings of an epoch by time window with room and participants, her coachees, the
// plans waiting for her confirmation and the enrolments waiting for her decision) and one offering with its
// participants. Every teacher reads every offering, but only her own are open to decisions (slice 2D.12). Every teacher and
// the school admin find any student enrolled today and read her week plan of any epoch as her coach sees it,
// without actions (slice 2D.9; REQ-CUST-ACAD-041; UJ-16.S31, E22; boards TeacherWeek, TeacherModule, CoachPlans).
type TeacherService struct {
	epochsv1.UnimplementedTeacherServiceServer
	s *Service
}

// NewTeacherService returns the service; it shares the planner's database and clock.
func NewTeacherService(s *Service) *TeacherService { return &TeacherService{s: s} }

// teacherOfferingsSQL reads released offerings of an epoch: $1 the epoch, $2 the teacher ("" for every
// teacher), $3 one offering ("" for every).
var teacherOfferingsSQL = `
	SELECT o.offering_id::text, o.module_id::text, m.title, m.code, e.number,
	       coalesce(o.weekday, 0), coalesce(o.first_window, 0), coalesce(o.last_window, 0),
	       coalesce(to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), ''), coalesce(to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'), ''),
	       coalesce(o.max_participants, 0), coalesce(o.min_participants, 0), coalesce((o.workload_ws * 10)::integer, 0), coalesce(o.group_label, ''),
	       coalesce(s.name, ''), coalesce(s.colour, 0), ` + modules.LivedKind + `, coalesce(r.name, ''),
	       (SELECT count(*) FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'CONFIRMED' AND NOT en.trial)::integer,
	       (SELECT count(*) FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'REQUESTED')::integer,
	       o.row_version,
	       coalesce((SELECT array_agg(u.first_name || ' ' || u.last_name ORDER BY u.last_name, u.first_name)
	                 FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id WHERE t.offering_id = o.offering_id), '{}'),
	       ` + offerings.OverriddenSQL("o") + `, o.grid_id::text, gr.name, m.excluded_from_evaluation
	FROM module_offerings o
	JOIN time_grids gr ON gr.time_grid_id = o.grid_id
	JOIN modules m ON m.module_id = o.module_id
	LEFT JOIN subjects s ON s.subject_id = m.subject_id
	LEFT JOIN rooms r ON r.room_id = o.room_id
	JOIN epochs e ON e.epoch_id = o.epoch_id
	LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
	LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
	WHERE o.epoch_id = $1::uuid AND o.status = 'RELEASED'
	  AND ($2 = '' OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $2::uuid))
	  AND ($3 = '' OR o.offering_id = $3::uuid)
	ORDER BY coalesce(o.weekday, 9), coalesce(o.first_window, 0), m.title, coalesce(o.group_label, ''), o.offering_id`

func teacherOfferings(ctx context.Context, db catalog.DB, epochID, teacher, offering string) ([]*epochsv1.Offering, error) {
	rows, err := db.Query(ctx, teacherOfferingsSQL, epochID, teacher, offering)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.Offering, error) {
		o := &epochsv1.Offering{Fields: &epochsv1.OfferingFields{}, Status: epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED}
		f := o.Fields
		var kind string
		if err := r.Scan(&o.Id, &o.ModuleId, &o.ModuleTitle, &o.ModuleCode, &o.EpochNumber, &f.Weekday, &f.FirstWindow, &f.LastWindow,
			&o.StartsAt, &o.EndsAt, &f.MaxParticipants, &f.MinParticipants, &o.WorkloadTenths, &f.GroupLabel, &o.SubjectName, &o.SubjectColour, &kind,
			&o.RoomName, &o.Enrolled, &o.Requested, &o.RowVersion, &o.TeacherNames, &o.Overridden, &f.GridId, &o.GridName, &o.ExcludedFromEvaluation); err != nil {
			return nil, err
		}
		o.ModuleKind = modules.KindOf(kind)
		f.EpochId, f.WorkloadTenths, f.NoFixedTime = epochID, o.WorkloadTenths, f.Weekday == 0
		if f.Weekday > 0 && f.FirstWindow == 0 {
			// An own time instead of windows: the week places it by its real times.
			f.OwnStart, f.OwnEnd = o.StartsAt, o.EndsAt
		}
		return o, nil
	})
	if err != nil {
		return nil, err
	}
	// The Art each shows (slice 2D.11).
	return list, kinds.Fill(ctx, db, list...)
}

// GetTeacherWeek reads the caller's week.
func (t *TeacherService) GetTeacherWeek(ctx context.Context, req *epochsv1.GetTeacherWeekRequest) (*epochsv1.GetTeacherWeekResponse, error) {
	s := t.s
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	e, err := currentEpoch(ctx, s.pool, now, req.GetEpochId())
	over := false
	if status.Code(err) == codes.NotFound && req.GetEpochId() == "" {
		// In the summer, before the next school year is planned, the page still brings what the last one left to do.
		e, over, err = lastEpochInTheSummer(ctx, s.pool, now)
	}
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	out := &epochsv1.GetTeacherWeekResponse{Epoch: catalog.EpochProto(e, now)}
	if out.Offerings, err = teacherOfferings(ctx, s.pool, e.ID, p.UserID, ""); err != nil {
		return nil, s.done("listing the offerings", err)
	}
	// The grid drawn: the one asked for, else the one most of her offerings use (a tie: the default grid),
	// and from two grids on the others to switch to (slice 2D.10; ADR-27).
	if out.Grids, out.GridId, err = gridsFor(ctx, s.pool, req.GetGridId(), out.Offerings); err != nil {
		return nil, s.done("listing the grids", err)
	}
	if out.Windows, err = windowsOfGrid(ctx, s.pool, out.GridId); err != nil {
		return nil, s.done("listing the windows", err)
	}
	placeByGrid(out.Offerings, out.GridId)
	coaching, err := coachsOwn(ctx, s.pool, e, p.UserID)
	if err != nil {
		return nil, s.done("reading the coaching appointments", err)
	}
	out.ExtraWindows = extraWindows(out.Windows, timesOf(out.Offerings, nil, coaching))
	if len(out.Grids) < 2 {
		out.Grids = nil
	}
	coachees, err := coacheeIDs(ctx, s.pool, now, p.UserID)
	if err != nil {
		return nil, s.done("listing the coachees", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(pl.state, ''),
		       `+deputyForSQL("st.student_id", "coalesce(se.coach_user_id, c.class_teacher_user_id)", "$1::uuid", "$3::date")+`
		FROM student_enrollments se JOIN students st ON st.student_id = se.student_id JOIN classes c ON c.class_id = se.class_id
		LEFT JOIN epoch_plans pl ON pl.student_id = st.student_id AND pl.epoch_id = $2::uuid
		WHERE se.active_period @> $3::date AND se.student_id = ANY($4::uuid[])
		ORDER BY st.last_name, st.first_name, st.student_id`, p.UserID, e.ID, catalog.Day(now).Format(time.DateOnly), coachees)
	if err != nil {
		return nil, s.done("listing the coachees", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, state, deputyFor string
		if err := rows.Scan(&id, &name, &state, &deputyFor); err != nil {
			return nil, s.done("listing the coachees", err)
		}
		if deputyFor == "" {
			// Only her own coachees count; those of a coach she stands in for bring only their plans to confirm (slice 2D.19).
			out.Coachees++
		}
		if state == "SUBMITTED" {
			out.PlansToConfirm = append(out.PlansToConfirm, &epochsv1.PlanToConfirm{StudentId: id, Name: name, DeputyFor: deputyFor})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, s.done("listing the coachees", err)
	}
	rows.Close()
	var open []catalog.Epoch
	if !over {
		if open, err = pendingEpochs(ctx, s.pool, now, ""); err != nil {
			return nil, s.done("finding the epochs", err)
		}
	}
	if out.Pending, err = pendingItems(ctx, s.pool, p, now, open, "", "", "", true, false); err != nil {
		return nil, s.done("listing the pending enrolments", err)
	}
	if out.SelfModules, err = pendingSelfModules(ctx, s.pool, p, now, open); err != nil {
		return nil, s.done("listing the self modules", err)
	}
	if out.CompletionsToRecord, err = completionsToRecord(ctx, s.pool, p.UserID, now); err != nil {
		return nil, s.done("listing the completions to record", err)
	}
	// The enrolments a teacher marked *Bitte abmelden* in the coachees of the caller (and of the coach she stands in for): *Abmelden (n)*.
	// In the summer they are her coachees at the end of the school year. A coach who reported her own coachee finds it here too.
	day, err := catalog.SchoolDay(ctx, s.pool, catalog.Day(now))
	if err != nil {
		return nil, s.done("finding the school year", err)
	}
	if coachees, err = coacheeIDsAt(ctx, s.pool, day, now, p.UserID); err != nil {
		return nil, s.done("listing the coachees", err)
	}
	removals, err := removalsOf(ctx, s.pool, coachees)
	if err != nil {
		return nil, s.done("listing the removals", err)
	}
	for _, r := range removals {
		out.RemovalsToDo = append(out.RemovalsToDo, &epochsv1.RemovalToDo{StudentId: r.student, Name: r.name, Title: r.title, EnrolmentId: r.enrolment, EpochId: r.epoch})
	}
	return out, nil
}

// lastEpochInTheSummer is the last epoch of the school year that ended, while no other one holds the day; NOT_FOUND "epoch" otherwise.
func lastEpochInTheSummer(ctx context.Context, db catalog.DB, now time.Time) (catalog.Epoch, bool, error) {
	year, ok, err := catalog.SchoolYearOf(ctx, db, catalog.Day(now))
	if err != nil {
		return catalog.Epoch{}, false, err
	}
	if ok && year.Last.Before(catalog.Day(now)) {
		list, err := catalog.List(ctx, db, year.ID)
		if err != nil {
			return catalog.Epoch{}, false, err
		}
		if len(list) > 0 {
			return list[len(list)-1], true, nil
		}
	}
	return catalog.Epoch{}, false, status.Error(codes.NotFound, "epoch")
}

// completionsToRecord lists the offerings the caller teaches whose closing week has begun and that still have confirmed
// participants without a completion (slice 2F.2; UJ-16.S11), the oldest epoch first, of the current school year (in the summer the one that
// ended); study time has no sheet (slice 2F.10), and a
// participant on a feedback level neither (slice 2F.12).
func completionsToRecord(ctx context.Context, db catalog.DB, teacher string, now time.Time) ([]*epochsv1.CompletionToRecord, error) {
	year, ok, err := catalog.SchoolYearOf(ctx, db, catalog.Day(now))
	if err != nil || !ok {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, m.title || coalesce(' · ' || o.group_label, ''), e.epoch_id::text, pl.student_id::text
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id JOIN epochs e ON e.epoch_id = o.epoch_id
		JOIN module_offering_teachers t ON t.offering_id = o.offering_id AND t.user_id = $1::uuid
		JOIN enrolments en ON en.offering_id = o.offering_id AND en.status = 'CONFIRMED' AND NOT en.trial
		JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
		WHERE o.status = 'RELEASED' AND `+modules.LivedKind+` <> 'STUDY_TIME' AND lower(e.closing_week) <= $2::date AND mc.enrolment_id IS NULL
		  AND e.academic_year_id = $3::uuid
		ORDER BY e.number, m.title, coalesce(o.group_label, ''), o.offering_id`, teacher, catalog.Day(now).Format(time.DateOnly), year.ID)
	if err != nil {
		return nil, err
	}
	type open struct{ offering, title, epoch, student string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x open, err error) {
		err = r.Scan(&x.offering, &x.title, &x.epoch, &x.student)
		return
	})
	if err != nil {
		return nil, err
	}
	students := map[string][]string{}
	for _, x := range list {
		students[x.epoch] = append(students[x.epoch], x.student)
	}
	modes := map[string]evaluation.Modes{}
	for epoch, ids := range students {
		e, err := catalog.Find(ctx, db, epoch)
		if err != nil {
			return nil, err
		}
		if modes[epoch], err = evaluation.ModesIn(ctx, db, now, e, ids...); err != nil {
			return nil, err
		}
	}
	var out []*epochsv1.CompletionToRecord
	for _, x := range list {
		if modes[x.epoch].Feedback(x.student) {
			continue
		}
		if n := len(out); n == 0 || out[n-1].OfferingId != x.offering {
			out = append(out, &epochsv1.CompletionToRecord{OfferingId: x.offering, Title: x.title})
		}
		out[len(out)-1].Open++
	}
	return out, nil
}

// offeringEpoch is the epoch of an offering a teacher opens: one of the current school year (epochOf), or one of a school year that ended
// (over), whose completions and feedback are still entered in the summer (slice 2F.10, UJ-16.E61).
func offeringEpoch(ctx context.Context, db catalog.DB, now time.Time, id string) (e catalog.Epoch, over bool, err error) {
	if e, err = epochByID(ctx, db, now, id); err != nil {
		return e, false, err
	}
	year, ok, err := catalog.YearByID(ctx, db, e.YearID)
	if err != nil {
		return e, false, err
	}
	if ok && year.Last.Before(catalog.Day(now)) {
		return e, true, nil
	}
	e, err = epochOf(ctx, db, now, id)
	return e, false, err
}

// GetTeacherOffering reads one offering with its participants and the decisions waiting. Every teacher reads every
// offering (slice 2D.12; ADR-27, *Every teacher reads every student's school data*), a personal one included; only
// its teachers and the school admin act, and the others get `read_only` (every decision stays refused by
// DecideEnrolment). Reading tells nobody and writes no audit row.
func (t *TeacherService) GetTeacherOffering(ctx context.Context, req *epochsv1.GetTeacherOfferingRequest) (*epochsv1.GetTeacherOfferingResponse, error) {
	s := t.s
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	readOnly := false
	if err := teachesOffering(ctx, s.pool, p, req.GetOfferingId()); status.Code(err) == codes.PermissionDenied && p.Roles.Has(authz.RoleTeacher) {
		readOnly = true
	} else if err != nil {
		return nil, s.done("checking the offering", err)
	}
	now := s.clock.Now()
	var epochID string
	if err := s.pool.QueryRow(ctx, `SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'`,
		req.GetOfferingId()).Scan(&epochID); errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "offering")
	} else if err != nil {
		return nil, s.done("reading the offering", err)
	}
	e, over, err := offeringEpoch(ctx, s.pool, now, epochID)
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	// The class and the coach of the day, after the school year those of the epoch's last day.
	day := catalog.Day(now)
	if over {
		day = e.Last
	}
	out := &epochsv1.GetTeacherOfferingResponse{Epoch: catalog.EpochProto(e, now), ReadOnly: readOnly}
	list, err := teacherOfferings(ctx, s.pool, e.ID, "", req.GetOfferingId())
	if err != nil || len(list) != 1 {
		if err == nil {
			err = status.Error(codes.NotFound, "offering")
		}
		return nil, s.done("reading the offering", err)
	}
	out.Offering = list[0]
	// Its teachers and the school admin change it: the page shows *Bearbeiten* (UJ-14.S35).
	out.Offering.Editable = !readOnly
	rows, err := s.pool.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''),
		       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = coalesce(se.coach_user_id, c.class_teacher_user_id)), ''),
		       en.status, en.trial, coalesce(eb.first_name || ' ' || eb.last_name, ''), en.override_reason IS NOT NULL,
		       en.enrolment_id::text, pl.state = 'CONFIRMED'
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		LEFT JOIN users eb ON eb.user_id = en.entered_by
		LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE en.offering_id = $1::uuid AND en.status IN ('CONFIRMED', 'REQUESTED', 'WAITLISTED')
		ORDER BY en.status = 'CONFIRMED' DESC, c.name, st.last_name, st.first_name, st.student_id`,
		req.GetOfferingId(), day.Format(time.DateOnly))
	if err != nil {
		return nil, s.done("listing the participants", err)
	}
	if out.Participants, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.OfferingParticipant, error) {
		var x epochsv1.OfferingParticipant
		var st string
		err := r.Scan(&x.StudentId, &x.Name, &x.ClassName, &x.CoachName, &st, &x.Trial, &x.EnteredByName, &x.Exception, &x.EnrolmentId, &x.PlanConfirmed)
		x.Status = enrolmentStatuses[st]
		return &x, err
	}); err != nil {
		return nil, s.done("listing the participants", err)
	}
	if over {
		// Nothing is enrolled, decided or removed in a school year that ended; its sheets and feedback stay open for late entries.
		return out, nil
	}
	// A trial row carries the actions *Definitiv einschreiben* and *Ausschreiben* for who decides it: the student's coach (also
	// her deputy) and the school admin always, a teacher of the offering while the plan is not confirmed (slice 2F.8).
	for _, x := range out.Participants {
		if !x.Trial {
			continue
		}
		if p.Roles.Has(authz.RoleSchoolAdmin) {
			x.CanDecideTrial = true
		} else if x.CanDecideTrial, err = asCoach(ctx, s.pool, now, x.StudentId, p.UserID); err != nil {
			return nil, s.done("finding the coach", err)
		}
		x.CanDecideTrial = x.CanDecideTrial || (!readOnly && !x.PlanConfirmed)
	}
	if out.Pending, err = pendingItems(ctx, s.pool, p, now, []catalog.Epoch{e}, req.GetOfferingId(), "", "", true, readOnly); err != nil {
		return nil, s.done("listing the pending enrolments", err)
	}
	// Who may enrol several students here (slice 2D.20, 2E.10): the school admin and a teacher of the offering any students and
	// whole classes, a class teacher the students of her own classes and a coach her coachees of the day, also as a deputy
	// (REQ-CUST-ACAD-027). The whole-class action stays with the class teacher, the teacher of the offering and the school admin.
	classTeacher := ""
	var coachees []string
	released := out.Offering.GetStatus() == epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED
	out.CanEnrol, out.CanEnrolClass = !readOnly && released, !readOnly && released
	if readOnly {
		// Not a teacher of the offering: only as the class teacher of some class or the coach of some students.
		classTeacher = p.UserID
		if err := s.pool.QueryRow(ctx, `SELECT $2 AND EXISTS (SELECT 1 FROM classes WHERE class_teacher_user_id = $1::uuid AND year_released(academic_year_id))`, p.UserID,
			released).Scan(&out.CanEnrolClass); err != nil {
			return nil, s.done("finding the class", err)
		}
		if coachees, err = coacheeIDs(ctx, s.pool, now, p.UserID); err != nil {
			return nil, s.done("finding the coachees", err)
		}
		out.CanEnrol = released && (out.CanEnrolClass || len(coachees) > 0)
	}
	// The list of students is read only when a panel opens (with_pool), never on a plain read or a live reload.
	if out.CanEnrol && req.GetWithPool() {
		if out.Pool, err = poolOf(ctx, s.pool, req.GetOfferingId(), catalog.Day(now).Format(time.DateOnly), e.ID, out.Offering.GetPersonalStudentId(), classTeacher, coachees); err != nil {
			return nil, s.done("listing the students", err)
		}
	}
	return out, nil
}

// findStudentsLimit is the most students *Epochenplan ansehen* lists.
const findStudentsLimit = 20

// FindStudents lists the students enrolled today whose name holds the text: name and class only (slice 2D.9).
func (t *TeacherService) FindStudents(ctx context.Context, req *epochsv1.FindStudentsRequest) (*epochsv1.FindStudentsResponse, error) {
	s := t.s
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	out := &epochsv1.FindStudentsResponse{}
	query := strings.TrimSpace(req.GetQuery())
	if query == "" {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, '')
		FROM students st
		JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $1::date
		LEFT JOIN classes c ON c.class_id = se.class_id
		WHERE position(lower($2) IN lower(st.first_name || ' ' || st.last_name)) > 0
		ORDER BY st.last_name, st.first_name, st.student_id LIMIT $3`,
		catalog.Day(s.clock.Now()).Format(time.DateOnly), query, findStudentsLimit)
	if err != nil {
		return nil, s.done("finding the students", err)
	}
	if out.Students, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.StudentOption, error) {
		var o epochsv1.StudentOption
		return &o, r.Scan(&o.StudentId, &o.Name, &o.ClassName)
	}); err != nil {
		return nil, s.done("finding the students", err)
	}
	return out, nil
}

// GetStudentWeekPlan reads the week plan of any student enrolled today for an epoch of any school year, as her
// coach sees it and read-only (slice 2D.9). Reading tells nobody and writes no audit row.
func (t *TeacherService) GetStudentWeekPlan(ctx context.Context, req *epochsv1.GetStudentWeekPlanRequest) (*epochsv1.GetStudentWeekPlanResponse, error) {
	s := t.s
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	now := s.clock.Now()
	ok, err := teacherReads(ctx, s.pool, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	if !ok {
		return nil, status.Error(codes.PermissionDenied, "student")
	}
	e, err := epochByID(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	coaching, err := s.coachingSeen(ctx, p, now, req.GetStudentId(), e)
	if err != nil {
		return nil, s.done("reading the coaching appointments", err)
	}
	view, err := planView(ctx, s.pool, now, req.GetStudentId(), e, coaching)
	if err != nil {
		return nil, s.done("reading the plan", err)
	}
	if err := s.hintHalfDays(ctx, s.pool, now, p.UserID, view.Plan, e); err != nil {
		return nil, s.done("reading the half-days", err)
	}
	view.ReadOnly = true
	return &epochsv1.GetStudentWeekPlanResponse{Plan: &epochsv1.StudentWeekPlan{View: view}}, nil
}
