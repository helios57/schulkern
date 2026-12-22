package offerings_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.E44, UJ-14.S26, REQ-CUST-ACAD-038: an offering names its grid and takes its windows; the grid an offering
// names cannot be removed, counted by the feature and, with the feature off, by the data that stays; a copy
// keeps the grid; a change of a window of the grid reaches only the offerings on that grid.
func TestOfferings_onAGrid(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	epoch4 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 4`)
	holz3 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	grid := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1)::uuid) RETURNING time_grid_id::text`)
	if _, err := s.pool.Exec(ctx, `INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 4, 1, '08:15', '09:45', 'MODULE')`, grid); err != nil {
		t.Fatal(err)
	}
	// The windows of the grid decide: Thursday's first window exists on it, the fifth does not.
	made, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3,
		Fields: &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, FirstWindow: 1, LastWindow: 1, GridId: grid}})
	if err != nil || made.Offering.GridName != "Mittelstufe" || made.Offering.StartsAt != "08:15" || made.Offering.EndsAt != "09:45" || made.Offering.Fields.GridId != grid {
		t.Fatalf("an offering on a grid: %v %v", made, err)
	}
	if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3,
		Fields: &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, FirstWindow: 5, LastWindow: 5, GridId: grid}}); code(err) != codes.InvalidArgument {
		t.Errorf("a window the grid lacks: %v", err)
	}
	// An older client names no grid: the default grid.
	def, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3,
		Fields: &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, FirstWindow: 5, LastWindow: 5}})
	if err != nil || def.Offering.GridName != "Standardraster" {
		t.Fatalf("an offering without a grid: %v %v", def, err)
	}
	// A copy keeps the grid, in the next epoch.
	copied, err := s.svc.CopyOffering(lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, EpochId: epoch4})
	if err != nil || copied.Offering.Fields.GridId != grid {
		t.Fatalf("the copy: %v %v", copied, err)
	}

	// The feature counts the offerings of the grid; with it off the data still keeps the grid.
	uses, err := offerings.Usage{}.ListUses(ctx, s.pool, s.clk.Now())
	if err != nil || uses.Grids[grid] != 2 {
		t.Fatalf("uses: %v %v", uses, err)
	}
	var inUse *settings.GridInUseError
	_, err = settings.DeleteGrid(ctx, s.pool, grid, uses)
	if !errors.As(err, &inUse) || inUse.Count != 2 {
		t.Errorf("counted by the feature: %v", err)
	}
	_, err = settings.DeleteGrid(ctx, s.pool, grid, settings.Uses{})
	if !errors.As(err, &inUse) || inUse.Count != 2 {
		t.Errorf("counted from the data with the feature off: %v", err)
	}

	// A window of the grid in use changes its time: only the offerings on that grid are concerned.
	windowChange := settings.WindowChange{GridID: grid, Weekday: 4, Position: 1, OldStart: "08:15", OldEnd: "09:45", Start: "08:30", End: "10:00"}
	impact, err := offerings.Effects{}.Impact(ctx, s.pool, []settings.WindowChange{windowChange}, s.clk.Now())
	if err != nil || impact[0].Offerings != 2 {
		t.Errorf("the offerings of the grid's window: %v %v", impact, err)
	}
	windowChange.GridID = ""
	other, err := offerings.Effects{}.Impact(ctx, s.pool, []settings.WindowChange{windowChange}, s.clk.Now())
	if err != nil || other[0].Offerings != 0 {
		t.Errorf("the default grid's window 1 has no offering: %v %v", other, err)
	}
}

