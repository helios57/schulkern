package plans

// Who enrols the students of each level (issue #423; REQ-CUST-ACAD-008, REQ-CUST-ACAD-085; UJ-02.S101, S102, E101): the
// school sets per level whether the student enrols herself and whether her guardians may. Staff who act for her always may.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EnrolmentRulesEventType is the live event of a changed rule (scope school).
const EnrolmentRulesEventType = "schulkern.epochs.v1.EnrolmentRulesChanged"

// The fields of the audit rows of a change (action SETTINGS_CHANGED, subject the school): "<level>: true" or "<level>: false".
const (
	EnrolStudentAuditField   = "epoch_enrol_student"
	EnrolGuardiansAuditField = "epoch_enrol_guardians"
	CopyEnrolmentsAuditField = "epoch_copy_enrolments"
)

// EnrolmentRuleService implements EnrolmentRuleService on the feature's plans.
type EnrolmentRuleService struct {
	epochsv1.UnimplementedEnrolmentRuleServiceServer
	s *Service
}

var enrolledBy = map[string]epochsv1.EnrolledBy{
	"STUDENT": epochsv1.EnrolledBy_ENROLLED_BY_STUDENT, "GUARDIAN": epochsv1.EnrolledBy_ENROLLED_BY_GUARDIAN,
	"COACH": epochsv1.EnrolledBy_ENROLLED_BY_COACH,
}

// enrolledByOf tells who enrols a student besides the staff who act for her (the SQL function student_enrolled_by).
func enrolledByOf(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, student string) (epochsv1.EnrolledBy, error) {
	var by string
	err := db.QueryRow(ctx, `SELECT student_enrolled_by($1::uuid, $2::date)`, student, catalog.Day(now).Format(time.DateOnly)).Scan(&by)
	return enrolledBy[by], err
}

// quietFamily are those of a student's circle who hear nothing of a single enrolment: while only the coach enrols her, her family gets one
// notice when the coach confirms the plan and one for each change after that (PROFILES §3, "Changes and who is informed"). Nobody when the
// family enrols, or once the plan of the offering's epoch is confirmed. An empty offering stands for a plan that is not confirmed yet.
// Her coach and the teachers of the offering hear of it in their work, also about their own child. While a swap is told as one (asOneSwap),
// the family hears nothing of its parts, whoever they are.
func (s *Service) quietFamily(ctx context.Context, tx pgx.Tx, now time.Time, student, offering string) ([]string, error) {
	if ctx.Value(oneSwap{}) != nil {
		return s.family(ctx, tx, now, student)
	}
	coach, err := onlyCoach(ctx, tx, now, student)
	if err == nil && !coach && offering != "" {
		// What came with a copy is quiet at every level until the coach confirms the plan (REQ-CUST-ACAD-104).
		coach, err = isQuiet(ctx, tx, student, offering)
	}
	if err != nil || !coach {
		return nil, err
	}
	if offering != "" {
		if confirmed, err := confirmedFor(ctx, tx, student, offering); err != nil || confirmed {
			return nil, err
		}
	}
	family, err := s.family(ctx, tx, now, student)
	if err != nil || len(family) == 0 {
		return nil, err
	}
	at, err := coachOf(ctx, tx, student, now)
	if err != nil {
		return nil, err
	}
	work := []string{at}
	if offering != "" {
		teachers, err := teachersOf(ctx, tx, offering)
		if err != nil {
			return nil, err
		}
		work = append(work, teachers...)
	}
	return without(family, work), nil
}

// oneSwap marks a context in which the entries belong to one swap that is told as a whole.
type oneSwap struct{}

func asOneSwap(ctx context.Context) context.Context { return context.WithValue(ctx, oneSwap{}, true) }

// officeOf are the people of the office: they hear in the place of a coach, when only a coach enrols a student who has none.
func officeOf(ctx context.Context, tx pgx.Tx, now time.Time) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.Office), now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// onlyCoach tells whether nobody of the family enrols the student.
func onlyCoach(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, now time.Time, student string) (bool, error) {
	by, err := enrolledByOf(ctx, db, now, student)
	return by == epochsv1.EnrolledBy_ENROLLED_BY_COACH, err
}

