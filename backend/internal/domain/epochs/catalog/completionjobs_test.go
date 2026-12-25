package catalog_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The days of the jobs after an epoch (slice 2F.10; UJ-16.S52): counted from the last day of the closing week and back from the next epoch,
// at the start of the day in Zurich, also over a change of the clocks; the count leaves out the later reminders, and without a next
// epoch the third reminder and the notice wait.
func TestCompletionJobs(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2027, m, d, 0, 0, 0, 0, time.UTC) }
	at := func(m time.Month, d int) time.Time { return time.Date(2027, m, d, 0, 0, 0, 0, clock.Zurich) }
	e := catalog.Epoch{Dates: catalog.Dates{ClosingLast: day(3, 25)}}
	next := catalog.Epoch{Dates: catalog.Dates{First: day(4, 5)}}
	got := catalog.CompletionJobs(e, next, true, catalog.DefaultCompletionReminders)
	for kind, want := range map[string]time.Time{catalog.JobCompletionReminder1: at(4, 1), catalog.JobCompletionReminder2: at(4, 15),
		catalog.JobCompletionReminder3: at(3, 29), catalog.JobCompletionNotice: at(4, 5)} {
		if !got[kind].Equal(want) {
			t.Errorf("%s: %v, want %v", kind, got[kind], want)
		}
	}
	for count, jobs := range map[int]int{0: 1, 1: 2, 2: 3, 3: 4} {
		r := catalog.DefaultCompletionReminders
		r.Count = count
		if n := len(catalog.CompletionJobs(e, next, true, r)); n != jobs {
			t.Errorf("%d reminders: %d jobs, want %d", count, n, jobs)
		}
	}
	if alone := catalog.CompletionJobs(e, catalog.Epoch{}, false, catalog.DefaultCompletionReminders); len(alone) != 2 {
		t.Errorf("without a next epoch: %v", alone)
	}
}

// ScheduleCompletionJobs queues each job once; two epochs that begin on one day have the same next one, and every read or write that
// fails is an error of the caller's transaction.
func TestScheduleCompletionJobs(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	now := time.Date(2026, 10, 6, 9, 0, 0, 0, clock.Zurich)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	count := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM background_jobs WHERE kind LIKE 'epochs.completion\_%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec(`DELETE FROM background_jobs`)
	if err := catalog.ScheduleCompletionJobs(ctx, pool, now, ""); err != nil {
		t.Fatal(err)
	}
	queued := count()
	if err := catalog.ScheduleCompletionJobs(ctx, pool, now, ""); err != nil || count() != queued || queued == 0 {
		t.Fatalf("again: %v, %d jobs, before %d", err, count(), queued)
	}
	var e catalog.Epoch
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
		var id string
		if err := tx.QueryRow(ctx, `SELECT epoch_id::text FROM epochs WHERE number = 2`).Scan(&id); err != nil {
			return err
		}
		e, err = catalog.Get(ctx, tx, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if next, ok, err := catalog.NextEpoch(ctx, pool, e); err != nil || !ok || next.Number != 3 {
		t.Fatalf("after Epoch 2: %v %v %v", next.Number, ok, err)
	}
	if at, err := catalog.CompletionJobsOf(ctx, pool, e); err != nil || len(at) != 4 {
		t.Fatalf("the jobs of Epoch 2: %v %v", at, err)
	}
	exec(`ALTER TABLE completion_reminder_settings RENAME TO gone`)
	if _, err := catalog.CompletionJobsOf(ctx, pool, e); err == nil {
		t.Error("the jobs without the setting's table")
	}
	if err := catalog.ScheduleCompletionJobs(ctx, pool, now, ""); err == nil {
		t.Error("queued without the setting's table")
	}
	exec(`ALTER TABLE gone RENAME TO completion_reminder_settings`)
	exec(`ALTER TABLE background_jobs RENAME TO gone`)
	if err := catalog.ScheduleCompletionJobs(ctx, pool, now, ""); err == nil {
		t.Error("queued without the table of the jobs")
	}
	exec(`ALTER TABLE gone RENAME TO background_jobs`)
	exec(`ALTER TABLE epochs RENAME TO gone`)
	if _, err := catalog.CompletionJobsOf(ctx, pool, e); err == nil {
		t.Error("the jobs without the epochs")
	}
	if err := catalog.ScheduleCompletionJobs(ctx, pool, now, ""); err == nil {
		t.Error("queued without the epochs")
	}
}

// The school year that counts for what is done, and the day whose enrolments do: the running year; in the summer the one that ended, on its last
// day; before the first one the next.
func TestSchoolYearAndDay(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ on, year, day string }{{"2026-08-01", "2026", "2026-08-01"}, {"2027-07-02", "2026", "2027-07-02"}, {"2027-07-03", "2026", "2027-07-02"},
		{"2027-08-15", "2026", "2027-07-02"}, {"2027-08-16", "2027", "2027-08-16"}, {"2029-01-01", "2027", "2028-07-07"}} {
		on, err := time.Parse(time.DateOnly, c.on)
		if err != nil {
			t.Fatal(err)
		}
		y, ok, err := catalog.SchoolYearOf(ctx, pool, on)
		if err != nil || !ok || y.First.Format("2006") != c.year {
			t.Errorf("%s: %v %v %v", c.on, y, ok, err)
		}
		if d, err := catalog.SchoolDay(ctx, pool, on); err != nil || d.Format(time.DateOnly) != c.day {
			t.Errorf("%s: the day %v %v", c.on, d, err)
		}
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE academic_years RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.SchoolDay(ctx, pool, time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Error("a day without the table of the school years")
	}
}
