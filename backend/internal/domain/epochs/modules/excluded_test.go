package modules_test

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-14.S22 (slice 2G.6; REQ-CUST-ACAD-028): the author and the school admin mark a module as not counting; one audit row per change, none for
// saving the same again, nobody is told, and the live event of its released offerings goes out. Another teacher is denied.
func TestAModuleThatDoesNotCount(t *testing.T) {
	s := newSite(t)
	id := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	author := s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, id)
	m := must(s.svc.GetModule(s.as(author), &epochsv1.GetModuleRequest{ModuleId: id})).Module
	if m.ExcludedFromEvaluation {
		t.Fatal("a module counts until it is marked")
	}
	f := &epochsv1.ModuleFields{Title: m.Title, SubjectId: m.SubjectId, Kind: m.Kind, WorkloadTenths: m.WorkloadTenths, Description: m.Description, Code: m.Code}
	save := func(user string, excluded bool) (*epochsv1.Module, error) {
		g := proto.CloneOf(f)
		g.ExcludedFromEvaluation = &excluded
		r, err := s.svc.UpdateModule(s.as(user), &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: g})
		return r.GetModule(), err
	}
	rows := func(action string) int {
		return s.count(`SELECT count(*) FROM admin_audit_log WHERE action = $1 AND after_value LIKE '%Holzwerkstatt I%'`, action)
	}
	told := s.count(`SELECT count(*) FROM notifications`)
	for range 2 {
		if got, err := save(author, true); err != nil || !got.ExcludedFromEvaluation {
			t.Fatalf("marked: %v %v", got, err)
		}
	}
	// A form that does not know the mark leaves it as it is.
	if got, err := s.svc.UpdateModule(s.as(author), &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: f}); err != nil || !got.Module.ExcludedFromEvaluation {
		t.Fatalf("an older form: %v %v", got, err)
	}
	other := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 AND user_id <> $3::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), int32(authz.RoleSchoolAdmin), author)
	if _, err := save(other, false); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher: %v", err)
	}
	if rows("MODULE_NOT_COUNTED") != 1 || rows("MODULE_COUNTED") != 0 {
		t.Errorf("%d and %d audit rows", rows("MODULE_NOT_COUNTED"), rows("MODULE_COUNTED"))
	}
	if got, err := save(s.only(authz.RoleSchoolAdmin, 0), false); err != nil || got.ExcludedFromEvaluation || rows("MODULE_COUNTED") != 1 {
		t.Errorf("the school admin takes the mark away: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != told {
		t.Errorf("%d people told", n-told)
	}
	made := must(s.svc.CreateModule(s.as(author), &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: &epochsv1.ModuleFields{Title: "Blockzeit", Kind: f.Kind,
		WorkloadTenths: 10, Description: "Text.", ExcludedFromEvaluation: proto.Bool(true)}})).Module
	if !made.ExcludedFromEvaluation {
		t.Error("a new module may be marked at once")
	}
}
