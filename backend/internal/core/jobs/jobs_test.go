package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var start = time.Date(2027, 1, 11, 8, 0, 0, 0, clock.Zurich)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type row struct {
	status    string
	attempts  int
	runAt     time.Time
	lastError *string
	payload   []byte
	finished  *time.Time
	locked    *time.Time
}

func read(t *testing.T, pool *pgxpool.Pool, kind string) row {
	t.Helper()
	var r row
	err := pool.QueryRow(context.Background(),
		`SELECT status, attempts, run_at, last_error, payload, finished_at, locked_at FROM background_jobs WHERE kind = $1`, kind).
		Scan(&r.status, &r.attempts, &r.runAt, &r.lastError, &r.payload, &r.finished, &r.locked)
	if err != nil {
		t.Fatalf("reading the job %s: %v", kind, err)
	}
	return r
}

func enqueue(t *testing.T, pool *pgxpool.Pool, now time.Time, job jobs.New) {
	t.Helper()
	if err := jobs.Enqueue(context.Background(), pool, now, job); err != nil {
		t.Fatal(err)
	}
}

func runDue(t *testing.T, r *jobs.Runner) int {
	t.Helper()
	ran, err := r.RunDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return ran
}

// Many jobs of one kind in one statement are the jobs that Enqueue would store one after the other, and they run in the order given.
func TestEnqueueAll(t *testing.T) {
	ctx := context.Background()
	payloads := make([][]byte, 60)
	for i := range payloads {
		payloads[i] = []byte(fmt.Sprintf("job %d", (i*37)%len(payloads))) // no order of their own
	}
	payloads[1] = []byte{}
	stored := func(enqueue func(pool *pgxpool.Pool) error) (rows, ran []string) {
		pool := testfx.NewPool(t)
		if err := enqueue(pool); err != nil {
			t.Fatal(err)
		}
		found, err := pool.Query(ctx, `SELECT concat_ws(' ', feature, kind, payload, coalesce(idempotency_key, 'no key'), status, attempts, run_at, created_at) FROM background_jobs WHERE kind = 'test.note' ORDER BY job_id`)
		if err != nil {
			t.Fatal(err)
		}
		if rows, err = pgx.CollectRows(found, pgx.RowTo[string]); err != nil {
			t.Fatal(err)
		}
		runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
		runner.Register("test.note", func(_ context.Context, job jobs.Job) error {
			ran = append(ran, string(job.Payload))
			return nil
		})
		runDue(t, runner)
		return rows, ran
	}
	wantRows, wantRan := stored(func(pool *pgxpool.Pool) error {
		for _, p := range payloads {
			if err := jobs.Enqueue(ctx, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note", Payload: p}); err != nil {
				return err
			}
		}
		return nil
	})
	rows, ran := stored(func(pool *pgxpool.Pool) error {
		return jobs.EnqueueAll(ctx, pool, start, jobs.FeatureCore, "test.note", payloads)
	})
	if len(wantRows) != len(payloads) || !slices.Equal(rows, wantRows) || len(wantRan) != len(payloads) || !slices.Equal(ran, wantRan) {
		t.Fatalf("stored %q\nwant %q\nran %q\nwant %q", rows, wantRows, ran, wantRan)
	}
	pool := testfx.NewPool(t)
	if err := jobs.EnqueueAll(ctx, pool, start, jobs.FeatureCore, "test.note", nil); err != nil {
		t.Fatal(err)
	}
	if err := jobs.EnqueueAll(ctx, pool, start, "", "test.note", payloads); err == nil {
		t.Fatal("jobs without a feature were stored")
	}
	pool.Close()
	if err := jobs.EnqueueAll(ctx, pool, start, jobs.FeatureCore, "test.note", payloads); err == nil {
		t.Fatal("jobs were stored without a database")
	}
}

