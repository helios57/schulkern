package modules_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The rules of a module (slice 2A.3; UJ-14.S3, S4, E8, UJ-02.E3): saved and read back, never
// blocking; a prerequisite cycle over 1, 2 and 3 hops is FAILED_PRECONDITION and nothing changes.

func grade(from, to int32) *epochsv1.ModuleRule {
	return &epochsv1.ModuleRule{Kind: epochsv1.RuleKind_RULE_KIND_GRADE_RANGE, GradeFrom: from, GradeTo: to}
}

func needs(id string) *epochsv1.ModuleRule {
	return &epochsv1.ModuleRule{Kind: epochsv1.RuleKind_RULE_KIND_PREREQUISITE, RequiredModuleId: id}
}

func agreement() *epochsv1.ModuleRule {
	return &epochsv1.ModuleRule{Kind: epochsv1.RuleKind_RULE_KIND_AGREEMENT}
}

func TestModuleRules(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	simon := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`))
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	h1 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	h2 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	h3 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	set := func(ctx context.Context, id string, rules ...*epochsv1.ModuleRule) (*epochsv1.Module, error) {
		out, err := s.svc.SetModuleRules(ctx, &epochsv1.SetModuleRulesRequest{IdempotencyKey: key(), ModuleId: id, Rules: rules})
		return out.GetModule(), err
	}
	rulesOf := func(id string) []*epochsv1.ModuleRule {
		return must(s.svc.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: id})).Module.Rules
	}

	// S3: a grade range; a second one is refused as one list, the new list replaces the old.
	m, err := set(lukas, h2, grade(10, 11))
	if err != nil || len(m.Rules) != 1 || m.Rules[0].GradeFrom != 10 || m.Rules[0].GradeTo != 11 {
		t.Fatalf("grade: %v %v", m, err)
	}
	if m, err = set(lukas, h2, grade(9, 9)); err != nil || len(m.Rules) != 1 || m.Rules[0].GradeFrom != 9 {
		t.Fatalf("replaced: %v %v", m, err)
	}
	// S4: Holzwerkstatt III requires II; the answer names its title and code; all three kinds sort.
	m, err = set(lukas, h3, agreement(), needs(h2), needs(h1), grade(3, 11))
	if err != nil || len(m.Rules) != 4 || m.Rules[0].Kind != epochsv1.RuleKind_RULE_KIND_GRADE_RANGE ||
		m.Rules[1].RequiredModuleTitle != "Holzwerkstatt I" || m.Rules[2].RequiredModuleCode != "WER-002" ||
		m.Rules[3].Kind != epochsv1.RuleKind_RULE_KIND_AGREEMENT {
		t.Fatalf("three kinds: %v %v", m, err)
	}
	if got := rulesOf(h3); len(got) != 4 {
		t.Errorf("read back: %v", got)
	}
	if _, err := set(lukas, h3, needs(h2)); err != nil || len(rulesOf(h3)) != 1 {
		t.Fatalf("back to one: %v", err)
	}

	// E3: II requires III (2 hops: III -> II -> III) is a cycle; then through a third module (3 hops).
	before := rulesOf(h2)
	if _, err := set(lukas, h2, needs(h3)); code(err) != codes.FailedPrecondition || message(err) != "prerequisite_cycle" {
		t.Errorf("2 hops: %v", err)
	}
	if got := rulesOf(h2); len(got) != len(before) {
		t.Errorf("a refused change saved something: %v", got)
	}
	if _, err := set(lukas, h1, needs(h1)); code(err) != codes.FailedPrecondition {
		t.Errorf("itself: %v", err)
	}
	if _, err := set(lukas, h2, needs(h1)); err != nil { // III -> II -> I
		t.Fatal(err)
	}
	if _, err := set(lukas, h1, needs(h3)); code(err) != codes.FailedPrecondition { // I -> III -> II -> I
		t.Errorf("3 hops: %v", err)
	}
	// The same module twice is not a cycle; a shared prerequisite (diamond) is no cycle either.
	if _, err := set(lukas, h3, needs(h2), needs(h1)); err != nil {
		t.Errorf("diamond: %v", err)
	}
	// Clearing is allowed.
	if m, err := set(lukas, h3); err != nil || len(m.Rules) != 0 {
		t.Errorf("clear: %v %v", m, err)
	}

	// The refusals.
	for name, rules := range map[string][]*epochsv1.ModuleRule{
		"from above to":      {grade(11, 10)},
		"above 12":           {grade(9, 13)},
		"negative":           {grade(-1, 3)},
		"two grades":         {grade(8, 9), grade(7, 9)},
		"two agreements":     {agreement(), agreement()},
		"module twice":       {needs(h1), needs(h1)},
		"no such module":     {needs(key())},
		"not a module id":    {needs("x")},
		"unknown kind":       {{}},
		"empty prerequisite": {{Kind: epochsv1.RuleKind_RULE_KIND_PREREQUISITE}},
	} {
		if _, err := set(lukas, h3, rules...); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := set(lukas, "x"); code(err) != codes.InvalidArgument {
		t.Errorf("module id: %v", err)
	}
	if _, err := set(lukas, key()); code(err) != codes.NotFound {
		t.Errorf("no module: %v", err)
	}
	if _, err := set(simon, h3, agreement()); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher: %v", err)
	}
	if _, err := set(karin, h3, agreement()); err != nil {
		t.Errorf("school admin: %v", err)
	}
	if _, err := s.svc.SetModuleRules(context.Background(), &epochsv1.SetModuleRulesRequest{IdempotencyKey: key(), ModuleId: h3}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.SetModuleRules(lukas, &epochsv1.SetModuleRulesRequest{IdempotencyKey: "x", ModuleId: h3}); code(err) != codes.InvalidArgument {
		t.Errorf("key: %v", err)
	}

	// A repeated request with the same key answers the first time's result.
	k := key()
	req := &epochsv1.SetModuleRulesRequest{IdempotencyKey: k, ModuleId: h1, Rules: []*epochsv1.ModuleRule{agreement()}}
	a := must(s.svc.SetModuleRules(lukas, req))
	b := must(s.svc.SetModuleRules(lukas, req))
	if len(a.Module.Rules) != 1 || len(b.Module.Rules) != 1 {
		t.Errorf("idempotent: %v %v", a, b)
	}

	// The module is deleted: its rules go with it (and those that require it).
	s.id(`WITH d AS (DELETE FROM modules WHERE module_id = $1::uuid RETURNING 1) SELECT count(*)::text FROM d`, h2)
	if n := s.id(`SELECT count(*)::text FROM module_rules WHERE module_id = $1::uuid OR requires_module_id = $1::uuid`, h2); n != "0" {
		t.Errorf("rules of a deleted module: %s", n)
	}
}

// UJ-14.E8: the code stays when the subject changes; a code other than the module's own is refused.
func TestModules_codeStays(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	technik, werken := s.subject("Technik"), s.subject("Werken")
	m := must(s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: &epochsv1.ModuleFields{
		Title: "Werkstatt: Velo flicken", SubjectId: technik, Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 10, Description: "x"}})).Module
	fields := func(code string) *epochsv1.ModuleFields {
		return &epochsv1.ModuleFields{Title: m.Title, SubjectId: werken, Kind: m.Kind, WorkloadTenths: 10, Description: "x", Code: code}
	}
	upd := func(code string) (*epochsv1.Module, error) {
		out, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: m.Id, Fields: fields(code)})
		return out.GetModule(), err
	}
	if _, err := upd("WER-099"); code(err) != codes.InvalidArgument || message(err) != "code" {
		t.Errorf("another code: %v", err)
	}
	if got := must(s.svc.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: m.Id})).Module; got.SubjectName != "Technik" {
		t.Errorf("a refused update changed the subject: %v", got)
	}
	got, err := upd(m.Code)
	if err != nil || got.Code != "TEC-001" || got.SubjectName != "Werken" {
		t.Errorf("subject change: %v %v", got, err)
	}
	// The next module of Technik gets TEC-002: the number was not given back.
	n := must(s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: &epochsv1.ModuleFields{
		Title: "Zweites", SubjectId: technik, Kind: m.Kind, WorkloadTenths: 10, Description: "x"}})).Module
	if n.Code != "TEC-002" {
		t.Errorf("next code %s", n.Code)
	}
}

func TestModuleRules_databaseDown(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	s.pool.Close()
	if _, err := s.svc.SetModuleRules(lukas, &epochsv1.SetModuleRulesRequest{IdempotencyKey: key(), ModuleId: key()}); code(err) != codes.Internal {
		t.Errorf("set: %v", err)
	}
}
