package plans_test

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-15.S38, E28, UJ-14.S26, REQ-CUST-ACAD-038, -042, -008, ADR-27: a student draws the grid of her class's
// site and her level and sees only its offerings, her own enrolments and her personal offerings; every other
// offering does not exist for her; staff who act on her behalf are told other_grid (unlock the grid first); an offering of another grid that she is
// enrolled in is placed by its real times.
func TestGrids_aStudentSeesTheOfferingsOfHerGrid(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	finn := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	finnUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, finn)
	other := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid AND student_id NOT IN
		(SELECT student_id FROM student_enrollments WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)) ORDER BY user_id LIMIT 1`, finn)
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)

	// The grid of a second site, with its own windows: Thursday 08:15-09:45 and 10:15-11:45.
	s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`) // the first site: where a class without one belongs
	site := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	grid := s.id(`INSERT INTO time_grids (name, site_id) VALUES ('Spielhausen', $1::uuid) RETURNING time_grid_id::text`, site)
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES
		($1::uuid, 4, 1, '08:15', '09:45', 'MODULE'), ($1::uuid, 4, 2, '10:15', '11:45', 'MODULE')`, grid); err != nil {
		t.Fatal(err)
	}
	module := func(title string) string { return s.id(`SELECT module_id::text FROM modules WHERE title = $1`, title) }
	teacher := func(title string) string {
		return s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, title)
	}
	release := func(fields *epochsv1.OfferingFields, title string) string {
		t.Helper()
		fields.EpochId = epoch
		made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: teacher(title), ModuleId: module(title), Fields: fields})
		if err != nil {
			t.Fatalf("offering %s: %v", title, err)
		}
		if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
			t.Fatalf("release %s: %v", title, err)
		}
		return made.Offering.Id
	}
	onDefault := release(&epochsv1.OfferingFields{Weekday: 4, FirstWindow: 4, LastWindow: 4}, "Töpfern")
	onSpielhausen := release(&epochsv1.OfferingFields{Weekday: 4, FirstWindow: 1, LastWindow: 1, GridId: grid}, "Theater")
	// An offering whose windows are not those of its grid is refused.
	if _, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: teacher("Theater"), ModuleId: module("Theater"),
		Fields: &epochsv1.OfferingFields{EpochId: epoch, Weekday: 4, FirstWindow: 4, LastWindow: 4, GridId: grid}}); code(err) != codes.InvalidArgument {
		t.Errorf("a window the grid does not have: %v", err)
	}
	if _, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: teacher("Theater"), ModuleId: module("Theater"),
		Fields: &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: true, GridId: "00000000-0000-4000-8000-000000000009"}}); code(err) != codes.InvalidArgument {
		t.Errorf("an unknown grid: %v", err)
	}
	if got := s.id(`SELECT grid_id::text FROM module_offerings WHERE offering_id = $1::uuid`, onDefault); got == grid {
		t.Fatalf("an offering without a grid is on the default grid")
	}

	// Finn's class moves to the second site: her grid is Spielhausen, and the other student's stays the default.
	if _, err := s.pool.Exec(ctx, `UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid LIMIT 1)`, finn, site); err != nil {
		t.Fatal(err)
	}
	finnCtx, otherCtx := s.as(finnUser), s.as(other)
	ids := func(list []*epochsv1.Offering) []string {
		var out []string
		for _, o := range list {
			out = append(out, o.Id)
		}
		return out
	}
	mine, err := s.svc.GetWeekGrid(finnCtx, &epochsv1.GetWeekGridRequest{})
	if err != nil || mine.GridName != "Spielhausen" || mine.GridId != grid || len(mine.Windows) != 2 {
		t.Fatalf("her grid: %v %v", mine, err)
	}
	if !slices.Contains(ids(mine.Offerings), onSpielhausen) || slices.Contains(ids(mine.Offerings), onDefault) {
		t.Errorf("the offerings of her grid only: %v", ids(mine.Offerings))
	}
	theirs, err := s.svc.GetWeekGrid(otherCtx, &epochsv1.GetWeekGridRequest{})
	if err != nil || theirs.GridName != "Standardraster" || slices.Contains(ids(theirs.Offerings), onSpielhausen) || !slices.Contains(ids(theirs.Offerings), onDefault) {
		t.Errorf("the other student's grid: %v %v", ids(theirs.Offerings), err)
	}

	// Anything of another grid does not exist for her: search, info and enrolment, also on her behalf.
	if hits, err := s.svc.SearchOfferings(finnCtx, &epochsv1.SearchOfferingsRequest{Query: "Töpfern"}); err != nil || len(hits.Hits) != 0 {
		t.Errorf("search: %v %v", hits, err)
	}
	if hits, err := s.svc.SearchOfferings(finnCtx, &epochsv1.SearchOfferingsRequest{Query: "Theater"}); err != nil || len(hits.Hits) == 0 {
		t.Errorf("search of her grid: %v %v", hits, err)
	}
	if _, err := s.svc.GetOfferingInfo(finnCtx, &epochsv1.GetOfferingInfoRequest{OfferingId: onDefault}); code(err) != codes.NotFound {
		t.Errorf("info: %v", err)
	}
	if _, err := s.enrol(finnCtx, onDefault, ""); code(err) != codes.NotFound {
		t.Errorf("enrol: %v", err)
	}
	if _, err := s.svc.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: onDefault, StudentId: finn}); code(err) != codes.FailedPrecondition || msg(err) != "other_grid" {
		t.Errorf("enrol on her behalf: %v", err)
	}
	if _, err := plans.NewAdminService(s.svc).EnrolOverMaximum(admin, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: onDefault, StudentId: finn, Reason: "test"}); code(err) != codes.FailedPrecondition || msg(err) != "other_grid" {
		t.Errorf("over the maximum: %v", err)
	}
	if _, err := plans.NewAdminService(s.svc).AddToWaitlist(admin, &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: onDefault, StudentId: finn}); code(err) != codes.FailedPrecondition || msg(err) != "other_grid" {
		t.Errorf("the waitlist: %v", err)
	}
	if _, err := s.enrol(finnCtx, onSpielhausen, ""); err != nil {
		t.Fatalf("enrol on her grid: %v", err)
	}

	// An offering of another grid she is enrolled in stays visible and is placed by its real times (an own
	// time that sits in each window it overlaps); a staff enrolment of the other student into it is refused.
	if _, err := s.enrol(otherCtx, onDefault, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE classes SET site_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = (SELECT student_id FROM students WHERE user_id = $1::uuid) LIMIT 1)`, other, site); err != nil {
		t.Fatal(err)
	}
	moved, err := s.svc.GetWeekGrid(otherCtx, &epochsv1.GetWeekGridRequest{})
	if err != nil || moved.GridName != "Spielhausen" {
		t.Fatalf("after the move: %v %v", moved, err)
	}
	var placed *epochsv1.Offering
	for _, o := range moved.Offerings {
		if o.Id == onDefault {
			placed = o
		}
	}
	if placed == nil || placed.Fields.OwnStart != placed.StartsAt || placed.Fields.OwnEnd != placed.EndsAt || placed.Fields.FirstWindow != 0 || placed.Fields.GridId == moved.GridId {
		t.Errorf("placed by its real times: %v", placed)
	}

	// The teacher's week offers both grids from two on, draws the one most offerings use and places the others.
	teacherCtx := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`))
	week, err := plans.NewTeacherService(s.svc).GetTeacherWeek(teacherCtx, &epochsv1.GetTeacherWeekRequest{EpochId: epoch})
	if err != nil || len(week.Grids) != 2 || week.GridId == "" || week.Grids[0].Name != "Standardraster" {
		t.Fatalf("the teacher's week: %v %v", week, err)
	}
	asked, err := plans.NewTeacherService(s.svc).GetTeacherWeek(teacherCtx, &epochsv1.GetTeacherWeekRequest{EpochId: epoch, GridId: grid})
	if err != nil || asked.GridId != grid || len(asked.Windows) != 2 {
		t.Fatalf("the teacher's week on a grid: %v %v", asked, err)
	}
}
