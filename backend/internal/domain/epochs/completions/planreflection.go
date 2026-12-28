package completions

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The weekly and the epoch reflection (slices 2F.4 and 2F.11; REQ-CUST-ACAD-024, -057; UJ-15.S32, S47, E17, E24, E33, E34): a week holds
// a level per module of the plan and an answer per statement of the school, the epoch a text per question. Each answer is saved on its
// own, so two guardians of one child never write each other's answers away. The statements and questions are those of the version the
// entry was answered with (questions.go); an entry without such an answer shows today's.

// maxAnswer is the longest answer to a question of the epoch reflection.
const maxAnswer = 2000

// answered tells whether an entry holds an answer to a statement or a question: then it keeps its version of the questions.
func answered(st *epochsv1.StoredPlanReflection) bool {
	return slices.ContainsFunc(st.Statements, func(a int32) bool { return a != 0 }) || anyText(st.Texts)
}

// planModules are the modules of the first part of the weekly reflection with the weekly hours of the plan: her confirmed enrolments
// that are no trial and the ones she withdrew from, in the order of the week, then her approved self modules. The total is the one the plan shows
// (REQ-CUST-ACAD-009); a module that does not count in the evaluation has no hours and is in no total (REQ-CUST-ACAD-028).
func planModules(ctx context.Context, db catalog.DB, student, epoch string) ([]*epochsv1.ReflectionModule, int32, error) {
	rows, err := db.Query(ctx, `
		SELECT en.enrolment_id::text, m.title || coalesce(' · ' || o.group_label, ''), coalesce(sb.name, ''),
		       CASE WHEN NOT m.excluded_from_evaluation THEN (o.workload_ws * 10)::integer END, en.status = 'CANCELLED'
		FROM epoch_plans pl
		JOIN enrolments en ON en.plan_id = pl.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id
		JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN subjects sb ON sb.subject_id = m.subject_id
		WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid AND NOT en.trial
		  AND NOT en.quiet AND (en.status = 'CONFIRMED' OR en.cancel_reason = 'WITHDRAWN')
		ORDER BY o.weekday NULLS LAST, o.first_window, m.title COLLATE "und-x-icu", o.group_label, en.enrolment_id`, student, epoch)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.ReflectionModule, error) {
		var m epochsv1.ReflectionModule
		return &m, r.Scan(&m.Id, &m.Title, &m.Subject, &m.WorkloadTenths, &m.Withdrawn)
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err = db.Query(ctx, `
		SELECT self_module_id::text, title, (workload_ws * 10)::integer FROM self_modules
		WHERE student_id = $1::uuid AND epoch_id = $2::uuid AND state = 'APPROVED' ORDER BY title COLLATE "und-x-icu", self_module_id`, student, epoch)
	if err != nil {
		return nil, 0, err
	}
	selves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.ReflectionModule, error) {
		m := epochsv1.ReflectionModule{SelfModule: true}
		return &m, r.Scan(&m.Id, &m.Title, &m.WorkloadTenths)
	})
	if err != nil {
		return nil, 0, err
	}
	var total int32
	err = db.QueryRow(ctx, `
		SELECT coalesce((SELECT sum((o.workload_ws * 10)::integer) FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id
		                 JOIN module_offerings o ON o.offering_id = en.offering_id
		                 JOIN modules m ON m.module_id = o.module_id AND NOT m.excluded_from_evaluation
		                 WHERE pl.student_id = $1::uuid AND pl.epoch_id = $2::uuid AND en.status IN ('REQUESTED', 'CONFIRMED') AND NOT en.trial AND NOT en.quiet), 0)::integer
		     + coalesce((SELECT sum((workload_ws * 10)::integer) FROM self_modules
		                 WHERE student_id = $1::uuid AND epoch_id = $2::uuid AND state = 'APPROVED'), 0)::integer`, student, epoch).Scan(&total)
	return append(out, selves...), total, err
}

// entry is a saved week (week "" for the epoch) with its version of the questions ("" for none).
type entry struct {
	week, catalog string
	st            *epochsv1.StoredPlanReflection
}