// confirmedFor tells whether the coach confirmed the student's plan of the epoch of an offering or a self module.
func confirmedFor(ctx context.Context, tx pgx.Tx, student, id string) (confirmed bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM epoch_plans pl WHERE pl.student_id = $1::uuid AND pl.state = 'CONFIRMED'
		AND pl.epoch_id IN (SELECT epoch_id FROM module_offerings WHERE offering_id = $2::uuid
		                    UNION ALL SELECT epoch_id FROM self_modules WHERE self_module_id = $2::uuid))`, student, id).Scan(&confirmed)
	return confirmed, err
}

// without are the accounts of a list that are not in another.
func without(list, skip []string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(u string) bool { return slices.Contains(skip, u) })
}

// hearing are the accounts of a list who hear of one enrolment of the student (quietFamily).
func (s *Service) hearing(ctx context.Context, tx pgx.Tx, now time.Time, student, offering string, list []string) ([]string, error) {
	quiet, err := s.quietFamily(ctx, tx, now, student, offering)
	return without(list, quiet), err
}

// ruleListOf is every level in the order of its grades with who enrols its students.
func ruleListOf(ctx context.Context, db catalog.DB) ([]*epochsv1.EnrolmentRule, error) {
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT level_id::text, student, guardians, copy_enrolments FROM level_enrolment_rules`)
	if err != nil {
		return nil, err
	}
	type rule struct{ student, guardians, copy bool }
	set := map[string]rule{}
	var id string
	var r rule
	if _, err := pgx.ForEachRow(rows, []any{&id, &r.student, &r.guardians, &r.copy}, func() error { set[id] = r; return nil }); err != nil {
		return nil, err
	}
	out := make([]*epochsv1.EnrolmentRule, 0, len(levels))
	for _, l := range levels {
		r, ok := set[l.ID]
		if !ok {
			r = rule{student: true, guardians: true}
		}
		out = append(out, &epochsv1.EnrolmentRule{LevelId: l.ID, Name: l.Name, Student: r.student, Guardians: r.guardians, CopyEnrolments: r.copy})
	}
	return out, nil
}

// ListEnrolmentRules lists the levels with who enrols their students. See the contract in enrolment_rules.proto.
func (r *EnrolmentRuleService) ListEnrolmentRules(ctx context.Context, _ *epochsv1.ListEnrolmentRulesRequest) (*epochsv1.ListEnrolmentRulesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forAdmin(p); err != nil {
		return nil, err
	}
	rules, err := ruleListOf(ctx, r.s.pool)
	if err != nil {
		return nil, r.s.done("listing who enrols", err)
	}
	return &epochsv1.ListEnrolmentRulesResponse{Rules: rules}, nil
}

// SaveEnrolmentRule changes who enrols the students of a level. See the contract in enrolment_rules.proto.
func (r *EnrolmentRuleService) SaveEnrolmentRule(ctx context.Context, req *epochsv1.SaveEnrolmentRuleRequest) (*epochsv1.SaveEnrolmentRuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forAdmin(p); err != nil {
		return nil, err
	}
	if !isUUID(req.GetLevelId()) {
		return nil, status.Error(codes.InvalidArgument, "level_id")
	}
	if req.Student == nil && req.Guardians == nil && req.CopyEnrolments == nil {
		return nil, status.Error(codes.InvalidArgument, "rule")
	}
	out := &epochsv1.SaveEnrolmentRuleResponse{}
	err = r.s.command(ctx, p, req.GetIdempotencyKey(), "SaveEnrolmentRule", out, func(tx pgx.Tx, now time.Time) error {
		// Two saves run one after the other, so each changes only its own field and the audit row names the true value before.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('level_enrolment_rules'))`); err != nil {
			return err
		}
		rules, err := ruleListOf(ctx, tx)
		if err != nil {
			return err
		}
		out.Rules = rules
		at := slices.IndexFunc(rules, func(l *epochsv1.EnrolmentRule) bool { return l.LevelId == req.GetLevelId() })
		if at < 0 {
			return status.Error(codes.NotFound, "level")
		}
		rule, changed := rules[at], false
		for _, f := range []struct {
			field string
			now   *bool
			want  *bool
		}{{EnrolStudentAuditField, &rule.Student, req.Student}, {EnrolGuardiansAuditField, &rule.Guardians, req.Guardians},
			{CopyEnrolmentsAuditField, &rule.CopyEnrolments, req.CopyEnrolments}} {
			if f.want == nil || *f.want == *f.now {
				continue
			}
			text := func(on bool) string { return rule.Name + ": " + strconv.FormatBool(on) }
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
				SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: f.field, Before: text(*f.now), After: text(*f.want)}); err != nil {
				return err
			}
			*f.now, changed = *f.want, true
		}
		if !changed {
			return nil
		}
		if err := SetEnrolmentRule(ctx, tx, now, p.UserID, rule); err != nil {
			return err
		}
		// A message without fields always marshals.
		payload, _ := proto.Marshal(&epochsv1.EnrolmentRulesChanged{})
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: EnrolmentRulesEventType,
			EntityID: audit.SchoolID, RowVersion: now.UnixMicro(), Payload: payload})
	})
	if err != nil {
		return nil, r.s.done("saving who enrols", err)
	}
	return out, nil
}

// PriorityAuditField is the field of the audit row of the school's default for the priority of grades (action SETTINGS_CHANGED, subject
// the school): "NONE", "LAST_OF_LEVEL" or the grades, "10,11".
const PriorityAuditField = "epoch_place_priority"

var schoolRules = map[string]epochsv1.PriorityRule{
	"NONE": epochsv1.PriorityRule_PRIORITY_RULE_NONE, "LAST_OF_LEVEL": epochsv1.PriorityRule_PRIORITY_RULE_LAST_OF_LEVEL,
	"GRADES": epochsv1.PriorityRule_PRIORITY_RULE_GRADES,
}

