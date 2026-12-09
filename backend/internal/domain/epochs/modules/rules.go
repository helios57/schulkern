package modules

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Module rules (slice 2A.3; UJ-14.S3, S4, UJ-02.E3): a grade range, the modules to have attended
// and *Nur nach Absprache*. A rule never blocks an enrolment; only a prerequisite cycle is refused.

// ruleKinds maps the proto kinds to the stored ones.
var ruleKinds = map[epochsv1.RuleKind]string{
	epochsv1.RuleKind_RULE_KIND_GRADE_RANGE:  "GRADE_RANGE",
	epochsv1.RuleKind_RULE_KIND_PREREQUISITE: "PREREQUISITE",
	epochsv1.RuleKind_RULE_KIND_AGREEMENT:    "AGREEMENT",
}

func ruleKindOf(stored string) epochsv1.RuleKind {
	for k, s := range ruleKinds {
		if s == stored {
			return k
		}
	}
	return epochsv1.RuleKind_RULE_KIND_UNSPECIFIED
}

// loadRules fills the rules of the modules: the grade range, the prerequisites by title, the agreement.
func loadRules(ctx context.Context, db Querier, mods []*epochsv1.Module) error {
	if len(mods) == 0 {
		return nil
	}
	ids := make([]string, len(mods))
	byID := make(map[string]*epochsv1.Module, len(mods))
	for i, m := range mods {
		ids[i], byID[m.Id] = m.Id, m
	}
	rows, err := db.Query(ctx, `
		SELECT r.module_id::text, r.kind, coalesce(r.grade_from, 0)::integer, coalesce(r.grade_to, 0)::integer,
		       coalesce(r.requires_module_id::text, ''), coalesce(q.title, ''), coalesce(q.code, '')
		FROM module_rules r LEFT JOIN modules q ON q.module_id = r.requires_module_id
		WHERE r.module_id = ANY($1::uuid[])
		ORDER BY r.module_id, CASE r.kind WHEN 'GRADE_RANGE' THEN 0 WHEN 'PREREQUISITE' THEN 1 ELSE 2 END, lower(q.title), q.code`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, kind string
		var r epochsv1.ModuleRule
		if err := rows.Scan(&id, &kind, &r.GradeFrom, &r.GradeTo, &r.RequiredModuleId, &r.RequiredModuleTitle, &r.RequiredModuleCode); err != nil {
			return err
		}
		r.Kind = ruleKindOf(kind)
		byID[id].Rules = append(byID[id].Rules, &r)
	}
	return rows.Err()
}

// maxGrade is the highest HarmoS grade (the voluntary 10th school year).
const maxGrade = 12

// cleanRules checks the rules of a module: known kinds, a grade range from at most to within 0 to
// 12, at most one grade range and one agreement, a prerequisite once per module.
func cleanRules(rules []*epochsv1.ModuleRule) error {
	bad := status.Error(codes.InvalidArgument, "rules")
	var grade, agreement bool
	seen := map[string]bool{}
	for _, r := range rules {
		switch r.GetKind() {
		case epochsv1.RuleKind_RULE_KIND_GRADE_RANGE:
			if grade || r.GetGradeFrom() < 0 || r.GetGradeTo() > maxGrade || r.GetGradeFrom() > r.GetGradeTo() {
				return bad
			}
			grade = true
		case epochsv1.RuleKind_RULE_KIND_PREREQUISITE:
			id := r.GetRequiredModuleId()
			if !isUUID(id) || seen[id] {
				return bad
			}
			seen[id] = true
		case epochsv1.RuleKind_RULE_KIND_AGREEMENT:
			if agreement {
				return bad
			}
			agreement = true
		default:
			return bad
		}
	}
	return nil
}

// ErrCycle is the answer to prerequisites that lead back to the module.
func errCycle() error { return status.Error(codes.FailedPrecondition, "prerequisite_cycle") }

