package plans_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-17.S85 (Go side): the window of an epoch of the next school year opens and closes while the running year
// holds today; nobody is told and nothing is drawn.
func TestNextYearEpoch_jobsDoNothing(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	var year, epoch string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-08-01)') RETURNING academic_year_id::text`).Scan(&year); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2027-08-16,2027-10-02)', tstzrange('2027-06-14T00:00+02', '2027-06-25T12:00+02'), '[2027-09-27,2027-10-02)', 1)
		RETURNING epoch_id::text`, year).Scan(&epoch); err != nil {
		t.Fatal(err)
	}
	opens := time.Date(2027, 6, 14, 0, 0, 0, 0, clock.Zurich)
	closes := time.Date(2027, 6, 25, 12, 0, 0, 0, clock.Zurich)
	s.clock.Set(opens.Add(time.Hour))
	if err := s.svc.OpenJob(ctx, jobs.Job{Payload: jobPayload(t, s, epoch, opens)}); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(closes.Add(time.Hour))
	if err := s.svc.DrawJob(ctx, jobs.Job{Payload: jobPayload(t, s, epoch, closes)}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindEnrolmentOpen).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d notices for an epoch of the next year: %v", n, err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM draw_runs`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d draws: %v", n, err)
	}
}

// UJ-17.S85 (Go side): on 2027-01-11 an epoch of 2027/28 with an open window changes nothing the planner and the
// family's week plan read: they stay with 2026/27 (Epoch 3 runs, Epoch 4 is the next).
func TestNextYearEpoch_plannerStaysWithTheYearOfToday(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	s.clock.Set(time.Date(2027, 1, 11, 8, 0, 0, 0, clock.Zurich))
	var year string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-08-01)') RETURNING academic_year_id::text`).Scan(&year); err != nil {
		t.Fatal(err)
	}
	var epoch string
	if err := s.pool.QueryRow(ctx, `INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2027-08-16,2027-10-02)', tstzrange('2027-01-04T00:00+01', '2027-01-20T12:00+01'), '[2027-09-27,2027-10-02)', 1)
		RETURNING epoch_id::text`, year).Scan(&epoch); err != nil {
		t.Fatal(err)
	}
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	grid, err := s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{})
	if err != nil || grid.Epoch.Id == epoch || grid.Epoch.Number != 4 {
		t.Fatalf("the planner's epoch: %v %v", grid.GetEpoch(), err)
	}
}

// UJ-17.S85 (Go side): in the summer gap (09.08.2027) the next year is the year of today; a window that is open
// then tells the families and is drawn like any other.
func TestNextYearEpoch_windowInTheSummerGap(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	var year, epoch string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-08-01)') RETURNING academic_year_id::text`).Scan(&year); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2027-08-16,2027-10-02)', tstzrange('2027-08-09T00:00+02', '2027-08-13T12:00+02'), '[2027-09-27,2027-10-02)', 1)
		RETURNING epoch_id::text`, year).Scan(&epoch); err != nil {
		t.Fatal(err)
	}
	// The students stay enrolled over the summer (the year change carries them over).
	if _, err := s.pool.Exec(ctx, `UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2028-08-01')`); err != nil {
		t.Fatal(err)
	}
	opens := time.Date(2027, 8, 9, 0, 0, 0, 0, clock.Zurich)
	closes := time.Date(2027, 8, 13, 12, 0, 0, 0, clock.Zurich)
	s.clock.Set(opens.Add(time.Hour))
	if err := s.svc.OpenJob(ctx, jobs.Job{Payload: jobPayload(t, s, epoch, opens)}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindEnrolmentOpen).Scan(&n); err != nil || n == 0 {
		t.Errorf("nobody was told in the summer gap: %d %v", n, err)
	}
	// The draw is not skipped either.
	s.clock.Set(closes.Add(time.Hour))
	if ahead, err := catalog.YearAhead(ctx, s.pool, year, s.clock.Now()); err != nil || ahead {
		t.Errorf("the draw would be skipped: %v %v", ahead, err)
	}
	if err := s.svc.DrawJob(ctx, jobs.Job{Payload: jobPayload(t, s, epoch, closes)}); err != nil {
		t.Fatal(err)
	}
}