// UJ-15.E28, REQ-CUST-ACAD-042: a student and a guardian read a released offering of a grid they may not see
// as NOT_FOUND (offering and week programme); her own enrolment, a guardian of hers with custody or academic
// view, and the teachers keep the sight; an info-only guardian has none.
func TestOfferings_otherGridIsNotFound(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	admin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	finn := s.id(`SELECT s.student_id::text FROM students s JOIN student_guardians sg ON sg.student_id = s.student_id AND upper_inf(sg.valid_period)
		WHERE s.user_id IS NOT NULL ORDER BY s.student_id LIMIT 1`)
	finnUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, finn)
	guardian := s.id(`SELECT g.user_id::text FROM guardians g JOIN student_guardians sg ON sg.guardian_id = g.guardian_id
		WHERE sg.student_id = $1::uuid AND upper_inf(sg.valid_period) LIMIT 1`, finn)
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	// A grid of a level her grade is not in: the default grid is hers.
	grid := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Oberstufe', (SELECT l.level_id FROM school_levels l
		WHERE NOT EXISTS (SELECT 1 FROM student_enrollments se WHERE se.student_id = $1::uuid AND se.grade BETWEEN l.grade_from AND l.grade_to)
		ORDER BY l.grade_from LIMIT 1)) RETURNING time_grid_id::text`, finn)
	if _, err := s.pool.Exec(ctx, `INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 4, 1, '08:15', '09:45', 'MODULE')`, grid); err != nil {
		t.Fatal(err)
	}
	made, err := s.svc.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: teacher,
		Fields: &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: true, GridId: grid}})
	if err != nil {
		t.Fatal(err)
	}
	id := made.Offering.Id
	if _, err := s.svc.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: id}); err != nil {
		t.Fatal(err)
	}
	reads := func(user string) (offering, programme codes.Code) {
		_, e1 := s.svc.GetOffering(s.as(user), &epochsv1.GetOfferingRequest{OfferingId: id})
		_, e2 := s.svc.GetWeekProgramme(s.as(user), &epochsv1.GetWeekProgrammeRequest{OfferingId: id})
		return code(e1), code(e2)
	}
	for who, user := range map[string]string{"student": finnUser, "guardian": guardian} {
		if o, p := reads(user); o != codes.NotFound || p != codes.NotFound {
			t.Errorf("another grid for the %s: %v %v", who, o, p)
		}
	}
	for who, user := range map[string]string{"teacher": teacher, "admin": s.only(authz.RoleSchoolAdmin, 0)} {
		if o, p := reads(user); o != codes.OK || p != codes.OK {
			t.Errorf("another grid for the %s: %v %v", who, o, p)
		}
	}
	// Her own enrolment keeps it visible, for her and her guardian.
	s.mustEnrol(finn, id)
	for who, user := range map[string]string{"student": finnUser, "guardian": guardian} {
		if o, p := reads(user); o != codes.OK || p != codes.OK {
			t.Errorf("an enrolment keeps it for the %s: %v %v", who, o, p)
		}
	}
	// An info-only guardian has no sight.
	if _, err := s.pool.Exec(ctx, `UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid`, finn); err != nil {
		t.Fatal(err)
	}
	if o, p := reads(guardian); o != codes.NotFound || p != codes.NotFound {
		t.Errorf("an info-only guardian: %v %v", o, p)
	}
}

// mustEnrol puts a confirmed enrolment of the student in the offering straight into the data.
func (s *site) mustEnrol(student, offering string) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), `
		INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at) SELECT $1::uuid, epoch_id, 'DRAFT', 16, 18, $3, $3 FROM module_offerings WHERE offering_id = $2::uuid
		ON CONFLICT DO NOTHING`, student, offering, s.clk.Now()); err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.pool.Exec(context.Background(), `
		INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) SELECT pl.plan_id, $2::uuid, 'CONFIRMED', $3, $3 FROM epoch_plans pl
		JOIN module_offerings o ON o.epoch_id = pl.epoch_id WHERE pl.student_id = $1::uuid AND o.offering_id = $2::uuid`, student, offering, s.clk.Now()); err != nil {
		s.t.Fatal(err)
	}
}

// A grid removed at the same moment an offering is written on it: the write waits for the removal and then answers
// InvalidArgument "grid", not INTERNAL.
func TestOfferings_aGridRemovedWhileAnOfferingIsWritten(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	holz3 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	grid := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1)::uuid) RETURNING time_grid_id::text`)
	if _, err := s.pool.Exec(ctx, `INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 4, 1, '08:15', '09:45', 'MODULE')`, grid); err != nil {
		t.Fatal(err)
	}
	// The removal as DeleteGrid does it, still open.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SELECT 1 FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, grid); err != nil {
		t.Fatal(err)
	}
	var created error
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, created = s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3,
			Fields: &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, FirstWindow: 1, LastWindow: 1, GridId: grid}})
	}()
	testfx.Eventually(t, "the write waits for the grid", func() bool {
		var n int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	})
	if _, err := tx.Exec(ctx, `DELETE FROM time_windows WHERE grid_id = $1::uuid`, grid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM time_grids WHERE time_grid_id = $1::uuid`, grid); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	<-done
	if code(created) != codes.InvalidArgument || !strings.Contains(created.Error(), "grid") {
		t.Fatalf("an offering on a grid removed at the same time: %v", created)
	}
}

// A window that is removed at the same moment an offering takes it: the write waits for the save of the windows and
// then finds the window gone. Without the lock both would commit, and the offering would stand in a window that does not exist.
func TestOfferings_aWindowRemovedWhileAnOfferingIsWritten(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	holz3 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	// The save of the windows as the settings do it, still open.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := settings.LockWindows(ctx, tx, ""); err != nil {
		t.Fatal(err)
	}
	var created error
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, created = s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3,
			Fields: &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, FirstWindow: 5, LastWindow: 5}})
	}()
	testfx.Eventually(t, "the write waits for the windows", func() bool {
		var n int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	})
	if _, err := tx.Exec(ctx, `DELETE FROM time_windows WHERE grid_id = default_time_grid_id() AND weekday = 4 AND position = 5`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	<-done
	if code(created) != codes.InvalidArgument || !strings.Contains(created.Error(), "time") {
		t.Fatalf("an offering in a window removed at the same time: %v", created)
	}
}
