package plans

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// GetOfferingInfo is the offering page of a student (slice 2B.3; UJ-15.S11, S25, UJ-14.S2, S20, S21,
// S24): the released offering with the module's texts, the week programme, the rules evaluated for her
// and her own enrolment. A draft and a cancelled offering do not exist for her (NOT_FOUND).
func (s *Service) GetOfferingInfo(ctx context.Context, req *epochsv1.GetOfferingInfoRequest) (*epochsv1.GetOfferingInfoResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	student, canAct, staff, err := studentFor(ctx, s.pool, s.clock.Now(), p, req.GetStudentId())
	if err != nil {
		return nil, s.done("finding the student", err)
	}
	var epochID, moduleID, room string
	out := &epochsv1.GetOfferingInfoResponse{CanAct: canAct}
	if out.EnrolledBy, err = enrolledByOf(ctx, s.pool, s.clock.Now(), student); err != nil {
		return nil, s.done("reading who enrols", err)
	}
	if out.CoachUserId, err = coachOf(ctx, s.pool, student, s.clock.Now()); err != nil {
		return nil, s.done("reading the coach", err)
	}
	if out.CoachName, err = coachNameOf(ctx, s.pool, student, s.clock.Now()); err != nil {
		return nil, s.done("reading the name of the coach", err)
	}
	err = s.pool.QueryRow(ctx, `
		SELECT o.epoch_id::text, o.module_id::text, m.description, m.completion_criteria, m.learning_goals, m.additional_info,
		       coalesce((SELECT r.name FROM rooms r WHERE r.room_id = o.room_id), '')
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.offering_id = $1::uuid AND o.status = 'RELEASED'
		  AND (o.personal_for_student_id IS NULL OR o.personal_for_student_id = $2::uuid)
		  AND student_sees_offering($2::uuid, o.offering_id, $3::date)`, req.GetOfferingId(), student, catalog.Day(s.clock.Now()).Format(time.DateOnly)).
		Scan(&epochID, &moduleID, &out.Description, &out.CompletionCriteria, &out.LearningGoals, &out.AdditionalInfo, &room)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "offering")
	}
	if err != nil {
		return nil, s.done("reading the offering", err)
	}
	now := s.clock.Now()
	e, err := epochOf(ctx, s.pool, now, epochID)
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	out.Epoch = catalog.EpochProto(e, now)
	all, err := releasedOfferings(ctx, s.pool, epochID, student, catalog.Day(now))
	if err != nil {
		return nil, s.done("reading the offering", err)
	}
	byID := map[string]*epochsv1.Offering{}
	for _, o := range all {
		byID[o.Id] = o
	}
	if out.Offering = byID[req.GetOfferingId()]; out.Offering == nil {
		return nil, status.Error(codes.NotFound, "offering")
	}
	out.Offering.RoomName = room
	gridID, _, err := studentGrid(ctx, s.pool, student, e, now)
	if err != nil {
		return nil, s.done("reading the grid", err)
	}
	markOtherGrid([]*epochsv1.Offering{out.Offering}, gridID)
	weeks, err := offerings.Programme(ctx, s.pool, req.GetOfferingId(), epochID, catalog.Day(now))
	if err != nil {
		return nil, s.done("reading the week programme", err)
	}
	for _, w := range weeks {
		if t := w.Texts; t.Topic != "" || t.Input != "" || t.Tasks != "" || t.HandIn != "" || t.TimeNeeded != "" {
			out.Weeks = append(out.Weeks, w)
		}
	}
	if out.Plan, err = planOf(ctx, s.pool, s.clock.Now(), student, epochID); err != nil {
		return nil, s.done("reading the plan", err)
	}
	_, closes := e.Window()
	for _, en := range out.Plan.Enrolments {
		if en.OfferingId == req.GetOfferingId() {
			out.Enrolment = en
			continue
		}
		if o := byID[en.OfferingId]; o != nil && overlap(o, out.Offering) {
			out.ClashWith = append(out.ClashWith, clashOf(en.Id, o, out.Offering, !now.Before(closes)))
		}
	}
	for _, m := range out.Plan.SelfModules {
		if m.State == epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED && m.Fields.Weekday != 0 {
			if o := selfAsOffering(m); overlap(o, out.Offering) {
				out.ClashWith = append(out.ClashWith, clashOf("", o, out.Offering, false))
			}
		}
	}
	for _, en := range out.Plan.Rejected {
		if en.OfferingId == req.GetOfferingId() {
			out.Rejected = en
		}
	}
	if out.Rules, err = rulesFor(ctx, s.pool, student, moduleID, e, catalog.Day(now)); err != nil {
		return nil, s.done("evaluating the rules", err)
	}
	if out.Alternatives, err = alternativesFor(ctx, s.pool, catalog.Day(now), student, req.GetOfferingId()); err != nil {
		return nil, s.done("listing the alternatives", err)
	}
	out.Warnings = warningsOf(out.Rules, anyStays(out.ClashWith), staff && !now.Before(closes))
	return out, nil
}