// reaches reports whether the module is reachable from the required modules over the stored
// prerequisites of the other modules (the module's own rows are being replaced and cannot lie on a
// path that ends at it).
func reaches(ctx context.Context, tx pgx.Tx, moduleID string, required []string) (bool, error) {
	var found bool
	err := tx.QueryRow(ctx, `
		WITH RECURSIVE reach(id) AS (
			SELECT unnest($2::uuid[])
			UNION
			SELECT r.requires_module_id FROM module_rules r JOIN reach ON r.module_id = reach.id
			WHERE r.kind = 'PREREQUISITE' AND r.module_id <> $1::uuid
		)
		SELECT EXISTS (SELECT 1 FROM reach WHERE id = $1::uuid)`, moduleID, required).Scan(&found)
	return found, err
}

// SetRules replaces the rules of a module in the caller's transaction (a prerequisite cycle is
// FAILED_PRECONDITION, an unknown required module INVALID_ARGUMENT).
func SetRules(ctx context.Context, tx pgx.Tx, now time.Time, moduleID string, rules []*epochsv1.ModuleRule) error {
	if err := cleanRules(rules); err != nil {
		return err
	}
	// One lock for all rule changes: two teachers cannot each close a cycle with the other's rule.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('module_rules'))`); err != nil {
		return err
	}
	var required []string
	for _, r := range rules {
		if r.GetKind() == epochsv1.RuleKind_RULE_KIND_PREREQUISITE {
			if r.GetRequiredModuleId() == moduleID {
				return errCycle()
			}
			required = append(required, r.GetRequiredModuleId())
		}
	}
	if len(required) > 0 {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM modules WHERE module_id = ANY($1::uuid[])`, required).Scan(&n); err != nil {
			return err
		}
		if n != len(required) {
			return status.Error(codes.InvalidArgument, "rules")
		}
		cycle, err := reaches(ctx, tx, moduleID, required)
		if err != nil {
			return err
		}
		if cycle {
			return errCycle()
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM module_rules WHERE module_id = $1::uuid`, moduleID); err != nil {
		return err
	}
	for _, r := range rules {
		var err error
		switch r.GetKind() {
		case epochsv1.RuleKind_RULE_KIND_GRADE_RANGE:
			_, err = tx.Exec(ctx, `INSERT INTO module_rules (module_id, kind, grade_from, grade_to) VALUES ($1::uuid, 'GRADE_RANGE', $2, $3)`,
				moduleID, r.GetGradeFrom(), r.GetGradeTo())
		case epochsv1.RuleKind_RULE_KIND_PREREQUISITE:
			_, err = tx.Exec(ctx, `INSERT INTO module_rules (module_id, kind, requires_module_id) VALUES ($1::uuid, 'PREREQUISITE', $2::uuid)`,
				moduleID, r.GetRequiredModuleId())
		default:
			_, err = tx.Exec(ctx, `INSERT INTO module_rules (module_id, kind) VALUES ($1::uuid, 'AGREEMENT')`, moduleID)
		}
		if err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE modules SET updated_at = $2, row_version = row_version + 1 WHERE module_id = $1::uuid`, moduleID, now)
	return err
}

// SetModuleRules replaces the rules of a module of the caller (the school admin's: any).
func (s *Service) SetModuleRules(ctx context.Context, req *epochsv1.SetModuleRulesRequest) (*epochsv1.SetModuleRulesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetModuleId()) {
		return nil, status.Error(codes.InvalidArgument, "module_id")
	}
	if err := cleanRules(req.GetRules()); err != nil {
		return nil, err
	}
	out := &epochsv1.SetModuleRulesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetModuleRules", out, func(tx pgx.Tx, now time.Time) error {
		var owner string
		err := tx.QueryRow(ctx, `SELECT coalesce(owner_user_id::text, '') FROM modules WHERE module_id = $1::uuid FOR UPDATE`, req.GetModuleId()).Scan(&owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "module")
		}
		if err != nil {
			return err
		}
		if !mayEdit(p, owner) {
			return status.Error(codes.PermissionDenied, "not_owner")
		}
		if err := SetRules(ctx, tx, now, req.GetModuleId(), req.GetRules()); err != nil {
			return err
		}
		if err := touchOfferings(ctx, tx, now, req.GetModuleId()); err != nil {
			return err
		}
		out.Module, err = one(ctx, tx, p, req.GetModuleId())
		return err
	})
	if err != nil {
		return nil, s.done("setting the rules of a module", err)
	}
	return out, nil
}
