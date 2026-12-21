package plans_test

import (
	"context"
	"slices"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// twoSites writes two sites with a room each and returns the two site IDs and the two room IDs.
func (s *site) twoSites() (sites, rooms [2]string) {
	s.t.Helper()
	for i, name := range []string{"Lernwil", "Spielhausen"} {
		sites[i] = s.id(`INSERT INTO sites (name) VALUES ($1) RETURNING site_id::text`, name)
		rooms[i] = s.id(`INSERT INTO rooms (name, site_id) VALUES ($1, $2::uuid) RETURNING room_id::text`, "Raum "+name, sites[i])
	}
	return sites, rooms
}

// setTravel writes the travel time between two sites (the smaller ID first, as the table has it).
func (s *site) setTravel(a, b string, minutes int) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM site_travel`); err != nil {
		s.t.Fatal(err)
	}
	if minutes == 0 {
		return
	}
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO site_travel (site_a, site_b, minutes) VALUES (least($1::uuid, $2::uuid), greatest($1::uuid, $2::uuid), $3)`, a, b, minutes); err != nil {
		s.t.Fatal(err)
	}
}

// offerAt creates an offering with its own time in a room, releases it with the reason (none: the release may be held back by a warning)
// and returns its ID and the release response.
func (s *site) offerAt(module string, weekday int, start, end, room, reason string) (string, *epochsv1.ReleaseOfferingResponse) {
	return s.offerOn(module, weekday, start, end, room, "", reason)
}

