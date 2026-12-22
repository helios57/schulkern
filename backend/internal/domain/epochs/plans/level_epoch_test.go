package plans_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-17.S101 (Go), issue #361: a level set by hand from a day on leaves the epoch that has begun as it was (its grid, its
// offerings, its bands, what can be unlocked) and counts from the next epoch on; the family's stream follows both grids.
func TestLevelFromADay_theRunningEpochKeepsItsLevel(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	var first, last time.Time
	if err := s.pool.QueryRow(context.Background(), `SELECT lower(active_period), upper(active_period) FROM epochs WHERE epoch_id = $1::uuid`, w.epoch).Scan(&first, &last); err != nil {
		t.Fatal(err)
	}
	next := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	later := s.id(`INSERT INTO module_offerings (module_id, epoch_id, grid_id, weekday, first_window, last_window, workload_ws, status, released_at, created_at, updated_at)
		SELECT module_id, $2::uuid, grid_id, weekday, first_window, last_window, workload_ws, 'RELEASED', updated_at, created_at, updated_at FROM module_offerings WHERE offering_id = $1::uuid
		RETURNING offering_id::text`, w.offering, next)

	// The second week of the epoch: from today on she has the level of the grid Oberstufe Spielhausen.
	today := first.AddDate(0, 0, 8)
	s.clock.Set(time.Date(today.Year(), today.Month(), today.Day(), 9, 0, 0, 0, clock.Zurich))
	level := s.id(`SELECT level_id::text FROM time_grids WHERE time_grid_id = $1::uuid`, w.upper)
	s.mustExec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, from_day, set_at) VALUES ($1::uuid, $2::uuid, $3::uuid, $4::date, $5)`,
		w.student, w.year, level, today, s.clock.Now())

	coach := plans.NewCoachService(s.svc)
	view := func(epoch string) *epochsv1.GetCoacheePlanResponse {
		t.Helper()
		v, err := coach.GetCoacheePlan(s.as(w.coach), &epochsv1.GetCoacheePlanRequest{StudentId: w.student, EpochId: epoch})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// The timetable of the family and its PDF read the same level (issue #356): the running epoch on her old grid without an
	// offering of the new one, the next one on the new grid.
	table := plans.NewTimetableService(s.svc)
	hers := func(what, epoch, grid, other string) {
		t.Helper()
		v, err := table.GetTimetable(s.as(w.user), &epochsv1.GetTimetableRequest{EpochId: epoch})
		if err != nil {
			t.Fatal(err)
		}
		var shown []string
		for _, g := range v.Grids {
			shown = append(shown, g.Id)
		}
		if v.GridId != grid || !slices.Contains(shown, grid) || slices.Contains(shown, other) {
			t.Errorf("the timetable of %s: grid %s of %v, want %s without %s", what, v.GridId, shown, grid, other)
		}
		if _, err := table.GetTimetable(s.as(w.user), &epochsv1.GetTimetableRequest{EpochId: epoch, GridId: other}); code(err) != codes.NotFound {
			t.Errorf("the timetable of %s on the other grid: %v", what, err)
		}
		if _, err := table.GetTimetablePdf(s.as(w.user), &epochsv1.GetTimetablePdfRequest{EpochId: epoch, GridId: grid}); err != nil {
			t.Errorf("the PDF of %s: %v", what, err)
		}
		if _, err := table.GetTimetablePdf(s.as(w.user), &epochsv1.GetTimetablePdfRequest{EpochId: epoch, GridId: other}); code(err) != codes.NotFound {
			t.Errorf("the PDF of %s on the other grid: %v", what, err)
		}
	}
	hers("the running epoch", w.epoch, w.own, w.upper)
	hers("the next epoch", next, w.upper, w.own)
	name := s.id(`SELECT name FROM school_levels WHERE level_id = $1::uuid`, level)
	running, coming := view(w.epoch), view(next)
	if running.Grid.GridId != w.own || running.Level.GetName() != name || running.Level.GetEpochLevelName() == "" || running.Level.GetEpochLevelName() == name {
		t.Errorf("the running epoch: grid %s, level %v", running.Grid.GridName, running.Level)
	}
	if coming.Grid.GridId != w.upper || coming.Level.GetName() != name || coming.Level.GetEpochLevelName() != "" {
		t.Errorf("the next epoch: grid %s, level %v", coming.Grid.GridName, coming.Level)
	}
	// The other grid can still be unlocked in the running epoch; in the next one it is her own.
	if !slices.Contains(names(running.GridUnlocks.Unlockable), "Oberstufe Spielhausen") || slices.Contains(names(coming.GridUnlocks.Unlockable), "Oberstufe Spielhausen") {
		t.Errorf("unlockable: running %v, next %v", names(running.GridUnlocks.Unlockable), names(coming.GridUnlocks.Unlockable))
	}
	sees := func(offering string) bool {
		return s.count(`SELECT count(*)::integer WHERE student_sees_offering($1::uuid, $2::uuid, $3::date)`, w.student, offering, today) == 1
	}
	if sees(w.offering) || !sees(later) {
		t.Errorf("the offerings of the new grid: running epoch %t, next epoch %t", sees(w.offering), sees(later))
	}
	// The stream follows both grids until the running epoch is over.
	grids, err := plans.UnlockedGrids(context.Background(), s.pool, w.user, today.Format(time.DateOnly))
	if err != nil || !slices.Contains(grids, events.GridYear{GridID: w.own, YearID: w.year}) || !slices.Contains(grids, events.GridYear{GridID: w.upper, YearID: w.year}) {
		t.Errorf("the scopes: %v %v", grids, err)
	}
	// What lies in her own grid of an epoch that is not over: a pick of the running epoch in the old grid still does, one of the
	// next epoch in the old grid no longer (the form of the level counts it as left behind).
	pick := func(epoch, grid string) string {
		o := s.id(`INSERT INTO module_offerings (module_id, epoch_id, grid_id, weekday, first_window, last_window, workload_ws, status, released_at, created_at, updated_at)
			SELECT module_id, $2::uuid, $3::uuid, weekday, first_window, last_window, workload_ws, 'RELEASED', updated_at, created_at, updated_at FROM module_offerings WHERE offering_id = $1::uuid
			RETURNING offering_id::text`, w.offering, epoch, grid)
		s.mustExec(`INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'DRAFT', 16, 18, $3, $3) ON CONFLICT DO NOTHING`, w.student, epoch, s.clock.Now())
		return s.id(`INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) SELECT plan_id, $3::uuid, 'CONFIRMED', $4, $4 FROM epoch_plans
			WHERE student_id = $1::uuid AND epoch_id = $2::uuid RETURNING enrolment_id::text`, w.student, epoch, o, s.clock.Now())
	}
	inOld, leftBehind := pick(w.epoch, w.own), pick(next, w.own)
	own, err := plans.Facts{}.OwnGridEnrolments(context.Background(), s.pool, s.clock.Now(), w.student)
	if err != nil || !slices.Contains(own, inOld) || slices.Contains(own, leftBehind) {
		t.Errorf("the enrolments in her own grid: %v %v", own, err)
	}
	// The epoch that is over keeps the level it began with.
	s.clock.Set(time.Date(last.Year(), last.Month(), last.Day()+3, 9, 0, 0, 0, clock.Zurich))
	if v := view(w.epoch); v.Grid.GridId != w.own {
		t.Errorf("the past epoch: grid %s", v.Grid.GridName)
	}
	hers("the past epoch", w.epoch, w.own, w.upper)
}