func TestRunDue_runsWhatIsDueByTheInjectedClock(t *testing.T) {
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(start)
	runner := jobs.NewRunner(pool, fake, quiet())
	var got []string
	runner.Register("test.note", func(_ context.Context, job jobs.Job) error {
		got = append(got, string(job.Payload))
		if job.Feature != jobs.FeatureCore || job.Attempt != 1 || job.ID == "" {
			t.Errorf("job as the handler sees it: %+v", job)
		}
		return nil
	})

	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note", Payload: []byte("now")})
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note", Payload: []byte("in an hour"), RunAt: start.Add(time.Hour)})

	if ran := runDue(t, runner); ran != 1 || len(got) != 1 || got[0] != "now" {
		t.Fatalf("ran %d jobs %q, want only the one that is due", ran, got)
	}
	// One minute before it is due nothing runs; the real time does not matter.
	fake.Set(start.Add(59 * time.Minute))
	if ran := runDue(t, runner); ran != 0 {
		t.Fatalf("ran %d jobs one minute early", ran)
	}
	fake.Set(start.Add(time.Hour))
	if ran := runDue(t, runner); ran != 1 || got[1] != "in an hour" {
		t.Fatalf("ran %d jobs %q at the hour", ran, got)
	}

	var done, withPayload int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FILTER (WHERE status = 'DONE' AND finished_at IS NOT NULL AND locked_at IS NULL),
		        count(*) FILTER (WHERE payload <> '') FROM background_jobs`).Scan(&done, &withPayload); err != nil {
		t.Fatal(err)
	}
	if done != 2 || withPayload != 0 {
		t.Fatalf("%d jobs DONE, %d still hold a payload; want 2 and 0 (a finished job keeps no payload)", done, withPayload)
	}
}

func TestRunDue_ordersByDueTime(t *testing.T) {
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(start)
	runner := jobs.NewRunner(pool, fake, quiet())
	var got []string
	runner.Register("test.note", func(_ context.Context, job jobs.Job) error {
		got = append(got, string(job.Payload))
		return nil
	})
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note", Payload: []byte("third"), RunAt: start.Add(3 * time.Minute)})
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note", Payload: []byte("first"), RunAt: start.Add(time.Minute)})
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note", Payload: []byte("second"), RunAt: start.Add(2 * time.Minute)})
	fake.Advance(time.Hour)
	if ran := runDue(t, runner); ran != 3 || got[0] != "first" || got[1] != "second" || got[2] != "third" {
		t.Fatalf("ran %d jobs in the order %q", ran, got)
	}
}

func TestRunDue_aFailedJobIsRetriedWithBackoffAndThenDead(t *testing.T) {
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(start)
	runner := jobs.NewRunner(pool, fake, quiet())
	runner.Register("test.fail", func(context.Context, jobs.Job) error {
		return jobs.Classify("smtp_unavailable", errors.New("dial tcp 10.0.0.7:25: connection refused, for mirjam@example.ch"))
	})
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.fail", Payload: []byte("payload")})

	due := start
	for attempt := 1; attempt < jobs.MaxAttempts; attempt++ {
		if ran := runDue(t, runner); ran != 1 {
			t.Fatalf("attempt %d: ran %d jobs", attempt, ran)
		}
		due = due.Add(jobs.Backoff(attempt))
		got := read(t, pool, "test.fail")
		if got.status != "QUEUED" || got.attempts != attempt || !got.runAt.Equal(due) || got.locked != nil {
			t.Fatalf("after attempt %d: %+v, want QUEUED and due at %s", attempt, got, due)
		}
		// Only the class is stored: no address, no reason.
		if got.lastError == nil || *got.lastError != "smtp_unavailable" {
			t.Fatalf("last_error after attempt %d: %v", attempt, got.lastError)
		}
		// Not before the backoff is over.
		fake.Set(due.Add(-time.Second))
		if ran := runDue(t, runner); ran != 0 {
			t.Fatalf("attempt %d was repeated before its backoff was over", attempt)
		}
		fake.Set(due)
	}
	if ran := runDue(t, runner); ran != 1 {
		t.Fatalf("last attempt: ran %d jobs", ran)
	}
	got := read(t, pool, "test.fail")
	if got.status != "DEAD" || got.attempts != jobs.MaxAttempts || got.finished == nil || *got.lastError != "smtp_unavailable" {
		t.Fatalf("after the last attempt: %+v, want DEAD", got)
	}
	fake.Advance(24 * time.Hour)
	if ran := runDue(t, runner); ran != 0 {
		t.Fatal("a dead job ran again")
	}
}

func TestBackoffAndClass(t *testing.T) {
	want := []time.Duration{time.Minute, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, time.Hour}
	for attempt, d := range want {
		if got := jobs.Backoff(attempt); got != d {
			t.Errorf("Backoff(%d) = %s, want %s", attempt, got, d)
		}
	}
	plain := errors.New("boom")
	if jobs.Class(plain) != "error" || jobs.Classify("x", nil) != nil {
		t.Fatal("an unclassified error has the class \"error\", and no error stays no error")
	}
	wrapped := jobs.Classify("smtp_rejected", plain)
	if jobs.Class(wrapped) != "smtp_rejected" || !errors.Is(wrapped, plain) || wrapped.Error() != "smtp_rejected: boom" {
		t.Fatalf("Classify: %v", wrapped)
	}
}

func TestRunDue_aJobWithoutAHandlerStaysQueued(t *testing.T) {
	pool := testfx.NewPool(t)
	runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
	runner.Register("test.note", func(context.Context, jobs.Job) error { return nil })
	// The job of a feature that is switched off.
	enqueue(t, pool, start, jobs.New{Feature: "epochs", Kind: "epochs.draw"})
	if ran := runDue(t, runner); ran != 0 {
		t.Fatalf("ran %d jobs", ran)
	}
	if got := read(t, pool, "epochs.draw"); got.status != "QUEUED" || got.attempts != 0 {
		t.Fatalf("the job without a handler: %+v", got)
	}
	// A runner without any handler finds nothing either.
	if ran := runDue(t, jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())); ran != 0 {
		t.Fatalf("a runner without handlers ran %d jobs", ran)
	}
}

func TestEnqueue_idempotencyKeyAndValidation(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	job := jobs.New{Feature: jobs.FeatureCore, Kind: "test.note", IdempotencyKey: "draw:epoch-3"}
	enqueue(t, pool, start, job)
	enqueue(t, pool, start.Add(time.Minute), job)
	var count int
	var created time.Time
	if err := pool.QueryRow(ctx, `SELECT count(*), min(created_at) FROM background_jobs`).Scan(&count, &created); err != nil {
		t.Fatal(err)
	}
	if count != 1 || !created.Equal(start) {
		t.Fatalf("%d jobs created at %s, want the first one only", count, created)
	}
	for _, bad := range []jobs.New{{Kind: "test.note"}, {Feature: jobs.FeatureCore}} {
		if err := jobs.Enqueue(ctx, pool, start, bad); err == nil {
			t.Errorf("Enqueue(%+v) must be refused", bad)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := jobs.Enqueue(cancelled, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note"}); err == nil {
		t.Error("Enqueue on a cancelled context must fail")
	}
}

func TestEnqueue_inATransactionIsInvisibleUntilCommit(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
	ran := 0
	runner.Register("test.note", func(context.Context, jobs.Job) error { ran++; return nil })

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := jobs.Enqueue(ctx, tx, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note"}); err != nil {
		t.Fatal(err)
	}
	if n := runDue(t, runner); n != 0 {
		t.Fatalf("ran %d jobs of a transaction that has not committed", n)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := runDue(t, runner); n != 1 || ran != 1 {
		t.Fatalf("ran %d jobs after the commit", n)
	}
}

func TestRunDue_requeuesWhatADeadProcessLeftRunning(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	fake := clocktest.NewFakeClock(start)
	runner := jobs.NewRunner(pool, fake, quiet())
	ran := 0
	runner.Register("test.note", func(_ context.Context, job jobs.Job) error {
		ran++
		if job.Attempt != 2 {
			t.Errorf("attempt %d, want 2: the abandoned run counts", job.Attempt)
		}
		return nil
	})
	if _, err := pool.Exec(ctx, `
		INSERT INTO background_jobs (feature, kind, payload, status, attempts, run_at, created_at, locked_at)
		VALUES ('core', 'test.note', '', 'RUNNING', 1, $1, $1, $1)`, start); err != nil {
		t.Fatal(err)
	}
	fake.Set(start.Add(jobs.Lease - time.Second))
	if n := runDue(t, runner); n != 0 {
		t.Fatal("a job was taken from a run that may still be under way")
	}
	fake.Set(start.Add(jobs.Lease))
	if n := runDue(t, runner); n != 1 || ran != 1 {
		t.Fatalf("ran %d jobs once the lease was over", n)
	}
}

func TestRunDue_deletesFinishedJobsAfterAWeek(t *testing.T) {
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(start)
	runner := jobs.NewRunner(pool, fake, quiet())
	runner.Register("test.note", func(context.Context, jobs.Job) error { return nil })
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note"})
	runDue(t, runner)

	count := func() (n int) {
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM background_jobs`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	fake.Set(start.Add(jobs.KeepDone - time.Second))
	runDue(t, runner)
	if count() != 1 {
		t.Fatal("the finished job was deleted early")
	}
	fake.Set(start.Add(jobs.KeepDone))
	runDue(t, runner)
	if count() != 0 {
		t.Fatal("the finished job is still there after a week")
	}
}