// offerOn is offerAt on a time grid (empty: the default grid).
func (s *site) offerOn(module string, weekday int, start, end, room, grid, reason string) (string, *epochsv1.ReleaseOfferingResponse) {
	s.t.Helper()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`),
			Weekday: int32(weekday), OwnStart: start, OwnEnd: end, RoomId: room, GridId: grid}})
	if err != nil {
		s.t.Fatalf("own time %s: %v", module, err)
	}
	rel, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: reason})
	if err != nil {
		s.t.Fatalf("release %s: %v", module, err)
	}
	return made.Offering.Id, rel
}

// UJ-15.S45 UJ-15.E31 (REQ-CUST-ACAD-050): two offerings at different sites on one day clash when the gap is shorter than the travel time of the
// two sites, in the page before the tap and in the enrolment (PENDING, CLASH); a gap of exactly the travel time, the same site and no
// travel time set are no clash. Nothing blocks.
func TestEnrol_gapShorterThanTravelClashes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	sites, rooms := s.twoSites()
	morning, _ := s.offerAt("Holzwerkstatt I", 1, "09:00", "10:00", rooms[0], "test")
	away, _ := s.offerAt("Zeichnen", 1, "10:30", "11:30", rooms[1], "test")
	near, _ := s.offerAt("Töpfern", 1, "10:30", "11:30", rooms[0], "test")
	before, _ := s.offerAt("Geschichte: Entdeckungen", 1, "07:40", "08:40", rooms[1], "test")
	if got, err := s.enrol(nora, morning, ""); err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("the first pick: %v %v", got, err)
	}
	clashes := func(offering string) bool {
		t.Helper()
		info, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: offering})
		if err != nil {
			t.Fatal(err)
		}
		return len(info.ClashWith) > 0 && slices.Contains(info.Warnings, plans.WarnClash)
	}

	// No travel time: a gap of 30 minutes is free, as before.
	if clashes(away) {
		t.Fatal("no travel time set, and the page warns")
	}
	// 40 minutes between the towns: the gap of 30 is too short, before and after the other offering, and the page names it.
	s.setTravel(sites[0], sites[1], 40)
	if !clashes(away) || !clashes(before) {
		t.Fatal("a gap of 30 minutes against 40 does not warn")
	}
	if clashes(near) {
		t.Fatal("the same site warns")
	}
	// The enrolment is saved as PENDING with CLASH, never refused.
	got, err := s.enrol(nora, away, "")
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || !slices.Contains(got.Enrolment.Warnings, plans.WarnClash) {
		t.Fatalf("the pick over the drive: %v %v", got, err)
	}
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: got.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	// A gap of exactly the travel time is enough; a shorter time at the pair is too.
	s.setTravel(sites[0], sites[1], 30)
	if clashes(away) {
		t.Fatal("a gap of 30 minutes against 30 warns")
	}
	s.setTravel(sites[1], sites[0], 20)
	if clashes(away) {
		t.Fatal("a gap of 30 minutes against 20 warns")
	}
	s.setTravel(sites[0], sites[1], 40)
	if got, err = s.enrol(nora, near, ""); err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || len(got.Enrolment.Warnings) != 0 {
		t.Fatalf("the same site: %v %v", got, err)
	}
}

// UJ-14.E30 (REQ-CUST-ACAD-050): a teacher who teaches at both sites gets TEACHER_BUSY when she releases an offering that begins sooner after
// her other one at the other site than the travel time; an override reason releases it as for any other warning.
func TestRelease_teacherNeedsTimeToTravel(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	sites, rooms := s.twoSites()
	s.setTravel(sites[0], sites[1], 40)
	_, first := s.offerAt("Holzwerkstatt I", 1, "09:00", "10:00", rooms[0], "")
	if len(first.Busy) != 0 {
		t.Fatalf("the first offering: %v", first)
	}
	// Her next one in the other town after 30 minutes is held back; at the same site it is free.
	_, far := s.offerAt("Holzwerkstatt II", 1, "10:30", "11:30", rooms[1], "")
	if !slices.Contains(far.Warnings, offerings.WarningTeacherBusy) || len(far.Busy) != 1 || far.Busy[0].StartsAt != "09:00" {
		t.Fatalf("the drive between the towns: %v", far)
	}
	_, same := s.offerAt("Holzwerkstatt III", 1, "10:30", "11:30", rooms[0], "")
	if len(same.Busy) != 0 {
		t.Fatalf("the same site: %v", same)
	}
	// Forty minutes are enough.
	_, enough := s.offerAt("Mathematik: Prozentrechnen", 1, "12:10", "13:00", rooms[1], "")
	if len(enough.Busy) != 0 {
		t.Fatalf("a gap of 40 minutes: %v", enough)
	}
}

// UJ-15.S45 (REQ-CUST-ACAD-050): an offering without a room is at the site of its time grid, so it clashes with a room offering at the other
// site when the gap is shorter than the travel time.
func TestEnrol_gridSiteStandsInForTheRoom(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	sites, rooms := s.twoSites()
	grid := s.id(`INSERT INTO time_grids (name, site_id) VALUES ('Spielhausen', $1::uuid) RETURNING time_grid_id::text`, sites[1])
	// Nora's class is at the second site, so the grid of that site is hers.
	s.exec2(`UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = (SELECT student_id FROM students WHERE user_id = $1::uuid) LIMIT 1)`,
		s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`), sites[1])
	morning, _ := s.offerOn("Holzwerkstatt I", 1, "09:00", "10:00", rooms[0], grid, "test")
	noRoom, _ := s.offerOn("Zeichnen", 1, "10:30", "11:30", "", grid, "test")
	if got, err := s.enrol(nora, morning, ""); err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("the first pick: %v %v", got, err)
	}
	clashes := func() bool {
		t.Helper()
		info, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: noRoom})
		if err != nil {
			t.Fatal(err)
		}
		return len(info.ClashWith) > 0 && slices.Contains(info.Warnings, plans.WarnClash)
	}
	s.setTravel(sites[0], sites[1], 40)
	if !clashes() {
		t.Fatal("a gap of 30 minutes against 40 from the grid's site does not warn")
	}
	s.setTravel(sites[0], sites[1], 0)
	if clashes() {
		t.Fatal("no travel time, and the page warns")
	}
}
