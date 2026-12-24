package people_test

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/testfx"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// UJ-10.S52: what the start page of a guardian says about her rights is what holds. A change planned for a later day and replaced before that day
// is no news; one without a reason is not saved at all (UJ-17.S8).
func TestRightsNews_onlyWhatHolds(t *testing.T) {
	s := newSite(t) // 2027-01-11
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	was := s.child(retoUser, mael).GetRights()
	version := int64(0)
	save := func(n int, flags *corev1.GuardianFlags, day int, reason string) error {
		_, err := s.svc.SetGuardianFlags(s.as("UP-09"), &corev1.SetGuardianFlagsRequest{IdempotencyKey: key(n), StudentId: mael, GuardianId: reto, Flags: flags,
			RowVersion: version, ValidFrom: ymd(2027, 1, day), Reason: reason})
		if err == nil {
			version = int64(s.count(`SELECT max(row_version) FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, mael, reto))
		}
		return err
	}
	info := &corev1.GuardianFlags{InfoOnly: true}
	s.want("without a reason", save(1, info, 20, "  "), codes.InvalidArgument, "reason")
	if n := s.count(`SELECT count(*) FROM guardian_link_history WHERE change = 'FLAGS'`); n != 0 {
		t.Errorf("%d changes without a reason", n)
	}
	if err := save(2, info, 20, "Entscheid"); err != nil {
		t.Fatal(err)
	}
	if err := save(3, was, 11, "Zurückgezogen"); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2027, 1, 21, 9, 0, 0, 0, testfx.FixtureStart().Location()))
	if c := s.child(retoUser, mael); c.GetRightsBefore() != nil || !c.GetRights().GetCustody() {
		t.Errorf("a change that never came is news: %v before, %v now", c.GetRightsBefore(), c.GetRights())
	}
	if err := save(4, info, 21, "Entscheid"); err != nil {
		t.Fatal(err)
	}
	if c := s.child(retoUser, mael); c.GetRightsBefore() == nil || !c.GetRights().GetInfoOnly() {
		t.Errorf("a change that holds is no news: %v", c)
	}
}
