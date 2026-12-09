package modules_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Delete and archive (slice 2A.9; UJ-14.S23, E14): a module never offered is deleted with its drafts
// and the rules naming it, its code is never given again; an offered one is archived and restored.

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func fields(title, subjectID string) *epochsv1.ModuleFields {
	return &epochsv1.ModuleFields{Title: title, SubjectId: subjectID, Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 10, Description: "Beschreibung."}
}

func TestDeleteModule(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	simon := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`))
	h1 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	h3 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	del := func(ctx context.Context, id string) error {
		_, err := s.svc.DeleteModule(ctx, &epochsv1.DeleteModuleRequest{IdempotencyKey: key(), ModuleId: id})
		return err
	}
	audited := func(action string) int {
		return s.count(`SELECT count(*) FROM admin_audit_log WHERE action = $1`, action)
	}

	// Never offered: a draft of it and a module that requires it.
	s.exec(`INSERT INTO module_offerings (module_id, epoch_id, created_at, updated_at) VALUES ($1::uuid, $2::uuid, '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z')`, h3, epoch3)
	other := must(s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: fields("Holzwerkstatt IV", s.subject("Werken"))})).Module
	if _, err := s.svc.SetModuleRules(lukas, &epochsv1.SetModuleRulesRequest{IdempotencyKey: key(), ModuleId: other.Id, Rules: []*epochsv1.ModuleRule{needs(h3)}}); err != nil {
		t.Fatal(err)
	}
	m := must(s.svc.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: h3})).Module
	if m.EverOffered || m.Archived {
		t.Fatalf("flags of a never offered module: %v", m)
	}

	// Another teacher, an unknown module and a bad ID are refused; nothing changes.
	if err := del(simon, h3); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher: %v", err)
	}
	if err := del(lukas, "4b5c4a7e-0000-4000-8000-000000000000"); code(err) != codes.NotFound {
		t.Errorf("unknown: %v", err)
	}
	if err := del(lukas, "x"); code(err) != codes.InvalidArgument {
		t.Errorf("bad ID: %v", err)
	}
	if _, err := s.svc.DeleteModule(lukas, &epochsv1.DeleteModuleRequest{IdempotencyKey: "x", ModuleId: h3}); code(err) != codes.InvalidArgument {
		t.Errorf("bad key: %v", err)
	}
	if s.count(`SELECT count(*) FROM modules WHERE module_id = $1::uuid`, h3) != 1 || audited("MODULE_DELETED") != 0 {
		t.Fatal("a refused call changed something")
	}

	epoch1 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 1`)
	s.exec(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'RELEASED', '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z')`, h1, epoch1)
	// A module offered once cannot be deleted, a cancelled offering counts too; a draft does not.
	if err := del(lukas, h1); code(err) != codes.FailedPrecondition || message(err) != "offered" {
		t.Errorf("offered: %v", err)
	}
	cancelled := must(s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: fields("Abgesagt", "")})).Module
	s.exec(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'CANCELLED', '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z', now())`, cancelled.Id, epoch3)
	if err := del(lukas, cancelled.Id); code(err) != codes.FailedPrecondition {
		t.Errorf("cancelled: %v", err)
	}

	// S23: deleted with its draft and the rule naming it; one audit row; no notice.
	notices := s.count(`SELECT count(*) FROM notifications`)
	if err := del(lukas, h3); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM modules WHERE module_id = $1::uuid`, h3) != 0 ||
		s.count(`SELECT count(*) FROM module_offerings WHERE module_id = $1::uuid`, h3) != 0 ||
		s.count(`SELECT count(*) FROM module_rules WHERE requires_module_id = $1::uuid`, h3) != 0 {
		t.Error("the module, its draft or the rule naming it is still there")
	}
	if got := must(s.svc.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: other.Id})).Module; len(got.Rules) != 0 {
		t.Errorf("rules of the other module: %v", got.Rules)
	}
	if audited("MODULE_DELETED") != 1 || s.count(`SELECT count(*) FROM notifications`) != notices {
		t.Error("one audit row and no notice expected")
	}
	if _, err := s.svc.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: h3}); code(err) != codes.NotFound {
		t.Errorf("read after delete: %v", err)
	}
	// The code WER-003 is never given again: the next module of Werken follows Holzwerkstatt IV's code.
	next := must(s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: fields("Neu", s.subject("Werken"))})).Module
	if next.Code == "WER-003" || next.Code <= other.Code {
		t.Errorf("code after a delete: %s (after %s)", next.Code, other.Code)
	}
	// The school admin deletes any module of the school.
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	if err := del(karin, next.Id); err != nil {
		t.Errorf("admin: %v", err)
	}
}

func TestArchiveModule(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	simon := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`))
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	h1 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	archive := func(ctx context.Context, id string) (*epochsv1.Module, error) {
		out, err := s.svc.ArchiveModule(ctx, &epochsv1.ArchiveModuleRequest{IdempotencyKey: key(), ModuleId: id})
		return out.GetModule(), err
	}
	restore := func(ctx context.Context, id string) (*epochsv1.Module, error) {
		out, err := s.svc.RestoreModule(ctx, &epochsv1.RestoreModuleRequest{IdempotencyKey: key(), ModuleId: id})
		return out.GetModule(), err
	}
	listed := func(ctx context.Context, archived bool, all bool) bool {
		var mods []*epochsv1.Module
		if all {
			mods = must(s.svc.ListAllModules(ctx, &epochsv1.ListAllModulesRequest{Archived: archived})).Modules
		} else {
			mods = must(s.svc.ListMyModules(ctx, &epochsv1.ListMyModulesRequest{Archived: archived})).Modules
		}
		for _, m := range mods {
			if m.Id == h1 {
				return true
			}
		}
		return false
	}
	s.exec(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
		SELECT $1::uuid, epoch_id, 'RELEASED', '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z' FROM epochs WHERE number = 1`, h1)
	offerings := s.count(`SELECT count(*) FROM module_offerings WHERE module_id = $1::uuid`, h1)
	if offerings == 0 || !listed(lukas, false, false) {
		t.Fatal("the seed: Holzwerkstatt I is offered and listed")
	}

	if _, err := archive(simon, h1); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher archives: %v", err)
	}
	if _, err := restore(simon, h1); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher restores: %v", err)
	}
	if _, err := archive(lukas, "4b5c4a7e-0000-4000-8000-000000000000"); code(err) != codes.NotFound {
		t.Errorf("unknown: %v", err)
	}
	if _, err := archive(lukas, "x"); code(err) != codes.InvalidArgument {
		t.Errorf("bad ID: %v", err)
	}

	m, err := archive(lukas, h1)
	if err != nil || !m.Archived || !m.EverOffered {
		t.Fatalf("archive: %v %v", m, err)
	}
	// Gone from both lists, shown under Archiviert; the offerings are unchanged.
	if listed(lukas, false, false) || listed(lukas, false, true) || !listed(lukas, true, false) || !listed(lukas, true, true) {
		t.Error("lists after archiving")
	}
	if s.count(`SELECT count(*) FROM module_offerings WHERE module_id = $1::uuid`, h1) != offerings {
		t.Error("an offering changed")
	}
	// Archiving twice changes nothing and writes no second audit row.
	if m, err = archive(karin, h1); err != nil || !m.Archived {
		t.Fatalf("archive again: %v %v", m, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'MODULE_ARCHIVED'`); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	if m, err = restore(lukas, h1); err != nil || m.Archived || !listed(lukas, false, false) || listed(lukas, true, false) {
		t.Fatalf("restore: %v %v", m, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'MODULE_RESTORED'`); n != 1 {
		t.Errorf("%d restore audit rows", n)
	}
	// The school admin archives and restores any module.
	if _, err := archive(karin, h1); err != nil {
		t.Errorf("admin archives: %v", err)
	}
	if _, err := restore(karin, h1); err != nil {
		t.Errorf("admin restores: %v", err)
	}
	if s.count(`SELECT count(*) FROM notifications`) != 0 {
		t.Error("nobody is notified")
	}
}
