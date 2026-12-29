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

// nextYearWithOffering adds 2027/28 with an epoch whose window runs 14.-25.06.2027 and a released offering of one place that two
// students asked for, so that a draw that wrongly runs would leave a draw_runs row and a result.
func nextYearWithOffering(t *testing.T, s *site) (year, epoch, offering string) {
	t.Helper()
	ctx := context.Background()
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`).Scan(&year); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2027-08-16,2027-10-02)', tstzrange('2027-06-14T00:00+02', '2027-06-25T12:00+02'), '[2027-09-27,2027-10-02)', 1)
		RETURNING epoch_id::text`, year).Scan(&epoch); err != nil {
		t.Fatal(err)
	}
	offering = s.id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, max_participants, created_at, updated_at)
		SELECT (SELECT module_id FROM modules LIMIT 1), $1::uuid, 'RELEASED', $2, 1, $2, $2 RETURNING offering_id::text`, epoch, s.clock.Now())
	for _, u := range s.students(2) {
		plan := s.id(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
			SELECT student_id, $2::uuid, 15, 20, $3, $3 FROM students WHERE user_id = $1::uuid RETURNING plan_id::text`, u, epoch, s.clock.Now())
		s.exec(`INSERT INTO enrolments (plan_id, offering_id, status, warnings, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'REQUESTED', '{}', $3, $3)`,
			plan, offering, s.clock.Now())
	}
	return year, epoch, offering
}

// UJ-17.S85 (Go side): the window of an epoch of the next school year opens and closes while the running year
// holds today; nobody is told and nothing is drawn, even for an offering that two students asked for. Both jobs come
// again on the first day after the running year (slice 2D.27), when the opening is over and the draw runs.
func TestNextYearEpoch_jobsDoNothing(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	_, epoch, offering := nextYearWithOffering(t, s)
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
	if got := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'REQUESTED'`, offering); got != 2 {
		t.Errorf("%d requested enrolments are left, want 2", got)
	}
	// Both jobs are queued again for the first instant after the running year.
	var last time.Time
	if err := s.pool.QueryRow(ctx, `SELECT upper(period) FROM academic_years WHERE period @> $1::date`, catalog.Day(s.clock.Now())).Scan(&last); err != nil {
		t.Fatal(err)
	}
	again := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, clock.Zurich)
	for _, kind := range []string{catalog.JobEnrolmentOpen, catalog.JobDraw} {
		if got := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND idempotency_key LIKE '%:again:%' AND run_at = $2`, kind, again); got != 1 {
			t.Errorf("%s: %d jobs queued again for %s, want 1", kind, got, again)
		}
	}
	// The draw that comes again runs: the offering is drawn and the open window of that day tells the families.
	s.clock.Set(again.Add(time.Hour))
	if err := s.svc.DrawJob(ctx, jobs.Job{Payload: jobPayload(t, s, epoch, closes)}); err != nil {
		t.Fatal(err)
	}
	if got := s.count(`SELECT count(*) FROM draw_runs`); got != 1 {
		t.Errorf("%d draws after the running year, want 1", got)
	}
}

// REQ-CUST-GOV-062 (Go side of UJ-07.E20): a year that is still in preparation when its window opens and closes tells nobody and draws nothing, not
// in the summer and not after its first day; both jobs look again the next day, and once it is released the draw runs.
func TestNextYearEpoch_inPreparationWaitsForTheRelease(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	year, epoch, offering := nextYearWithOffering(t, s)
	s.exec(`UPDATE academic_years SET released_at = NULL WHERE academic_year_id = $1::uuid`, year)
	opens := time.Date(2027, 6, 14, 0, 0, 0, 0, clock.Zurich)
	closes := time.Date(2027, 6, 25, 12, 0, 0, 0, clock.Zurich)
	s.exec(`UPDATE epochs SET enrolment_window = tstzrange('2027-06-14T00:00+02', '2027-09-25T12:00+02') WHERE epoch_id = $1::uuid`, epoch)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2028-08-01')`)
	for _, now := range []time.Time{time.Date(2027, 7, 20, 9, 0, 0, 0, clock.Zurich), time.Date(2027, 8, 18, 9, 0, 0, 0, clock.Zurich)} {
		s.clock.Set(now)
		if err := s.svc.OpenJob(ctx, jobs.Job{Payload: jobPayload(t, s, epoch, opens)}); err != nil {
			t.Fatal(err)
		}
		tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, clock.Zurich)
		if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND run_at = $2 AND idempotency_key LIKE '%:again:%'`, catalog.JobEnrolmentOpen, tomorrow); n != 1 {
			t.Errorf("%s: %d jobs look again the next day", now, n)
		}
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindEnrolmentOpen); n != 0 {
		t.Errorf("%d notices of a year in preparation", n)
	}
	s.exec(`UPDATE epochs SET enrolment_window = tstzrange('2027-06-14T00:00+02', '2027-06-25T12:00+02') WHERE epoch_id = $1::uuid`, epoch)
	draw := func() {
		if err := s.svc.DrawJob(ctx, jobs.Job{Payload: jobPayload(t, s, epoch, closes)}); err != nil {
			t.Fatal(err)
		}
	}
	draw()
	if n := s.count(`SELECT count(*) FROM draw_runs WHERE offering_id = $1::uuid`, offering); n != 0 {
		t.Errorf("%d draws in a year in preparation", n)
	}
	s.exec(`UPDATE academic_years SET released_at = $2 WHERE academic_year_id = $1::uuid`, year, s.clock.Now())
	draw()
	if n := s.count(`SELECT count(*) FROM draw_runs WHERE offering_id = $1::uuid`, offering); n != 1 {
		t.Errorf("%d draws after the release", n)
	}
}

// UJ-17.S85 (Go side): on 2027-01-11 an epoch of 2027/28 with an open window changes nothing the planner and the
// family's week plan read: they stay with 2026/27 (Epoch 3 runs, Epoch 4 is the next).
func TestNextYearEpoch_plannerStaysWithTheYearOfToday(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	s.clock.Set(time.Date(2027, 1, 11, 8, 0, 0, 0, clock.Zurich))
	var year string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`).Scan(&year); err != nil {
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
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	var year, epoch string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`).Scan(&year); err != nil {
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
	if ahead, _, err := catalog.YearAheadUntil(ctx, s.pool, year, s.clock.Now()); err != nil || ahead {
		t.Errorf("the draw would be skipped: %v %v", ahead, err)
	}
	if err := s.svc.DrawJob(ctx, jobs.Job{Payload: jobPayload(t, s, epoch, closes)}); err != nil {
		t.Fatal(err)
	}
}
