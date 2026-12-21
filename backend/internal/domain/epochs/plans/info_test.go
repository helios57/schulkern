package plans_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The offering page of slice 2B.3 against a clone of the fixtures (UJ-15.S11, S25, UJ-14.S2, S20, S21,
// S24): the module's texts, the topic, the week programme with the current week, the rules evaluated
// for the student, her own enrolment; a removal is undone by picking the offering again.

// UJ-15.S25 UJ-14.S2 UJ-14.S20 UJ-14.S24
func TestOfferingInfo(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	theater := s.offer("Theater", 1, 4, 5, 6, true)
	draft := s.offer("Zeichnen", 2, 3, 3, 0, false)
	ctx := context.Background()

	// A draft does not exist for a student.
	if _, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: draft}); code(err) != codes.NotFound {
		t.Fatalf("draft: %v", err)
	}
	if _, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("bad id: %v", err)
	}
	if _, err := s.svc.GetOfferingInfo(ctx, &epochsv1.GetOfferingInfoRequest{OfferingId: math}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}

	// The texts of the module, a room, a topic and the rules of the module.
	moduleID := s.id(`SELECT module_id::text FROM modules WHERE title = 'Mathematik: Prozentrechnen'`)
	other := s.id(`SELECT module_id::text FROM modules WHERE title = 'Theater'`)
	grade := s.id(`SELECT grade::text FROM student_enrollments WHERE student_id = (SELECT student_id FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1) LIMIT 1`)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE modules SET completion_criteria = 'Anwesenheit', learning_goals = ARRAY['Ziel A', 'Ziel B'], additional_info = 'Rechner mitbringen' WHERE module_id = $1::uuid`, []any{moduleID}},
		{`UPDATE module_offerings SET topic = 'Prozente im Alltag', room_id = (SELECT room_id FROM rooms ORDER BY name LIMIT 1) WHERE offering_id = $1::uuid`, []any{math}},
		{`INSERT INTO module_rules (module_id, kind, grade_from, grade_to) SELECT $1::uuid, 'GRADE_RANGE', 12, 12 WHERE $2 <> '12'`, []any{moduleID, grade}},
		{`INSERT INTO module_rules (module_id, kind, requires_module_id) VALUES ($1::uuid, 'PREREQUISITE', $2::uuid)`, []any{moduleID, other}},
		{`INSERT INTO module_rules (module_id, kind) VALUES ($1::uuid, 'AGREEMENT')`, []any{moduleID}},
	} {
		if _, err := s.pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	// Week 1 and week 3 have a text; the others stay empty.
	for _, w := range []string{"2026-10-26", "2026-11-09"} {
		if _, err := s.pool.Exec(ctx, `INSERT INTO offering_weeks (offering_id, week_start, topic) VALUES ($1::uuid, $2::date, 'Thema ' || $2)`, math, w); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: math})
	if err != nil {
		t.Fatal(err)
	}
	if got.Epoch.Id != epoch || got.Offering.Id != math || got.Offering.Fields.Topic != "Prozente im Alltag" || got.Offering.RoomName == "" ||
		got.CompletionCriteria != "Anwesenheit" || len(got.LearningGoals) != 2 || got.AdditionalInfo != "Rechner mitbringen" || got.Description == "" {
		t.Fatalf("texts: %v", got)
	}
	if len(got.Weeks) != 2 || got.Weeks[0].Position != 1 || got.Weeks[1].Position != 3 || got.Weeks[0].Current {
		t.Fatalf("weeks: %v", got.Weeks)
	}
	if len(got.Rules) != 3 || got.Enrolment != nil || len(got.ClashWith) != 0 {
		t.Fatalf("rules or enrolment: %v", got)
	}
	// Grade range (met only inside it), the prerequisite (Theater not attended) and the agreement: none is met.
	for _, r := range got.Rules {
		if r.Met {
			t.Errorf("rule met: %v", r)
		}
	}

	// On the first day of Epoch 2's week 1 that week is the current one.
	s.clock.Set(s.clock.Now().AddDate(0, 0, 21))
	if got, err = s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: math}); err != nil || !got.Weeks[0].Current {
		t.Fatalf("current week: %v %v", got, err)
	}
	s.clock.Set(s.clock.Now().AddDate(0, 0, -21))

	// Her enrolment and the choice that holds the window of Theater; the grade rule is met in her grade.
	made, err := s.enrol(nora, math, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE module_rules SET grade_from = $2::int, grade_to = $2::int WHERE module_id = $1::uuid AND kind = 'GRADE_RANGE'`, moduleID, grade); err != nil {
		t.Fatal(err)
	}
	got, err = s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: math})
	if err != nil || got.Enrolment.Id != made.Enrolment.Id || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || got.Plan.TotalTenths != 0 {
		t.Fatalf("enrolled: %v %v", got, err)
	}
	if !got.Rules[0].Met || got.Rules[0].Rule.Kind != epochsv1.RuleKind_RULE_KIND_GRADE_RANGE {
		t.Fatalf("grade rule: %v", got.Rules)
	}
	if got, err = s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: theater}); err != nil || len(got.ClashWith) != 1 || got.ClashWith[0].EnrolmentId != made.Enrolment.Id {
		t.Fatalf("clash: %v %v", got, err)
	}

	// UJ-15.S25: a removal is undone by picking the offering again: the same enrolment, as it was.
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: made.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	back, err := s.enrol(nora, math, "")
	if err != nil || back.Enrolment.Id != made.Enrolment.Id || back.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || back.Plan.TotalTenths != 0 {
		t.Fatalf("undo: %v %v", back, err)
	}

	// UJ-14.S2 UJ-14.S20: a change of the module's texts tells the screens of its released offerings.
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, moduleID)
	before := s.id(`SELECT count(*)::text FROM domain_events WHERE type = $1`, offerings.EventType)
	mods := modules.NewService(s.pool, s.clock, nil)
	if _, err := mods.UpdateModule(s.as(teacher), &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: moduleID, Fields: &epochsv1.ModuleFields{
		Title: "Mathematik: Prozentrechnen", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 20, Description: "Neu."}}); err != nil {
		t.Fatal(err)
	}
	if after := s.id(`SELECT count(*)::text FROM domain_events WHERE type = $1`, offerings.EventType); after == before {
		t.Fatalf("no event after the change: %s", after)
	}
	if got, _ = s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: math}); got.Description != "Neu." || got.Offering.WorkloadTenths != 15 {
		t.Fatalf("new description, own workload: %v", got)
	}
}
