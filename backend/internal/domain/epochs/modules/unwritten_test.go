package modules_test

import (
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-14.S23, S33, E36: a change of a module that cannot be written to the end (a table fails under it) answers INTERNAL and leaves
// the module, its offerings, its rules and the audit trail as they were; with the table back the same change works. The change of the
// Modulform is the longest one: it takes hours from a confirmed plan, so it reads and writes in every table named here.
func TestModules_aChangeIsWrittenWholeOrNotAtAll(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	holz := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	needed := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	free := must(s.svc.CreateModule(karin, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: &epochsv1.ModuleFields{
		Title: "Nie angeboten", SubjectId: s.subject("Werken"), Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 10, Description: "x"}})).Module.Id
	offering := s.timed(holz, 2)
	s.exec(`WITH p AS (INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, state, created_at, updated_at)
			SELECT (SELECT student_id FROM students WHERE last_name = 'Keller' AND user_id IS NOT NULL), epoch_id, 22, 24, 'CONFIRMED', released_at, released_at
			FROM module_offerings WHERE offering_id = $1::uuid RETURNING plan_id)
		INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) SELECT plan_id, $1::uuid, 'CONFIRMED', '2026-10-01T10:00:00Z', '2026-10-01T10:00:00Z' FROM p`, offering)

	state := func() string {
		return s.id(`SELECT (SELECT string_agg(m::text, E'\n' ORDER BY module_id) FROM modules m) || (SELECT string_agg(o::text, E'\n' ORDER BY offering_id) FROM module_offerings o)
			|| (SELECT coalesce(string_agg(r::text, E'\n' ORDER BY r::text), '') FROM module_rules r) || (SELECT count(*) FROM admin_audit_log) || '/' || (SELECT count(*) FROM notifications)`)
	}
	for _, c := range []struct {
		name   string
		call   func(k string) error
		tables []string
	}{
		{"the Modulform", func(k string) error {
			_, err := s.svc.UpdateModule(karin, &epochsv1.UpdateModuleRequest{IdempotencyKey: k, ModuleId: holz, OverrideReason: "Zählt nicht mehr.",
				Fields: &epochsv1.ModuleFields{Title: "Holz", SubjectId: s.id(`SELECT subject_id::text FROM modules WHERE module_id = $1::uuid`, holz),
					Kind: epochsv1.ModuleKind_MODULE_KIND_OFFER, Description: "Holz."}})
			return err
		}, []string{"processed_commands", "epochs", "enrolments", "epoch_plans", "admin_audit_log", "student_guardians", "notifications", "domain_events"}},
		{"the rules", func(k string) error {
			_, err := s.svc.SetModuleRules(karin, &epochsv1.SetModuleRulesRequest{IdempotencyKey: k, ModuleId: holz, Rules: []*epochsv1.ModuleRule{needs(needed)}})
			return err
		}, []string{"module_rules", "domain_events"}},
		{"the archive", func(k string) error {
			_, err := s.svc.ArchiveModule(karin, &epochsv1.ArchiveModuleRequest{IdempotencyKey: k, ModuleId: free})
			return err
		}, []string{"admin_audit_log", "module_rules"}},
		{"the removal", func(k string) error {
			_, err := s.svc.DeleteModule(karin, &epochsv1.DeleteModuleRequest{IdempotencyKey: k, ModuleId: free})
			return err
		}, []string{"module_offerings", "admin_audit_log"}},
	} {
		k := key()
		before := state()
		for _, table := range c.tables {
			s.exec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
			if err := c.call(k); code(err) != codes.Internal || message(err) != "internal" {
				t.Errorf("%s without %s: %v", c.name, table, err)
			}
			s.exec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
			if state() != before {
				t.Errorf("%s without %s left something behind", c.name, table)
			}
		}
		if err := c.call(k); err != nil || state() == before {
			t.Errorf("%s with every table back: %v", c.name, err)
		}
	}
}
