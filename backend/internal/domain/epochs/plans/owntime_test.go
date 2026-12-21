package plans_test

import (
	"slices"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// offerOwn creates and releases an offering with its own start and end time (slice 2A.12).
func (s *site) offerOwn(module string, weekday int, start, end string) string {
	s.t.Helper()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`),
			Weekday: int32(weekday), OwnStart: start, OwnEnd: end}})
	if err != nil {
		s.t.Fatalf("own time %s: %v", module, err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatalf("release %s: %v", module, err)
	}
	return made.Offering.Id
}

// UJ-15.E20 UJ-15.E22: an own time clashes by its real times with a window choice and with another
// own time; touching ends are no clash (W4 ends 14:30, Zeichnen begins 14:30), and one that overlaps no
// window still clashes with another own time at the same hour.
func TestEnrol_ownTimeClashesByRealTimes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	garden := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true) // 13:30-14:30
	holz := s.offerOwn("Holzwerkstatt III", 1, "13:45", "15:15")
	draw := s.offerOwn("Zeichnen", 1, "14:30", "15:00")
	run := s.offerOwn("Theater", 1, "16:00", "16:45")
	if got, err := s.enrol(nora, garden, ""); err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("the window choice: %v %v", got, err)
	}

	// The page names the clash with the real times before the tap.
	info, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: holz})
	if err != nil || len(info.ClashWith) != 1 || info.ClashWith[0].StartsAt != "13:30" || info.ClashWith[0].EndsAt != "14:30" ||
		!slices.Contains(info.Warnings, plans.WarnClash) {
		t.Fatalf("clash before the tap: %v %v", info, err)
	}
	got, err := s.enrol(nora, holz, "")
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || !slices.Contains(got.Enrolment.Warnings, plans.WarnClash) {
		t.Fatalf("overlap: %v %v", got, err)
	}
	// Removed again, the next own time begins where the choice ends: no warning, confirmed at once.
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: got.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	if info, err = s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: draw}); err != nil || len(info.ClashWith) != 0 {
		t.Fatalf("touching ends before the tap: %v %v", info, err)
	}
	got, err = s.enrol(nora, draw, "")
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || len(got.Enrolment.Warnings) != 0 {
		t.Fatalf("touching ends: %v %v", got, err)
	}
	// Two own times that overlap clash with each other.
	if info, err = s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: holz}); err != nil || len(info.ClashWith) != 2 {
		t.Fatalf("own time against own time: %v %v", info, err)
	}
	// An own time after the last window clashes with nothing.
	if info, err = s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: run}); err != nil || len(info.ClashWith) != 0 {
		t.Fatalf("after the last window: %v %v", info, err)
	}
}
