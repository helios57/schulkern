package plans_test

import (
	"testing"

	"google.golang.org/grpc/codes"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-17.S79, REQ-CUST-ACAD-043: a rule change that fails in the middle (the rule rows, the audit row, the notices, the live
// events) answers INTERNAL and leaves the rules as they were, for the save and for the removal of the last rule; saving
// the same rules again changes and tells nobody.
func TestGridRules_writesThatFail(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	admin := s.as(w.admin)
	grade := int32(s.count(`SELECT grade::integer FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1`, w.student))
	rule := &epochsv1.GridGradeRule{Grade: grade}

	save := func(rules ...*epochsv1.GridGradeRule) error {
		_, err := s.saveRules(admin, w.upper, rules...)
		return err
	}
	for _, c := range []struct{ table, op string }{
		{"grid_grade_rules", "INSERT"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if err := save(rule); code(err) != codes.Internal {
			t.Errorf("save with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if s.count(`SELECT count(*)::integer FROM grid_grade_rules`) != 0 || s.seesOffering(w.user, w.offering) {
		t.Fatal("a failed save left a rule")
	}
	if err := save(rule); err != nil {
		t.Fatalf("the save once the database works: %v", err)
	}
	notices := s.count(`SELECT count(*)::integer FROM notifications`)
	if err := save(rule); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*)::integer FROM notifications`) != notices {
		t.Error("the same rules again told somebody")
	}

	for _, c := range []struct{ table, op string }{
		{"grid_grade_rules", "DELETE"}, {"admin_audit_log", "INSERT"}, {"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if err := save(); code(err) != codes.Internal {
			t.Errorf("removal with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if s.count(`SELECT count(*)::integer FROM grid_grade_rules`) != 1 || !s.seesOffering(w.user, w.offering) {
		t.Fatal("a failed removal took the rule away")
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if s.seesOffering(w.user, w.offering) {
		t.Error("the removal did not hide the offering again")
	}
}
