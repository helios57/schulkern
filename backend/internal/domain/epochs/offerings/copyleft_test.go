package offerings_test

import (
	"slices"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-17.S30, UJ-11.S4 (Go): a copy brings nobody back who has left. The draft has no lead teacher, the answer and the list name it as a
// to-do, a release needs a reason, and the school admin gives it to somebody, who is told; whoever left is not.
func TestCopy_withoutATeacherWhoLeft(t *testing.T) {
	s := newSite(t)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	petraID := s.id(`SELECT user_id::text FROM users WHERE email = 'petra.lang@example.ch'`)
	from, to := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`), s.id(`SELECT epoch_id::text FROM epochs WHERE number = 4`)
	made := func(module, second string) {
		t.Helper()
		if _, err := s.svc.CreateOffering(s.as(lukasID), &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
			Fields: &epochsv1.OfferingFields{EpochId: from, NoFixedTime: true, SecondTeacherId: second}}); err != nil {
			t.Fatal(err)
		}
	}
	made("Holzwerkstatt I", "")
	made("Holzwerkstatt II", petraID)
	s.exec(`UPDATE users SET roles = 0, status = 'LOCKED' WHERE user_id = $1::uuid`, lukasID)
	before := s.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid`, lukasID)
	copied, err := s.svc.CopyEpochOfferings(karin, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: from, TargetEpochId: to})
	if err != nil || copied.Copied != 2 || len(copied.LeftOut) != 0 || len(copied.WithoutLead) != 2 || copied.WithoutLead[0].Reason != "teacher_left" ||
		len(copied.WithoutLead[0].TeacherNames) != 0 {
		t.Fatalf("the copy: %v, %v", copied, err)
	}
	if n := s.count(`SELECT count(*) FROM module_offering_teachers t JOIN module_offerings o USING (offering_id) WHERE o.epoch_id = $1::uuid AND t.user_id = $2::uuid`, to, lukasID); n != 0 {
		t.Errorf("he teaches %d copies", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid`, lukasID); n != before {
		t.Errorf("he was told %d times", n-before)
	}
	list, err := s.svc.ListEpochOfferings(karin, &epochsv1.ListEpochOfferingsRequest{EpochId: to})
	if err != nil || len(list.Offerings) != 2 || !list.Offerings[0].NoLead || !list.Offerings[1].NoLead {
		t.Fatalf("the list: %v, %v", list, err)
	}
	o := list.Offerings[0]
	if len(o.TeacherNames) != 0 {
		o = list.Offerings[1]
	}
	held, err := s.svc.ReleaseOffering(karin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id})
	if err != nil || !slices.Equal(held.Warnings, []string{offerings.WarningNoLead}) || held.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT {
		t.Fatalf("a release without a teacher: %v, %v", held, err)
	}
	saved, err := s.svc.UpdateOffering(karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, Fields: o.Fields, TeacherId: petraID})
	if err != nil || saved.Offering.NoLead || !slices.Equal(saved.Offering.TeacherNames, []string{"Petra Lang"}) {
		t.Fatalf("given to Petra: %v, %v", saved, err)
	}
	if _, n := s.params(offerings.KindTeacherAdded, petraID); n == 0 {
		t.Error("Petra was not told")
	}
	if got, err := s.svc.ReleaseOffering(karin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id}); err != nil || len(got.Warnings) != 0 {
		t.Errorf("released: %v, %v", got, err)
	}
}
