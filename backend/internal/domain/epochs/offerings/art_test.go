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
