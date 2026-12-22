package modules_test

import (
	"slices"
	"testing"

	"google.golang.org/grpc/codes"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-14.S33, E33; REQ-CUST-ACAD-007: the *Modulform Angebot* counts no weekly hours; a module becomes one only when each of its
// offerings has a fixed time, and the weekly hours of the offerings follow the Modulform.
func TestModules_theModulformAngebot(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	offer, guided := epochsv1.ModuleKind_MODULE_KIND_OFFER, epochsv1.ModuleKind_MODULE_KIND_GUIDED
	tanzen := &epochsv1.ModuleFields{Title: "Tanzen", Kind: offer, WorkloadTenths: 10, Description: "Einfache Tänze."}
	if _, err := s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: tanzen}); code(err) != codes.InvalidArgument || message(err) != "workload" {
		t.Fatalf("an Angebot with WS: %v", err)
	}
	tanzen.WorkloadTenths = 0
	made, err := s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: tanzen})
	if err != nil || made.Module.Kind != offer || made.Module.WorkloadTenths != 0 {
		t.Fatalf("an Angebot: %v %v", made, err)
	}

	// Holzwerkstatt I with an offering without a fixed time in epochs 2 and 3, a cancelled one in 1 and a timed one in 2.
	holz := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	put := func(epoch int, status string, timed bool) string {
		return s.id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, weekday, first_window, last_window, workload_ws, created_at, updated_at)
			SELECT $1::uuid, epoch_id, $3, CASE WHEN $3 <> 'DRAFT' THEN timestamptz '2026-10-06T10:00:00Z' END,
			       CASE WHEN $4 THEN 1 END, CASE WHEN $4 THEN 1 END, CASE WHEN $4 THEN 1 END, 1.5, '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z'
			FROM epochs WHERE number = $2 ORDER BY epoch_id LIMIT 1 RETURNING offering_id::text`, holz, epoch, status, timed)
	}
	put(1, "CANCELLED", false)
	put(2, "RELEASED", false)
	put(3, "DRAFT", false)
	timed := put(2, "RELEASED", true)
	hours := func() string {
		return s.id(`SELECT coalesce(workload_ws::text, 'none') FROM module_offerings WHERE offering_id = $1::uuid`, timed)
	}
	update := func(kind epochsv1.ModuleKind, tenths int32) error {
		_, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: holz,
			Fields: &epochsv1.ModuleFields{Title: "Holzwerkstatt I", Kind: kind, WorkloadTenths: tenths, Description: "Holz."}})
		return err
	}
	if err := update(offer, 0); code(err) != codes.FailedPrecondition || message(err) != "offer_needs_time:2,3" || hours() != "1.5" {
		t.Fatalf("an offering without a fixed time: %v, %s WS", err, hours())
	}
	s.exec(`DELETE FROM module_offerings WHERE module_id = $1::uuid AND weekday IS NULL AND status <> 'CANCELLED'`, holz)
	if err := update(offer, 0); err != nil || hours() != "none" {
		t.Fatalf("to Angebot: %v, %s WS", err, hours())
	}
	if err := update(epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME, 0); err != nil || hours() != "none" {
		t.Fatalf("to Lernzeit: %v, %s WS", err, hours())
	}
	if err := update(guided, 20); err != nil || hours() != "2.0" {
		t.Fatalf("back to Treffpunkt: %v, %s WS", err, hours())
	}
	// Another change of the kind leaves the hours of an offering alone.
	s.exec(`UPDATE module_offerings SET workload_ws = 1.0 WHERE offering_id = $1::uuid`, timed)
	if err := update(epochsv1.ModuleKind_MODULE_KIND_TASKS, 20); err != nil || hours() != "1.0" {
		t.Fatalf("to Selbstauftrag: %v, %s WS", err, hours())
	}
}

// UJ-14.S34; REQ-CUST-ACAD-039: a module names an Art by a label that a time grid has for its Modulform; the label it has stays
// when the school removes that Art, another unknown one is refused.
func TestModules_theArtOfAModule(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	s.exec(`INSERT INTO offering_types (grid_id, label, kind, position)
		SELECT time_grid_id, l.label, l.kind, l.position FROM time_grids, (VALUES ('Werkstatt', 'GUIDED', 1), ('Blockzeit', 'STUDY_TIME', 2)) l(label, kind, position)
		WHERE is_default`)
	create := func(label string) (*epochsv1.Module, error) {
		out, err := s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: &epochsv1.ModuleFields{
			Title: "Schnitzen", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 10, Description: "Holz schnitzen.", TypeLabel: label}})
		return out.GetModule(), err
	}
	for _, label := range []string{"Blockzeit", "Gibt es nicht"} {
		if _, err := create(label); code(err) != codes.InvalidArgument || message(err) != "type_label" {
			t.Errorf("%s: %v", label, err)
		}
	}
	m, err := create(" werkstatt ")
	if err != nil || m.TypeLabel != "Werkstatt" {
		t.Fatalf("the Art as the school wrote it: %v %v", m, err)
	}
	s.exec(`DELETE FROM offering_types WHERE label = 'Werkstatt'`)
	update := func(kind epochsv1.ModuleKind, label string) (*epochsv1.Module, error) {
		out, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: m.Id, Fields: &epochsv1.ModuleFields{
			Title: "Schnitzen", Kind: kind, WorkloadTenths: 10, Description: "Holz.", TypeLabel: label}})
		return out.GetModule(), err
	}
	if got, err := update(epochsv1.ModuleKind_MODULE_KIND_GUIDED, "Werkstatt"); err != nil || got.TypeLabel != "Werkstatt" {
		t.Errorf("the label of a removed Art stays: %v %v", got, err)
	}
	if _, err := update(epochsv1.ModuleKind_MODULE_KIND_TASKS, "Werkstatt"); code(err) != codes.InvalidArgument || message(err) != "type_label" {
		t.Errorf("a removed Art for another Modulform: %v", err)
	}
	if got, err := update(epochsv1.ModuleKind_MODULE_KIND_GUIDED, ""); err != nil || got.TypeLabel != "" {
		t.Errorf("no Art: %v %v", got, err)
	}
	// The Art that keeps the built-in label of its kind is named without one, and only when a time grid has it.
	builtin := func(id, label string) (*epochsv1.Module, error) {
		f := &epochsv1.ModuleFields{Title: "Schnitzen", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 10, Description: "Holz.", TypeLabel: label, TypeBuiltin: true}
		if id == "" {
			out, err := s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: f})
			return out.GetModule(), err
		}
		out, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: f})
		return out.GetModule(), err
	}
	for _, id := range []string{"", m.Id} {
		if _, err := builtin(id, ""); code(err) != codes.InvalidArgument || message(err) != "type_label" {
			t.Errorf("a built-in Art no time grid has: %v", err)
		}
	}
	s.exec(`INSERT INTO offering_types (grid_id, label, kind, position) SELECT time_grid_id, NULL, 'GUIDED', 5 FROM time_grids WHERE is_default`)
	if _, err := builtin("", "Werkstatt"); code(err) != codes.InvalidArgument || message(err) != "type_label" {
		t.Errorf("a label and the built-in one: %v", err)
	}
	for _, id := range []string{"", m.Id} {
		if got, err := builtin(id, ""); err != nil || !got.TypeBuiltin || got.TypeLabel != "" {
			t.Errorf("the built-in Art: %v %v", got, err)
		}
	}
	s.exec(`DELETE FROM offering_types WHERE label IS NULL`)
	if got, err := builtin(m.Id, ""); err != nil || !got.TypeBuiltin {
		t.Errorf("the module keeps a removed built-in Art: %v %v", got, err)
	}
}

// UJ-14.S36; REQ-CUST-ACAD-007: the released offerings of the year name their teachers by last name, so the list says who offers a
// module in an epoch; a draft is no offer.
func TestModules_whoOffersAModule(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	simonID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`)
	holz := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	for epoch, status := range map[int]string{2: "RELEASED", 3: "DRAFT"} {
		o := s.id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
			SELECT $1::uuid, epoch_id, $3, CASE WHEN $3 = 'RELEASED' THEN timestamptz '2026-10-06T10:00:00Z' END, '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z'
			FROM epochs WHERE number = $2 RETURNING offering_id::text`, holz, epoch, status)
		s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id, lead) VALUES ($1::uuid, $2::uuid, true), ($1::uuid, $3::uuid, false)`, o, lukasID, simonID)
	}
	got, err := s.svc.ListAllModules(s.as(lukasID), &epochsv1.ListAllModulesRequest{})
	if err != nil || len(got.Offerings) != 1 {
		t.Fatalf("%v %v", got.GetOfferings(), err)
	}
	want := []string{s.id(`SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, simonID), s.id(`SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, lukasID)}
	if o := got.Offerings[0]; o.EpochNumber != 2 || o.ModuleId != holz || !slices.Equal(o.TeacherNames, want) {
		t.Errorf("epoch %d, %v, want %v", o.EpochNumber, o.TeacherNames, want)
	}
}