// Two runners (two processes during a roll-out) and many jobs: SKIP LOCKED hands every job to
// exactly one of them. Runs under -race.
func TestRunDue_twoRunnersNeverRunAJobTwice(t *testing.T) {
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(start)
	const total = 60
	for i := range total {
		enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note", Payload: []byte{byte(i)}})
	}
	var mu sync.Mutex
	seen := map[byte]int{}
	handler := func(_ context.Context, job jobs.Job) error {
		mu.Lock()
		defer mu.Unlock()
		seen[job.Payload[0]]++
		return nil
	}
	var wg sync.WaitGroup
	counts := make([]int, 4)
	for i := range counts {
		runner := jobs.NewRunner(pool, fake, quiet())
		runner.Register("test.note", handler)
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := runner.RunDue(context.Background())
			if err != nil {
				t.Error(err)
			}
			counts[i] = n
		}()
	}
	wg.Wait()
	sum := 0
	for _, n := range counts {
		sum += n
	}
	if sum != total || len(seen) != total {
		t.Fatalf("%d runs of %d different jobs, want %d of each", sum, len(seen), total)
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("job %d ran %d times", id, n)
		}
	}
}

// One runner: a second RunDue (quiesce) waits for the batch under way, so nothing that was due
// is still running when it returns.
func TestRunDue_waitsForTheBatchUnderWay(t *testing.T) {
	pool := testfx.NewPool(t)
	runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
	entered := make(chan struct{})
	release := make(chan struct{})
	finished := false
	runner.Register("test.note", func(context.Context, jobs.Job) error {
		close(entered)
		<-release
		finished = true
		return nil
	})
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note"})

	first := make(chan error, 1)
	go func() {
		_, err := runner.RunDue(context.Background())
		first <- err
	}()
	<-entered
	second := make(chan bool, 1)
	go func() {
		_, err := runner.RunDue(context.Background())
		if err != nil {
			t.Error(err)
		}
		second <- finished
	}()
	// Whenever the second call gets to run: it cannot return before the job has finished, and it
	// reads `finished` after the batch of the first (without the lock the race detector reports it).
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if sawFinished := <-second; !sawFinished {
		t.Fatal("the second RunDue returned before the job had finished")
	}
}