// placePriority reads the school's default and what it gives in each time grid.
func placePriority(ctx context.Context, db catalog.DB) (*epochsv1.PlacePriority, []*epochsv1.GridPriority, error) {
	rows, err := db.Query(ctx, `SELECT coalesce(s.rule, 'NONE'), coalesce(s.grades, '{}'), g.time_grid_id::text, school_priority_grades(g.time_grid_id)
		FROM time_grids g LEFT JOIN epoch_priority_settings s ON true ORDER BY g.time_grid_id`)
	if err != nil {
		return nil, nil, err
	}
	p := &epochsv1.PlacePriority{}
	grids, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.GridPriority, error) {
		var g epochsv1.GridPriority
		var rule string
		err := r.Scan(&rule, &p.Grades, &g.GridId, &g.Grades)
		p.Rule = schoolRules[rule]
		return &g, err
	})
	return p, grids, err
}

// GetPlacePriority reads the school's default for the priority of grades. See the contract in enrolment_rules.proto.
func (r *EnrolmentRuleService) GetPlacePriority(ctx context.Context, _ *epochsv1.GetPlacePriorityRequest) (*epochsv1.GetPlacePriorityResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	p, grids, err := placePriority(ctx, r.s.pool)
	if err != nil {
		return nil, r.s.done("reading the priority", err)
	}
	return &epochsv1.GetPlacePriorityResponse{Priority: p, Grids: grids}, nil
}

// SavePlacePriority changes that default. See the contract in enrolment_rules.proto.
func (r *EnrolmentRuleService) SavePlacePriority(ctx context.Context, req *epochsv1.SavePlacePriorityRequest) (*epochsv1.SavePlacePriorityResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forAdmin(p); err != nil {
		return nil, err
	}
	grades, err := offerings.PriorityGrades(req.GetPriority(), epochsv1.PriorityRule_PRIORITY_RULE_NONE, epochsv1.PriorityRule_PRIORITY_RULE_LAST_OF_LEVEL, epochsv1.PriorityRule_PRIORITY_RULE_GRADES)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SavePlacePriorityResponse{}
	err = r.s.command(ctx, p, req.GetIdempotencyKey(), "SavePlacePriority", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('epoch_priority_settings'))`); err != nil {
			return err
		}
		was, _, err := placePriority(ctx, tx)
		if err != nil {
			return err
		}
		// What is settled keeps the default of before.
		if _, err := offerings.SettlePriority(ctx, tx, now, ""); err != nil {
			return err
		}
		if err := SetPlacePriority(ctx, tx, req.GetPriority().GetRule(), grades); err != nil {
			return err
		}
		if out.Priority, out.Grids, err = placePriority(ctx, tx); err != nil {
			return err
		}
		before, after := priorityText(was), priorityText(out.Priority)
		if before == after {
			return nil
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: PriorityAuditField, Before: before, After: after}); err != nil {
			return err
		}
		// A message without fields always marshals.
		payload, _ := proto.Marshal(&epochsv1.EnrolmentRulesChanged{})
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: EnrolmentRulesEventType,
			EntityID: audit.SchoolID, RowVersion: now.UnixMicro(), Payload: payload})
	})
	if err != nil {
		return nil, r.s.done("saving the priority", err)
	}
	return out, nil
}

func priorityText(p *epochsv1.PlacePriority) string {
	if p.GetRule() != epochsv1.PriorityRule_PRIORITY_RULE_GRADES {
		return ruleName(p.GetRule())
	}
	grades := make([]string, len(p.GetGrades()))
	for i, g := range p.GetGrades() {
		grades[i] = strconv.Itoa(int(g))
	}
	return strings.Join(grades, ",")
}

func ruleName(rule epochsv1.PriorityRule) string {
	for name, r := range schoolRules {
		if r == rule {
			return name
		}
	}
	return ""
}

// SetPlacePriority writes the school's default.
func SetPlacePriority(ctx context.Context, tx pgx.Tx, rule epochsv1.PriorityRule, grades []int32) error {
	_, err := tx.Exec(ctx, `INSERT INTO epoch_priority_settings (rule, grades) VALUES ($1, coalesce($2::smallint[], '{}'))
		ON CONFLICT (only_row) DO UPDATE SET rule = EXCLUDED.rule, grades = EXCLUDED.grades`, ruleName(rule), grades)
	return err
}

// SetEnrolmentRule writes who enrols the students of a level, by a person or "" for the demo's seed.
func SetEnrolmentRule(ctx context.Context, tx pgx.Tx, now time.Time, by string, r *epochsv1.EnrolmentRule) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO level_enrolment_rules (level_id, student, guardians, updated_by, updated_at, copy_enrolments) VALUES ($1::uuid, $2, $3, NULLIF($4, '')::uuid, $5, $6)
		ON CONFLICT (level_id) DO UPDATE SET student = EXCLUDED.student, guardians = EXCLUDED.guardians, updated_by = EXCLUDED.updated_by,
		       updated_at = EXCLUDED.updated_at, copy_enrolments = EXCLUDED.copy_enrolments`, r.LevelId, r.Student, r.Guardians, by, now, r.CopyEnrolments)
	return err
}
