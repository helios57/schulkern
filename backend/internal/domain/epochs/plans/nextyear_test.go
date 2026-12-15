package plans_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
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