// Settled waits for the first look of the runner and of its lanes: a server is at rest only then, and its goroutines are counted from then on.
func TestSettled_afterTheFirstLookOfEveryLane(t *testing.T) {
	pool := testfx.NewPool(t)
	runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
	lane := runner.Lane()
	looking, goOn := make(chan struct{}), make(chan struct{})
	lane.Register("test.note", func(context.Context, jobs.Job) error {
		close(looking)
		<-goOn
		return nil
	})
	if err := jobs.Enqueue(context.Background(), pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note"}); err != nil {
		t.Fatal(err)
	}
	looked := make(chan struct{}, 1)
	runner.OnStep(func() {
		select {
		case looked <- struct{}{}:
		default:
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := runner.Start(ctx)
	<-looking
	<-looked
	gone, stop := context.WithCancel(context.Background())
	stop()
	for range 50 { // of a context that is done and a look that is over, select takes either
		if err := runner.Settled(gone); err == nil {
			t.Fatal("settled while a lane still looks")
		}
	}
	close(goOn)
	if err := runner.Settled(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	<-done
}

func TestRun_runsAJobAfterWakeAndEndsWithItsContext(t *testing.T) {
	pool := testfx.NewPool(t)
	atRest := testfx.GoroutineBaseline(t)
	runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
	ran := make(chan struct{}, 1)
	runner.Register("test.note", func(context.Context, jobs.Job) error {
		ran <- struct{}{}
		return nil
	})
	firstLook := make(chan struct{}, 1)
	runner.OnStep(func() {
		select {
		case firstLook <- struct{}{}:
		default:
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		<-runner.Start(ctx)
		close(stopped)
	}()

	// The loop's first look (it finds nothing) is over: from here it waits for PollInterval or a
	// Wake, so only the Wake can run the job within the patience below.
	<-firstLook
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note"})
	runner.Wake()
	// Polled, not a fixed deadline: on a loaded machine the database round trips of a -race run
	// take longer than a short constant, so the patience is generous but clearly below the poll
	// interval (10 s): without Wake the job would not run before the next look and this fails.
	testfx.EventuallyWithin(t, jobs.PollInterval/2, "the job runs after Wake (the next look is PollInterval away)", func() bool {
		select {
		case <-ran:
			return true
		default:
			return false
		}
	})
	cancel()
	testfx.EventuallyWithin(t, time.Minute, "Run ends with its context", func() bool {
		select {
		case <-stopped:
			return true
		default:
			return false
		}
	})
	atRest()
}

func TestRunDue_reportsADatabaseThatIsGone(t *testing.T) {
	pool := testfx.NewPool(t)
	runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
	runner.Register("test.note", func(context.Context, jobs.Job) error { return nil })
	if _, err := pool.Exec(context.Background(), `ALTER TABLE background_jobs RENAME TO background_jobs_gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunDue(context.Background()); err == nil {
		t.Fatal("RunDue must report that the table is gone")
	}
	// The runner logs it and keeps looking; it ends with its context.
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		<-runner.Start(ctx)
		close(stopped)
	}()
	runner.Wake()
	cancel()
	<-stopped
}

func TestRunDue_stopsBetweenJobsWhenItsContextEnds(t *testing.T) {
	pool := testfx.NewPool(t)
	runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
	ctx, cancel := context.WithCancel(context.Background())
	ran := 0
	runner.Register("test.note", func(context.Context, jobs.Job) error {
		ran++
		cancel() // a shutdown arrives during the first job
		return nil
	})
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note"})
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.note"})
	n, err := runner.RunDue(ctx)
	if n != 1 || ran != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("ran %d jobs, err %v; want one job and context.Canceled", n, err)
	}
	// The job that ran is recorded although the context had ended; the other one is still queued.
	var done, queued int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FILTER (WHERE status = 'DONE'), count(*) FILTER (WHERE status = 'QUEUED') FROM background_jobs`).Scan(&done, &queued); err != nil {
		t.Fatal(err)
	}
	if done != 1 || queued != 1 {
		t.Fatalf("%d DONE and %d QUEUED, want 1 and 1", done, queued)
	}
}

// A kind may have a longer limit of its own, never one near the lease, after which another process would take the job over.
func TestRegisterWithin_aLimitOfItsOwn(t *testing.T) {
	pool := testfx.NewPool(t)
	runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
	ends := map[string]time.Time{}
	h := func(ctx context.Context, job jobs.Job) error {
		ends[job.Kind], _ = ctx.Deadline()
		return nil
	}
	runner.Register("test.usual", h)
	runner.RegisterWithin("test.longer", 3*time.Minute, h)
	runner.RegisterWithin("test.longest", 24*time.Hour, h)
	for i, kind := range []string{"test.usual", "test.longer", "test.longest"} {
		enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: kind, RunAt: start.Add(time.Duration(i-3) * time.Minute)})
	}
	runDue(t, runner)
	for _, tc := range []struct {
		kind string
		more time.Duration
	}{{"test.longer", 3*time.Minute - jobs.HandlerTimeout}, {"test.longest", jobs.Lease/2 - jobs.HandlerTimeout}} {
		if got := ends[tc.kind].Sub(ends["test.usual"]); got < tc.more || got > tc.more+30*time.Second {
			t.Errorf("%s ends %s after the usual limit, want %s", tc.kind, got, tc.more)
		}
	}
}

func TestRegister_refusesASecondHandlerForAKind(t *testing.T) {
	runner := jobs.NewRunner(nil, clocktest.NewFakeClock(start), quiet())
	runner.Register("test.note", func(context.Context, jobs.Job) error { return nil })
	defer func() {
		if recover() == nil {
			t.Fatal("a second handler for the same kind must panic at start-up")
		}
	}()
	runner.Register("test.note", func(context.Context, jobs.Job) error { return nil })
}

// A lane goes beside its runner: a handler there that waits for somebody else delays nobody, and both end together.
func TestLane_delaysNobody(t *testing.T) {
	pool := testfx.NewPool(t)
	runner := jobs.NewRunner(pool, clocktest.NewFakeClock(start), quiet())
	entered, mailed := make(chan struct{}), make(chan struct{})
	runner.Lane().Register("test.slow", func(ctx context.Context, _ jobs.Job) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	})
	runner.Register("test.mail", func(context.Context, jobs.Job) error { close(mailed); return nil })
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.slow"})
	ctx, stop := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() { defer close(over); <-runner.Start(ctx) }()
	<-entered
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.mail"})
	runner.Wake()
	<-mailed
	stop()
	<-over
	if got := read(t, pool, "test.slow"); got.status != "QUEUED" || got.locked != nil {
		t.Errorf("the interrupted job: %+v", got)
	}
}

// RunDue includes the lanes; a job that has to wait goes back without an attempt.
func TestLater_isNoAttempt(t *testing.T) {
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(start)
	runner := jobs.NewRunner(pool, fake, quiet())
	runner.Lane().Register("test.wait", func(_ context.Context, job jobs.Job) error {
		if job.Attempt != 1 {
			t.Errorf("attempt %d", job.Attempt)
		}
		return jobs.Later("busy", fake.Now().Add(10*time.Minute))
	})
	enqueue(t, pool, start, jobs.New{Feature: jobs.FeatureCore, Kind: "test.wait"})
	for i := range 2 * jobs.MaxAttempts {
		if ran := runDue(t, runner); ran != 1 {
			t.Fatalf("look %d: ran %d jobs", i, ran)
		}
		got := read(t, pool, "test.wait")
		if got.status != "QUEUED" || got.attempts != 0 || !got.runAt.Equal(fake.Now().Add(10*time.Minute)) || got.lastError == nil || *got.lastError != "busy" {
			t.Fatalf("look %d: %+v", i, got)
		}
		fake.Advance(10 * time.Minute)
	}
}
