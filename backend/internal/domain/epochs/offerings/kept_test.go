package offerings_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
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
			if err != nil || got.Enrolments != 0 || !got.Held || got.Requested != (req.OverrideReason != "") || got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
				t.Errorf("%s: %v: %v %v", name, req, got, err)
			}
		}
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, with); n != 1 {
		t.Error("she lost her module")
	}
	// Whoever decides reads that the offering has enrolments where it has some.
	list, err := override.NewService(s.pool, s.clk, slog.New(slog.DiscardHandler), s.svc.Overrides(), nil).ListOverrideRequests(admin, &corev1.ListOverrideRequestsRequest{})
	if err != nil || len(list.Requests) != 2 {
		t.Fatalf("the requests: %v %v", list, err)
	}
	for _, r := range list.Requests {
		if want := r.TargetId == with; slices.Contains(r.Warnings, offerings.WarningHasEnrolments) != want {
			t.Errorf("the warning, with her %v: %v", want, r.Warnings)
		}
	}
}

// REQ-CUST-SAFE-012: the change of an offering, its preview, and the settings after a save count the others only.
func TestUpdateOffering_countsNoKeptChild(t *testing.T) {
	s := newSite(t)
	admin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	epoch, id := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), s.released(admin, "G1", 0)
	two := s.students(2)
	for _, child := range two {
		s.enrol(child, epoch, id, "CONFIRMED")
	}
	settings := s.settingsService()
	uses := func(ctx context.Context) (n int32) {
		got, err := settings.GetSchoolSettings(ctx, &corev1.GetSchoolSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range got.Settings.TimeWindows {
			n += w.Enrolments
		}
		return n
	}
	got, err := s.svc.GetOffering(admin, &epochsv1.GetOfferingRequest{OfferingId: id})
	if err != nil {
		t.Fatal(err)
	}
	all := uses(admin)
	_, guard := namedfx.Named(t, admin, s.pool, s.clk, two[0])
	for _, most := range []int32{0, 1} { // one place is enough for the one she reads of
		req := &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: id, Fields: got.Offering.Fields, Preview: true}
		req.Fields.MaxParticipants = most
		ctx := guard(admin, "/schulkern.epochs.v1.CatalogService/UpdateOffering", req)
		out, err := s.svc.UpdateOffering(ctx, req)
		// Every lower maximum asks for a reason, whether it is below the real number or not.
		if err != nil || out.Effect.Enrolments != 1 || out.Effect.Confirmed != 1 || len(out.Warnings) != int(most) {
			t.Errorf("a maximum of %d: %v %v", most, out, err)
		}
		if n := uses(ctx); all == 0 || n >= all {
			t.Errorf("the settings count %d enrolments, of %d", n, all)
		}
	}
	// With it the offering is below its confirmed students: nobody loses the place, her answer does not say it, and the office reads the exception.
	req := &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: id, Fields: got.Offering.Fields, OverrideReason: "Kleiner Raum"}
	req.Fields.MaxParticipants = 1
	out, err := s.svc.UpdateOffering(guard(admin, "/schulkern.epochs.v1.CatalogService/UpdateOffering", req), req)
	if err != nil || out.Offering.Overridden || out.Offering.Fields.MaxParticipants != 1 {
		t.Errorf("saved: %v %v", out, err)
	}
	if got, err = s.svc.GetOffering(admin, &epochsv1.GetOfferingRequest{OfferingId: id}); err != nil || !got.Offering.Overridden {
		t.Errorf("the office reads %v %v", got, err)
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, id); n != 2 {
		t.Errorf("%d confirmed", n)
	}
}
