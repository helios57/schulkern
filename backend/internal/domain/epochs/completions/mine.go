package completions

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The completions of a student per epoch and school year (slice 2F.3; REQ-CUST-ACAD-018; UJ-15.S20, UJ-02.S7; board Completions): what
// the student and her guardians see in *Meine Abschlüsse*. WS enrolled are the weekly hours of the confirmed enrolments and the
// approved self modules; WS completed those of the modules recorded as *Abgeschlossen*, *Abgeschlossen mit Upgrade* or *Besucht*, so a module
// that is *Nicht abgeschlossen*, *LK oder Produkt fehlt* or open (also after *Bitte abmelden*, which the family does not see) counts as enrolled only. *Blockzeit* is listed and counted in neither sum; a module of the
// *Modulform Angebot* counts as a module and adds no WS.

// count adds a row to a tile.
func count(t *epochsv1.CompletionTotals, r *epochsv1.MyCompletion) {
	if r.ModuleKind == epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME {
		return
	}
	t.Modules++
	t.EnrolledTenths += r.WorkloadTenths
	if CountsAsCompleted(storedName(r.Status)) {
		t.CompletedModules++
		t.CompletedTenths += r.WorkloadTenths
	}
}

// plus adds a tile to another.
func plus(t, o *epochsv1.CompletionTotals) {
	t.Modules += o.Modules
	t.CompletedModules += o.CompletedModules
	t.EnrolledTenths += o.EnrolledTenths
	t.CompletedTenths += o.CompletedTenths
}

// GetMyCompletions lists the completions of one student. See the contract in completions.proto.
func (s *Service) GetMyCompletions(ctx context.Context, req *epochsv1.GetMyCompletionsRequest) (*epochsv1.GetMyCompletionsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	student := req.GetStudentId()
	if student != "" && !isUUID(student) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	now := s.clock.Now()
	if student == "" {
		err := s.db.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&student)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.PermissionDenied, "student")
		}
		if err != nil {
			return nil, s.done("finding the student", err)
		}
	}
	sg, err := sightOf(ctx, s.db, now, p, student, false)
	if err != nil {
		return nil, s.done("reading the sight", err)
	}
	if !sg.read {
		return nil, status.Error(codes.PermissionDenied, "student")
	}
	if req.GetEpochId() != "" && !isUUID(req.GetEpochId()) {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	out, err := mine(ctx, s.db, now, student, req.GetEpochId())
	if errors.Is(err, catalog.ErrNotFound) {
		return nil, status.Error(codes.NotFound, "epoch")
	}
	if err != nil {
		return nil, s.done("reading the completions of a student", err)
	}
	return out, nil
}

// mine reads the school year of an epoch, for "" the current one: in the summer the one that ended.
func mine(ctx context.Context, db catalog.DB, now time.Time, student, epoch string) (*epochsv1.GetMyCompletionsResponse, error) {
	day := catalog.Day(now)
	out := &epochsv1.GetMyCompletionsResponse{StudentId: student, Year: &epochsv1.CompletionTotals{}}
	at, err := catalog.SchoolDay(ctx, db, day)
	if err != nil {
		return nil, err
	}
	year, ok, err := catalog.SchoolYearOf(ctx, db, day)
	if epoch != "" && err == nil {
		var e catalog.Epoch
		if e, err = catalog.Find(ctx, db, epoch); err == nil {
			year, ok, err = catalog.YearByID(ctx, db, e.YearID)
		}
	}
	if err != nil {
		return nil, err
	}
	if ok && year.Last.Before(at) {
		at = year.Last
	}
	err = db.QueryRow(ctx, `
		SELECT st.first_name, coalesce((SELECT c.name FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
		                                WHERE se.student_id = st.student_id AND se.active_period @> $2::date LIMIT 1), ''),
		       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = `+catalog.CoachSQL("st.student_id", "$2::date")+`), '')
		FROM students st WHERE st.student_id = $1::uuid`, student, dateText(at)).Scan(&out.FirstName, &out.ClassName, &out.CoachName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return out, nil
	}
	out.YearFirst, out.YearLast = localDate(year.First), localDate(year.Last)
	list, err := catalog.List(ctx, db, year.ID)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		if e.First.After(day) {
			continue
		}
		// An epoch in which her level gets a feedback has no completions (slice 2F.12).
		modes, err := evaluation.ModesIn(ctx, db, now, e, student)
		if err != nil {
			return nil, err
		}
		if modes.Feedback(student) {
			continue
		}
		rows, err := epochRows(ctx, db, now, student, e.ID)
		if err != nil {
			return nil, err
		}
		ep := &epochsv1.MyEpochCompletions{Epoch: catalog.EpochProto(e, now), Rows: rows, Totals: &epochsv1.CompletionTotals{}}
		for _, r := range rows {
			if !r.Excluded {
				count(ep.Totals, r)
			}
			if !r.NoSheet {
				ep.WithSheet++
				if r.Status == epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED {
					ep.Open++
				}
			}
		}
		next, ok, err := catalog.NextEpoch(ctx, db, e)
		if err != nil {
			return nil, err
		}
		if ok {
			ep.NextEpochNumber = int32(next.Number)
		}
		plus(out.Year, ep.Totals)
		out.Epochs = append(out.Epochs, ep)
	}
	return out, nil
}

