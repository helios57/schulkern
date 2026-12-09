package offerings_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-14.E14: an archived module takes no new offering and no copied one, and its offerings are
// skipped when an epoch's offerings are copied; what exists stays.
func TestOfferings_archivedModule(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	h1 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	sourceEpoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	made, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: h1,
		Fields: &epochsv1.OfferingFields{EpochId: sourceEpoch, NoFixedTime: true}})
	if err != nil {
		t.Fatal(err)
	}
	source := made.Offering.Id
	target := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 4`)
	before := s.count(`SELECT count(*) FROM module_offerings WHERE module_id = $1::uuid`, h1)

	if _, err := s.pool.Exec(context.Background(), `UPDATE modules SET archived_at = '2026-10-06T10:00:00Z' WHERE module_id = $1::uuid`, h1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: h1,
		Fields: &epochsv1.OfferingFields{EpochId: target, NoFixedTime: true}}); code(err) != codes.FailedPrecondition || message(err) != "module_archived" {
		t.Errorf("create: %v", err)
	}
	if _, err := s.svc.CopyOffering(lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: source, EpochId: target}); code(err) != codes.FailedPrecondition || message(err) != "module_archived" {
		t.Errorf("copy: %v", err)
	}
	// The epoch copy skips it (or finds nothing else to copy).
	if _, err := s.svc.CopyEpochOfferings(karin, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: sourceEpoch, TargetEpochId: target}); err != nil && code(err) != codes.FailedPrecondition {
		t.Errorf("copy epoch: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE module_id = $1::uuid`, h1); n != before {
		t.Errorf("%d offerings of the module, was %d", n, before)
	}
}
