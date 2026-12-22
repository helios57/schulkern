package offerings_test

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// heldAndChanged offers Holzwerkstatt III in Epoch 1 and releases it, then changes the module after that epoch has ended.
func (s *site) heldAndChanged(f *epochsv1.OfferingFields, to *epochsv1.ModuleFields) (offering, module string) {
	s.t.Helper()
	admin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	module = s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	f.EpochId = s.id(`SELECT epoch_id::text FROM epochs WHERE number = 1`)
	made, err := s.svc.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: f,
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module)})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.svc.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatal(err)
	}
	after := time.Date(2026, 10, 20, 10, 0, 0, 0, clock.Zurich)
	mods := modules.NewService(s.pool, clocktest.NewFakeClock(after), slog.New(slog.NewTextHandler(io.Discard, nil)))
	to.Title, to.Description = "Holzwerkstatt III", "Holz."
	if _, err := mods.UpdateModule(admin, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: module, Fields: to}); err != nil {
		s.t.Fatal(err)
	}
	return made.Offering.Id, module
}

// UJ-17.E97, UJ-14.E38; REQ-CUST-ACAD-007: an offering held without a fixed time whose module has become an Angebot since does not
// stop the copy of its epoch: it is left out and named, the others are copied. Its single copy is refused with the reason.
func TestCopy_anOfferingOfThePastWithoutATime(t *testing.T) {
	s := newSite(t)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	epoch1, epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 1`), s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	ruth := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	if _, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: ruth,
		ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`),
		Fields:   &epochsv1.OfferingFields{EpochId: epoch1, Weekday: 2, FirstWindow: 1, LastWindow: 1}}); err != nil {
		t.Fatal(err)
	}
	held, module := s.heldAndChanged(&epochsv1.OfferingFields{NoFixedTime: true, GroupLabel: "G1"}, &epochsv1.ModuleFields{Kind: epochsv1.ModuleKind_MODULE_KIND_OFFER})

	copied, err := s.svc.CopyEpochOfferings(karin, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: epoch1, TargetEpochId: epoch3})
	if err != nil || copied.Copied != 1 || len(copied.LeftOut) != 1 {
		t.Fatalf("the copy of the epoch: %v %v", copied, err)
	}
	if o := copied.LeftOut[0]; o.OfferingId != held || o.ModuleTitle != "Holzwerkstatt III" || o.GroupLabel != "G1" || o.Reason != "offer_needs_time" ||
		len(o.TeacherNames) != 1 || o.TeacherNames[0] != "Lukas Meier" {
		t.Errorf("left out: %v", o)
	}
	if s.count(`SELECT count(*) FROM module_offerings WHERE epoch_id = $1::uuid`, epoch3) != 1 || s.count(`SELECT count(*) FROM module_offerings WHERE module_id = $1::uuid`, module) != 1 {
		t.Error("a draft of the offering that was left out")
	}
	if _, err := s.svc.CopyOffering(karin, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: held, EpochId: epoch3}); code(err) != codes.InvalidArgument || message(err) != "offer_needs_time" {
		t.Errorf("the single copy: %v", err)
	}
}

// REQ-CUST-ACAD-039: a copy of an offering of the past takes the module's Art of today over, unless a teacher had chosen another one.
func TestCopy_theArtOfThePast(t *testing.T) {
	guided := epochsv1.ModuleKind_MODULE_KIND_GUIDED
	for name, c := range map[string]struct {
		choose         bool
		held, nowadays string
	}{
		"taken over": {false, "Werkstatt", "Atelier"},
		"chosen":     {true, "Raum", "Raum"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
			art := map[string]string{}
			for i, label := range []string{"Input", "Werkstatt", "Atelier", "Raum"} {
				art[label] = s.id(`INSERT INTO offering_types (grid_id, label, kind, position) SELECT time_grid_id, $1, 'GUIDED', $2 FROM time_grids WHERE is_default RETURNING type_id::text`, label, i)
			}
			s.id(`UPDATE modules SET type_label = 'Werkstatt' WHERE title = 'Holzwerkstatt III' RETURNING module_id::text`)
			f := &epochsv1.OfferingFields{Weekday: 3, FirstWindow: 1, LastWindow: 1}
			if c.choose {
				f.TypeId = art["Raum"]
			}
			held, _ := s.heldAndChanged(f, &epochsv1.ModuleFields{Kind: guided, WorkloadTenths: 20, TypeLabel: "Atelier"})
			got, err := s.svc.GetOffering(karin, &epochsv1.GetOfferingRequest{OfferingId: held})
			if err != nil || got.Offering.TypeLabel != c.held || !got.Offering.KeepsPast || got.Offering.TypeFromModule == c.choose {
				t.Fatalf("held with: %v %v", got, err)
			}
			copied, err := s.svc.CopyOffering(karin, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: held, EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)})
			if err != nil || copied.Offering.TypeLabel != c.nowadays || copied.Offering.KeepsPast || (copied.Offering.Fields.TypeId != "") != c.choose {
				t.Fatalf("the copy: %v %v", copied, err)
			}
			// In the ended epoch a teacher can still choose the module's Art of today: from then on it is her choice.
			change := got.Offering.Fields
			change.TypeId = art["Atelier"]
			changed, err := s.svc.UpdateOffering(karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: held, Fields: change})
			if err != nil || changed.Offering.TypeLabel != "Atelier" || changed.Offering.TypeFromModule || !changed.Offering.KeepsPast {
				t.Errorf("another Art in the ended epoch: %v %v", changed, err)
			}
		})
	}
}

// REQ-CUST-ACAD-039: a draft of an ended epoch that moves to another one saves the Art its form shows: none, so it takes the module's of
// today over, or the old one when the teacher picks it again.
func TestUpdate_aDraftLeavesTheEndedEpoch(t *testing.T) {
	for again, want := range map[bool]string{false: "Atelier", true: "Werkstatt"} {
		s := newSite(t)
		karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
		for i, label := range []string{"Input", "Werkstatt", "Atelier"} {
			s.id(`INSERT INTO offering_types (grid_id, label, kind, position) SELECT time_grid_id, $1, 'GUIDED', $2 FROM time_grids WHERE is_default RETURNING type_id::text`, label, i)
		}
		s.id(`UPDATE modules SET type_label = 'Werkstatt' WHERE title = 'Holzwerkstatt III' RETURNING module_id::text`)
		held, _ := s.heldAndChanged(&epochsv1.OfferingFields{Weekday: 3, FirstWindow: 1, LastWindow: 1}, &epochsv1.ModuleFields{Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 20, TypeLabel: "Atelier"})
		s.id(`UPDATE module_offerings SET status = 'DRAFT', released_at = NULL WHERE offering_id = $1::uuid RETURNING offering_id::text`, held)
		got, err := s.svc.GetOffering(karin, &epochsv1.GetOfferingRequest{OfferingId: held})
		if err != nil || got.Offering.TypeLabel != "Werkstatt" {
			t.Fatalf("held with: %v %v", got, err)
		}
		f := got.Offering.Fields
		f.EpochId = s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
		if !again {
			f.TypeId = ""
		}
		moved, err := s.svc.UpdateOffering(karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: held, Fields: f})
		if err != nil || moved.Offering.TypeLabel != want || moved.Offering.KeepsPast || moved.Offering.TypeFromModule || (moved.Offering.Fields.TypeId != "") != again {
			t.Errorf("picked again %v: %v %v", again, moved, err)
		}
	}
}
