package offerings_test

import (
	"log/slog"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Whichever statement of a page fails, the page says so: it never shows a part of the offerings as the whole.
func TestReads_everyFailedStatement(t *testing.T) {
	s := newSite(t)
	admin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	module, epoch := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`), s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	made, err := s.svc.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module),
		Fields: &epochsv1.OfferingFields{EpochId: epoch, Weekday: 2, FirstWindow: 3, LastWindow: 3}})
	if err != nil {
		t.Fatal(err)
	}
	pool, cut := testfx.Faulty(t, s.pool)
	svc := offerings.NewService(pool, s.clk, slog.New(slog.DiscardHandler))
	every := func(what string, do func() error) { t.Helper(); cut.EveryStatement(t, s.pool, what, `SELECT 'x'`, do) }
	every("GetOffering", func() error {
		_, err := svc.GetOffering(admin, &epochsv1.GetOfferingRequest{OfferingId: made.Offering.Id})
		return err
	})
	every("ListEpochOfferings", func() error {
		_, err := svc.ListEpochOfferings(admin, &epochsv1.ListEpochOfferingsRequest{EpochId: epoch})
		return err
	})
	every("GetWeekProgramme", func() error {
		_, err := svc.GetWeekProgramme(admin, &epochsv1.GetWeekProgrammeRequest{OfferingId: made.Offering.Id})
		return err
	})
}
