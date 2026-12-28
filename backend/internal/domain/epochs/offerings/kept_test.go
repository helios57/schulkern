package offerings_test

import (
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// REQ-CUST-SAFE-012: the cancel of a teacher from whom a pickup restriction keeps a child says the same whether the child is in the offering or not: it
// is a request to the school admin with the number of the others, and nobody loses the module by it.
func TestCancelOffering_neverSaysWhetherAKeptChildIsInIt(t *testing.T) {
	s := newSite(t)
	admin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	teacher := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`))
	epoch, with, without := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), s.released(admin, "G1", 0), s.released(admin, "G2", 0)
	child := s.students(1)[0]
	s.enrol(child, epoch, with, "CONFIRMED")
	_, guard := namedfx.Named(t, teacher, s.pool, s.clk, child)
	for name, id := range map[string]string{"with her": with, "without her": without} {
		for _, req := range []*epochsv1.CancelOfferingRequest{{OnlyIfEmpty: true}, {Preview: true}, {}, {OverrideReason: "Krank"}} {
			req.IdempotencyKey, req.OfferingId = key(), id
			got, err := s.svc.CancelOffering(guard(teacher, "/schulkern.epochs.v1.CatalogService/CancelOffering", req), req)
			if req.OverrideReason == "" && !req.OnlyIfEmpty && !req.Preview {
				if code(err) != codes.InvalidArgument {
					t.Errorf("%s, no reason: %v", name, err)
				}
				continue
			}
			if err != nil || got.Enrolments != 0 || got.Requested != (req.OverrideReason != "") || got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
				t.Errorf("%s: %v: %v %v", name, req, got, err)
			}
		}
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, with); n != 1 {
		t.Error("she lost her module")
	}
}
