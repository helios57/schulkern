package offerings_test

import (
	"testing"

	"google.golang.org/grpc/codes"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// REQ-CUST-ACAD-039, DATA-MODEL §4: an offering names an Art of its grid and its module's kind; the Art of another
// grid or kind is refused, a change of grid clears the choice, and a copy keeps it.
func TestOfferings_theArtOfAnOffering(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	other := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1)::uuid) RETURNING time_grid_id::text`)
	art := s.id(`INSERT INTO offering_types (grid_id, label, kind, position) VALUES ($1::uuid, 'Input', 'GUIDED', 1) RETURNING type_id::text`, def)
	wrong := s.id(`INSERT INTO offering_types (grid_id, label, kind, position) VALUES ($1::uuid, 'Blockzeit', 'STUDY_TIME', 1) RETURNING type_id::text`, def)
	fields := &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: true, TypeId: wrong}
	if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: fields}); code(err) != codes.InvalidArgument {
		t.Fatalf("an Art of another kind: %v", err)
	}
	fields.TypeId = art
	made, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: fields})
	if err != nil || made.Offering.TypeLabel != "Input" || made.Offering.Fields.TypeId != art {
		t.Fatalf("an Art of its grid: %v %v", made, err)
	}
	copied, err := s.svc.CopyOffering(lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, EpochId: epoch3})
	if err != nil || copied.Offering.Fields.TypeId != art {
		t.Fatalf("the copy keeps the Art: %v %v", copied, err)
	}
	fields.GridId = other
	moved, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, Fields: fields})
	if err != nil || moved.Offering.Fields.GridId != other || moved.Offering.Fields.TypeId != "" {
		t.Fatalf("a change of grid clears the Art: %v %v", moved, err)
	}
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid AND type_id IS NULL`, made.Offering.Id); n != 1 {
		t.Errorf("stored: %d", n)
	}
}

// UJ-14.S33, S34, E33; REQ-CUST-ACAD-007, -039: an offering of the *Modulform Angebot* has a fixed time and no weekly hours; an
// offering without an Art of its own takes over the one of its module when its grid has it for the kind, else the first one.
func TestOfferings_theModulformAngebotAndTheArtOfTheModule(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	other := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1)::uuid) RETURNING time_grid_id::text`)
	s.id(`INSERT INTO offering_types (grid_id, label, kind, position) VALUES ($1::uuid, 'Angebot', 'OFFER', 1) RETURNING type_id::text`, def)
	cook := s.id(`INSERT INTO offering_types (grid_id, label, kind, position) VALUES ($1::uuid, 'Kochen', 'OFFER', 2) RETURNING type_id::text`, def)
	outside := s.id(`INSERT INTO offering_types (grid_id, label, kind, position) VALUES ($1::uuid, 'draussen', 'OFFER', 1) RETURNING type_id::text`, other)
	module := s.id(`INSERT INTO modules (code, title, kind, description, owner_user_id, created_at, updated_at, type_label)
		VALUES ('MOD-901', 'Kochen für Gross und Klein', 'OFFER', 'Kochen.', $1::uuid, '2026-10-01T10:00:00Z', '2026-10-01T10:00:00Z', 'kochen') RETURNING module_id::text`, lukasID)
	create := func(f *epochsv1.OfferingFields) (*epochsv1.Offering, error) {
		f.EpochId = epoch
		out, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: f})
		return out.GetOffering(), err
	}
	if _, err := create(&epochsv1.OfferingFields{NoFixedTime: true}); code(err) != codes.InvalidArgument || message(err) != "offer_needs_time" {
		t.Fatalf("without a fixed time: %v", err)
	}
	if _, err := create(&epochsv1.OfferingFields{Weekday: 3, OwnStart: "14:00", OwnEnd: "15:00", WorkloadTenths: 10}); code(err) != codes.InvalidArgument || message(err) != "workload" {
		t.Fatalf("with weekly hours: %v", err)
	}
	o, err := create(&epochsv1.OfferingFields{Weekday: 3, OwnStart: "14:00", OwnEnd: "15:00"})
	if err != nil || o.WorkloadTenths != 0 || o.ModuleKind != epochsv1.ModuleKind_MODULE_KIND_OFFER {
		t.Fatalf("an Angebot: %v %v", o, err)
	}
	if o.TypeId != cook || o.TypeLabel != "Kochen" || o.Fields.TypeId != "" {
		t.Errorf("the Art of the module: %q %q, chosen %q", o.TypeId, o.TypeLabel, o.Fields.TypeId)
	}
	update := func(f *epochsv1.OfferingFields) (*epochsv1.Offering, error) {
		f.EpochId = epoch
		out, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, Fields: f})
		return out.GetOffering(), err
	}
	if _, err := update(&epochsv1.OfferingFields{NoFixedTime: true}); code(err) != codes.InvalidArgument || message(err) != "offer_needs_time" {
		t.Errorf("a change to no fixed time: %v", err)
	}
	moved, err := update(&epochsv1.OfferingFields{Weekday: 3, OwnStart: "14:00", OwnEnd: "15:00", GridId: other})
	if err != nil || moved.TypeId != outside || moved.TypeLabel != "draussen" {
		t.Errorf("a grid without the Art shows the first of the Modulform: %v %v", moved, err)
	}
	// A cancelled offering without a fixed time, older than the change to *Angebot*, is not copied into a new one without a time.
	old := s.id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 'CANCELLED', '2026-10-01T10:00:00Z', '2026-10-01T10:00:00Z', '2026-10-01T10:00:00Z') RETURNING offering_id::text`, module, epoch)
	s.id(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid) RETURNING user_id::text`, old, lukasID)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	if _, err := s.svc.CopyOffering(lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: old, EpochId: epoch3}); code(err) != codes.InvalidArgument || message(err) != "offer_needs_time" {
		t.Errorf("a copy without a fixed time: %v", err)
	}
}
