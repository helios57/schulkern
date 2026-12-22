package offerings_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-14.E33, REQ-CUST-ACAD-007: a module becomes an *Angebot* while its teacher saves an offering of it without a fixed time. The
// save holds the module, the change of the Modulform locks it, so one of the two is refused, whatever comes first: an *Angebot*
// without a fixed time never exists.
func TestOfferings_theModulformAndAnOfferingWithoutATimeRace(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt III'`))
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	mods := modules.NewService(s.pool, clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich)), slog.New(slog.NewTextHandler(io.Discard, nil)))
	kind := func(k epochsv1.ModuleKind, tenths int32) error {
		_, err := mods.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: module,
			Fields: &epochsv1.ModuleFields{Title: "Holzwerkstatt III", Kind: k, WorkloadTenths: tenths, Description: "Holz."}})
		return err
	}
	timed := &epochsv1.OfferingFields{EpochId: epoch, Weekday: 1, FirstWindow: 1, LastWindow: 1}
	for round := range 8 {
		// An existing offering with a time and a new one without: both ways of a save meet the change of the Modulform.
		if err := kind(epochsv1.ModuleKind_MODULE_KIND_GUIDED, 20); err != nil {
			t.Fatal(err)
		}
		if _, err := s.pool.Exec(context.Background(), `DELETE FROM module_offerings WHERE module_id = $1::uuid`, module); err != nil {
			t.Fatal(err)
		}
		made, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: timed})
		if err != nil {
			t.Fatal(err)
		}
		none := &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: true}
		var toOffer, created, updated error
		var wg sync.WaitGroup
		wg.Go(func() { toOffer = kind(epochsv1.ModuleKind_MODULE_KIND_OFFER, 0) })
		wg.Go(func() {
			_, created = s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: none})
		})
		wg.Go(func() {
			_, updated = s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, Fields: none})
		})
		wg.Wait()
		for what, err := range map[string]error{"kind": toOffer, "create": created, "update": updated} {
			if c := code(err); c != codes.OK && c != codes.FailedPrecondition && c != codes.InvalidArgument {
				t.Errorf("round %d, %s: %v", round, what, err)
			}
		}
		if n := s.count(`SELECT count(*) FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
			WHERE m.module_id = $1::uuid AND m.kind = 'OFFER' AND o.weekday IS NULL`, module); n != 0 {
			t.Fatalf("round %d: %d offerings of an Angebot without a fixed time (kind %v, create %v, update %v)", round, n, toOffer, created, updated)
		}
	}
}