// epochRows are the modules of a student in an epoch: her confirmed enrolments in the order of the week, then her approved self modules.
func epochRows(ctx context.Context, db catalog.DB, now time.Time, student, epoch string) ([]*epochsv1.MyCompletion, error) {
	found, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, m.title || coalesce(' · ' || o.group_label, ''),
		       coalesce((SELECT string_agg(u.first_name || ' ' || u.last_name, ', ' ORDER BY u.last_name, u.first_name)
		                 FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id WHERE t.offering_id = o.offering_id), ''),
		       coalesce((o.workload_ws * 10)::integer, 0), coalesce(mc.status, ''), coalesce(mc.comment, ''), mc.tests_percent, mc.tasks_percent,
		       mc.assessed_on, coalesce(mc.required_percent, o.pass_percent), `+upgradeCols+`, mc.goal_ratings,
		       coalesce(en.individual_goals, m.learning_goals), sr.payload,
		       coalesce(ru.first_name || ' ' || ru.last_name, ''), mc.recorded_at, `+modules.LivedKind+`, `+modules.LivedKind+` = 'STUDY_TIME', m.excluded_from_evaluation
		FROM epoch_plans pl
		JOIN enrolments en ON en.plan_id = pl.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN module_completions mc ON mc.enrolment_id = en.enrolment_id
		LEFT JOIN self_reflections sr ON sr.enrolment_id = en.enrolment_id
		LEFT JOIN users ru ON ru.user_id = mc.recorded_by
		WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid AND en.status = 'CONFIRMED' AND NOT en.trial AND `+catalog.Seen("$1::uuid", "$3", "$4")+`
		ORDER BY o.weekday NULLS LAST, o.first_window, m.title COLLATE "und-x-icu", o.group_label, en.enrolment_id`, student, epoch, catalog.ReaderID(ctx), catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	rows, err := pgx.CollectRows(found, func(r pgx.CollectableRow) (*epochsv1.MyCompletion, error) {
		var row epochsv1.MyCompletion
		var st, kind string
		var tests, tasks, required *int16
		var assessed, at *time.Time
		var stored, reflected []byte
		var current []string
		sh := sheet{}
		if err := r.Scan(&row.EnrolmentId, &row.Title, &row.Teachers, &row.WorkloadTenths, &st, &row.Comment, &tests, &tasks,
			&assessed, &required, &sh.raw, &sh.has, &sh.retakeOn, &sh.retakePct, &stored, &current, &reflected, &row.RecordedByName, &at, &kind, &row.NoSheet, &row.Excluded); err != nil {
			return nil, err
		}
		row.ModuleKind = modules.KindOf(kind)
		sh.status = st
		if st == RemovalRequested {
			// *Bitte abmelden* is between the teacher and the coach: the family sees the module as open, without the sheet.
			row.Comment, row.RecordedByName, at, tests, tasks, assessed, required, stored = "", "", nil, nil, nil, nil, nil, nil
			sh = sheet{}
		}
		if assessed != nil {
			row.AssessedOn = localDate(*assessed)
		}
		if required != nil {
			v := int32(*required)
			row.RequiredPercent = &v
		}
		if at != nil {
			row.RecordedOn = localDate(catalog.Day(*at))
		}
		row.Goals = goalsOf(stored, current)
		applySelf(row.Goals, reflected)
		shown, ups, err := sh.read()
		if err != nil {
			return nil, err
		}
		row.Status, row.Upgrades = statusOf(shown), ups
		if tests != nil {
			v := int32(*tests)
			row.TestsPercent = &v
		}
		if tasks != nil {
			v := int32(*tasks)
			row.AssignmentsPercent = &v
		}
		return &row, nil
	})
	if err != nil {
		return nil, err
	}
	selves, err := db.Query(ctx, `
		SELECT sm.self_module_id::text, sm.title,
		       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = sm.decided_by), ''),
		       coalesce((sm.workload_ws * 10)::integer, 0), coalesce(c.status, ''), coalesce(c.comment, ''),
		       coalesce(ru.first_name || ' ' || ru.last_name, ''), c.recorded_at
		FROM self_modules sm LEFT JOIN self_module_completions c ON c.self_module_id = sm.self_module_id
		LEFT JOIN users ru ON ru.user_id = c.recorded_by
		WHERE sm.student_id = $1::uuid AND sm.epoch_id = $2::uuid AND sm.state = 'APPROVED'
		ORDER BY sm.title COLLATE "und-x-icu", sm.self_module_id`, student, epoch)
	if err != nil {
		return nil, err
	}
	more, err := pgx.CollectRows(selves, func(r pgx.CollectableRow) (*epochsv1.MyCompletion, error) {
		row := epochsv1.MyCompletion{ModuleKind: epochsv1.ModuleKind_MODULE_KIND_SELF}
		var st string
		var at *time.Time
		if err := r.Scan(&row.SelfModuleId, &row.Title, &row.Teachers, &row.WorkloadTenths, &st, &row.Comment, &row.RecordedByName, &at); err != nil {
			return nil, err
		}
		if at != nil {
			row.RecordedOn = localDate(catalog.Day(*at))
		}
		row.Status = statusOf(st)
		return &row, nil
	})
	return append(rows, more...), err
}

// storedName is the text of a status as the table keeps it; empty for UNSPECIFIED.
func storedName(s epochsv1.CompletionStatus) string {
	name, _ := storedStatus(s)
	return name
}