// rulesFor lists the rules of the module and whether the student meets each. A grade range is judged
// by her grade today; a prerequisite is met by a confirmed enrolment in the module in an earlier epoch;
// *Nur nach Absprache* is never met by itself. No rule blocks an enrolment.
func rulesFor(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, studentID, moduleID string, e catalog.Epoch, today time.Time) ([]*epochsv1.RuleCheck, error) {
	of, err := rulesForEach(ctx, db, studentID, []string{moduleID}, e, today)
	return of[moduleID], err
}

// rulesForEach is rulesFor for several modules at once; a module without a rule is not in the answer.
func rulesForEach(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, studentID string, modules []string, e catalog.Epoch, today time.Time) (map[string][]*epochsv1.RuleCheck, error) {
	rows, err := db.Query(ctx, `
		SELECT r.module_id::text, r.kind, coalesce(r.grade_from, 0)::integer, coalesce(r.grade_to, 0)::integer,
		       coalesce(r.requires_module_id::text, ''), coalesce(q.title, ''), coalesce(q.code, ''),
		       CASE r.kind
		         WHEN 'GRADE_RANGE' THEN coalesce((SELECT se.grade BETWEEN r.grade_from AND r.grade_to FROM student_enrollments se
		                                           WHERE se.student_id = $1::uuid AND se.active_period @> $3::date LIMIT 1), false)
		         WHEN 'PREREQUISITE' THEN EXISTS (
		              SELECT 1 FROM enrolments en
		              JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		              JOIN module_offerings mo ON mo.offering_id = en.offering_id
		              JOIN epochs pe ON pe.epoch_id = mo.epoch_id
		              WHERE pl.student_id = $1::uuid AND mo.module_id = r.requires_module_id AND en.status = 'CONFIRMED' AND NOT en.trial
		                AND upper(pe.active_period) <= lower((SELECT active_period FROM epochs WHERE epoch_id = $2::uuid)))
		         ELSE false END,
		       CASE r.kind WHEN 'PREREQUISITE' THEN coalesce((
		              SELECT max(pe.number) FROM enrolments en
		              JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		              JOIN module_offerings mo ON mo.offering_id = en.offering_id
		              JOIN epochs pe ON pe.epoch_id = mo.epoch_id
		              WHERE pl.student_id = $1::uuid AND mo.module_id = r.requires_module_id AND en.status = 'CONFIRMED' AND NOT en.trial
		                AND upper(pe.active_period) <= lower((SELECT active_period FROM epochs WHERE epoch_id = $2::uuid))), 0)
		         ELSE 0 END
		FROM module_rules r LEFT JOIN modules q ON q.module_id = r.requires_module_id
		WHERE r.module_id = ANY($4::uuid[])
		ORDER BY CASE r.kind WHEN 'GRADE_RANGE' THEN 0 WHEN 'PREREQUISITE' THEN 1 ELSE 2 END, lower(q.title), q.code`,
		studentID, e.ID, today.Format(time.DateOnly), modules)
	if err != nil {
		return nil, err
	}
	kinds := map[string]epochsv1.RuleKind{
		"GRADE_RANGE": epochsv1.RuleKind_RULE_KIND_GRADE_RANGE, "PREREQUISITE": epochsv1.RuleKind_RULE_KIND_PREREQUISITE,
		"AGREEMENT": epochsv1.RuleKind_RULE_KIND_AGREEMENT,
	}
	out := map[string][]*epochsv1.RuleCheck{}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var module, kind string
		c := &epochsv1.RuleCheck{Rule: &epochsv1.ModuleRule{}}
		m := c.Rule
		if err := r.Scan(&module, &kind, &m.GradeFrom, &m.GradeTo, &m.RequiredModuleId, &m.RequiredModuleTitle, &m.RequiredModuleCode, &c.Met, &c.MetEpoch); err != nil {
			return struct{}{}, err
		}
		m.Kind = kinds[kind]
		out[module] = append(out[module], c)
		return struct{}{}, nil
	})
	return out, err
}