// entriesOf reads the saved weeks of a student for an epoch and its epoch reflection, by week.
func entriesOf(ctx context.Context, db catalog.DB, student, epoch string) (map[string]entry, error) {
	rows, err := db.Query(ctx, `SELECT coalesce(week_start::text, ''), coalesce(catalog_id::text, ''), payload FROM plan_reflections
		WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, student, epoch)
	if err != nil {
		return nil, err
	}
	saved, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (entry, error) {
		x := entry{st: &epochsv1.StoredPlanReflection{}}
		var raw []byte
		if err := r.Scan(&x.week, &x.catalog, &raw); err != nil {
			return x, err
		}
		return x, proto.Unmarshal(raw, x.st)
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]entry, len(saved))
	for _, x := range saved {
		out[x.week] = x
	}
	return out, nil
}

// reflectionsView reads the reflections of a student for an epoch.
func reflectionsView(ctx context.Context, db catalog.DB, today time.Time, student, first string, e epochFacts, can bool) (*epochsv1.PlanReflections, error) {
	over := today.After(e.last)
	out := &epochsv1.PlanReflections{StudentId: student, FirstName: first, EpochId: e.id, EpochNumber: int32(e.number), FirstDay: localDate(e.first),
		LastDay: localDate(e.last), CanEdit: can && !over, Over: over}
	entries, err := entriesOf(ctx, db, student, e.id)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, x := range entries {
		if x.catalog != "" {
			ids = append(ids, x.catalog)
		}
	}
	versions, current, err := versionsOf(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	// of is what a week holds and its version; a week without a row is empty.
	of := func(week string) (*epochsv1.StoredPlanReflection, version) {
		x, ok := entries[week]
		if !ok {
			x.st = &epochsv1.StoredPlanReflection{}
		}
		v := versions[current]
		if x.catalog != "" {
			v = versions[x.catalog]
		}
		if !used[v.id] {
			used[v.id] = true
			out.Catalogs = append(out.Catalogs, v.proto())
		}
		return x.st, v
	}
	if out.Modules, out.TotalTenths, err = planModules(ctx, db, student, e.id); err != nil {
		return nil, err
	}
	st, v := of("")
	out.EpochAnswers, out.EpochCatalogId, out.EpochTexts = normalAnswers(st.Answers), v.id, make([]string, len(v.set.Questions))
	copy(out.EpochTexts, st.Texts)
	weeks, err := offerings.SchoolWeeks(ctx, db, e.id)
	if err != nil {
		return nil, err
	}
	for _, w := range weeks {
		st, v := of(dateText(w))
		row := &epochsv1.ReflectionWeek{WeekStart: localDate(w), WeekEnd: localDate(w.AddDate(0, 0, 4)), Answers: normalAnswers(st.Answers), CatalogId: v.id,
			Statements: make([]int32, len(v.set.Statements)), Filled: anyText(st.Answers) || answered(st)}
		copy(row.Statements, st.Statements)
		for _, m := range out.Modules {
			level := st.Modules[m.Id]
			row.ModuleLevels = append(row.ModuleLevels, level)
			row.Filled = row.Filled || level != epochsv1.Satisfaction_SATISFACTION_UNSPECIFIED
		}
		out.Weeks = append(out.Weeks, row)
	}
	rows, err := db.Query(ctx, `SELECT epoch_id::text, number FROM epochs WHERE lower(active_period) <= $1::date AND year_released(academic_year_id) ORDER BY lower(active_period) DESC LIMIT 12`, dateText(today))
	if err != nil {
		return nil, err
	}
	out.Epochs, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.ReflectionEpoch, error) {
		x := &epochsv1.ReflectionEpoch{}
		var n int
		err := r.Scan(&x.EpochId, &n)
		x.Number = int32(n)
		return x, err
	})
	return out, err
}

// normalAnswers returns exactly three answers.
func normalAnswers(a []string) []string {
	out := make([]string, answers)
	copy(out, a)
	return out
}

func anyText(a []string) bool { return slices.ContainsFunc(a, func(x string) bool { return x != "" }) }

// GetPlanReflections reads the weekly and epoch reflections. See the contract in completions.proto.
func (s *Service) GetPlanReflections(ctx context.Context, req *epochsv1.GetPlanReflectionsRequest) (*epochsv1.GetPlanReflectionsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	now := s.clock.Now()
	student, first, sg, err := studentSight(ctx, s.db, now, p, req.GetStudentId())
	if err != nil {
		return nil, s.done("reading the sight", err)
	}
	e, err := epochOf(ctx, s.db, catalog.Day(now), req.GetEpochId())
	if err != nil {
		return nil, s.done("reading the epoch", err)
	}
	out, err := reflectionsView(ctx, s.db, catalog.Day(now), student, first, e, sg.edit)
	if err != nil {
		return nil, s.done("reading the reflections", err)
	}
	return &epochsv1.GetPlanReflectionsResponse{Reflections: out}, nil
}

// checkPlanReflection judges what needs no database and returns the Monday of the week ("" for the epoch).
func checkPlanReflection(req *epochsv1.SavePlanReflectionRequest) (string, error) {
	week, ok := dayOf(req.GetWeekStart())
	bad := ""
	switch {
	case req.GetEpochId() == "":
		bad = "epoch_id"
	case !ok:
		bad = "week_start"
	case len(req.GetAnswers()) > 0: //nolint:staticcheck // the deprecated field is refused
		bad = "answers"
	case week == "" && len(req.GetModuleLevels()) > 0:
		bad = "module_levels"
	case week == "" && len(req.GetStatements()) > 0:
		bad = "statements"
	case week != "" && len(req.GetTexts()) > 0:
		bad = "texts"
	}
	for _, m := range req.GetModuleLevels() {
		if m.GetLevel() < epochsv1.Satisfaction_SATISFACTION_UNSPECIFIED || m.GetLevel() > epochsv1.Satisfaction_SATISFACTION_NOT {
			bad = "module_levels"
		}
	}
	for _, t := range req.GetTexts() {
		if utf8.RuneCountInString(strings.TrimSpace(t.GetText())) > maxAnswer {
			bad = "texts"
		}
	}
	if bad != "" {
		return "", status.Error(codes.InvalidArgument, bad)
	}
	return week, nil
}

// answer sets the answers of a request to the statements and questions of a version.
func answer(st *epochsv1.StoredPlanReflection, v version, req *epochsv1.SavePlanReflectionRequest) error {
	// An entry has the length of its version from its first answer on.
	if req.GetWeekStart() != nil && len(st.Statements) == 0 {
		st.Statements = make([]int32, len(v.set.Statements))
	}
	if req.GetWeekStart() == nil && len(st.Texts) == 0 {
		st.Texts = make([]string, len(v.set.Questions))
	}
	for _, a := range req.GetStatements() {
		if a.GetStatement() < 1 || int(a.GetStatement()) > len(st.Statements) || a.GetAnswer() < 0 || int(a.GetAnswer()) > len(v.set.Scale) {
			return status.Error(codes.InvalidArgument, "statements")
		}
		st.Statements[a.Statement-1] = a.Answer
	}
	for _, a := range req.GetTexts() {
		if a.GetQuestion() < 1 || int(a.GetQuestion()) > len(st.Texts) {
			return status.Error(codes.InvalidArgument, "texts")
		}
		st.Texts[a.Question-1] = strings.TrimSpace(a.Text)
	}
	return nil
}

// SavePlanReflection saves answers of one week or of the epoch. See the contract in completions.proto.
func (s *Service) SavePlanReflection(ctx context.Context, req *epochsv1.SavePlanReflectionRequest) (*epochsv1.SavePlanReflectionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	week, err := checkPlanReflection(req)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.PlanReflections{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SavePlanReflection", out, func(tx pgx.Tx, now time.Time) error {
		student, first, sg, err := studentSight(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if !sg.edit {
			return status.Error(codes.PermissionDenied, "student")
		}
		today := catalog.Day(now)
		e, err := epochOf(ctx, tx, today, req.GetEpochId())
		if err != nil {
			return err
		}
		if today.After(e.last) {
			return status.Error(codes.FailedPrecondition, "epoch_over")
		}
		if week != "" {
			weeks, err := offerings.SchoolWeeks(ctx, tx, e.id)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(weeks, func(w time.Time) bool { return dateText(w) == week }) {
				return status.Error(codes.InvalidArgument, "week_start")
			}
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('reflections:' || $1 || $2))`, student, e.id); err != nil {
			return err
		}
		entries, err := entriesOf(ctx, tx, student, e.id)
		if err != nil {
			return err
		}
		cur, kept := &epochsv1.StoredPlanReflection{}, ""
		if x, ok := entries[week]; ok {
			cur, kept = x.st, x.catalog
		}
		next := proto.Clone(cur).(*epochsv1.StoredPlanReflection)
		if len(req.GetModuleLevels()) > 0 {
			if err := setModules(ctx, tx, student, e.id, next, req.GetModuleLevels()); err != nil {
				return err
			}
		}
		if len(req.GetStatements())+len(req.GetTexts()) > 0 {
			v, err := answeredVersion(ctx, tx, now, req.GetCatalogId())
			if err != nil {
				return err
			}
			if kept != "" && kept != v.id {
				return status.Error(codes.FailedPrecondition, "catalog_changed")
			}
			if err := answer(next, v, req); err != nil {
				return err
			}
			kept = v.id
			if !answered(next) {
				// No answer is left: the entry follows the school's questions again.
				next.Statements, next.Texts, kept = nil, nil, ""
			}
		}
		if !proto.Equal(cur, next) {
			body, err := proto.MarshalOptions{Deterministic: true}.Marshal(next)
			if err != nil {
				return err
			}
			if body == nil {
				body = []byte{}
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO plan_reflections (student_id, epoch_id, week_start, payload, catalog_id, updated_by, updated_at)
				VALUES ($1::uuid, $2::uuid, nullif($3, '')::date, $4, nullif($5, '')::uuid, $6::uuid, $7)
				ON CONFLICT (student_id, epoch_id, week_start) DO UPDATE SET payload = EXCLUDED.payload, catalog_id = EXCLUDED.catalog_id,
				       updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at, row_version = plan_reflections.row_version + 1`,
				student, e.id, week, body, kept, p.UserID, now); err != nil {
				return err
			}
			if err := announce(ctx, tx, now, student, NotesEventType, student, &epochsv1.PlanNotesChanged{StudentId: student, EpochId: e.id}); err != nil {
				return err
			}
		}
		v, err := reflectionsView(ctx, tx, today, student, first, e, true)
		if err != nil {
			return err
		}
		proto.Merge(out, v)
		return nil
	})
	if err != nil {
		return nil, s.done("saving the reflection", err)
	}
	return &epochsv1.SavePlanReflectionResponse{Reflections: out}, nil
}

// setModules sets the levels of modules that are on the student's list; FAILED_PRECONDITION "module_gone" for any other: it was taken out
// of her plan while the page was open, and the page reads the list again.
func setModules(ctx context.Context, db catalog.DB, student, epoch string, st *epochsv1.StoredPlanReflection, levels []*epochsv1.ModuleSatisfaction) error {
	list, _, err := planModules(ctx, db, student, epoch)
	if err != nil {
		return err
	}
	if st.Modules == nil {
		st.Modules = map[string]epochsv1.Satisfaction{}
	}
	for _, m := range levels {
		if !slices.ContainsFunc(list, func(x *epochsv1.ReflectionModule) bool { return x.Id == m.GetModuleId() }) {
			return status.Error(codes.FailedPrecondition, "module_gone")
		}
		if m.Level == epochsv1.Satisfaction_SATISFACTION_UNSPECIFIED {
			delete(st.Modules, m.ModuleId)
		} else {
			st.Modules[m.ModuleId] = m.Level
		}
	}
	return nil
}
