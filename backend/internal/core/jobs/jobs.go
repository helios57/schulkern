// Package jobs is the job queue: the table background_jobs, claimed with FOR
// UPDATE SKIP LOCKED, and one runner per process (REQ-TECH-DB-004; AGENTS.md
// §7: a table instead of a queue library).
//
// A job is enqueued in the transaction of the change that causes it. The
// runner claims a due job (QUEUED → RUNNING), calls the handler registered for
// its kind and finishes it: DONE, or back to QUEUED with a later run_at, or
// DEAD after MaxAttempts. A job whose kind has no handler (a disabled feature)
// stays queued.
//
// Three sources of time (AGENTS.md §5): whether a job is due is decided by the
// injected clock.Clock; the pause between two looks is clock.Wait (Loop); a
// handler limits its I/O with the context it gets.
package jobs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
)

const (
	// PollInterval is the pause between two looks of the runner when nothing wakes it.
	PollInterval = 10 * time.Second
	// MaxAttempts is how often a job is tried before it is DEAD.
	MaxAttempts = 5
	// Lease is how long a job may be RUNNING before a runner takes it for the
	// leftover of a process that died, and queues it again.
	Lease = 10 * time.Minute
	// KeepDone is how long a finished job stays in the table (its payload is cleared at once).
	KeepDone = 7 * 24 * time.Hour
	// HandlerTimeout limits one run of a handler.
	HandlerTimeout = time.Minute

	// FeatureCore is the feature name of jobs that belong to the core.
	FeatureCore = "core"
)

// Backoff is the pause before attempt+1 after attempt failed: 1, 5, 15 and 60 minutes.
func Backoff(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return time.Minute
	case attempt == 2:
		return 5 * time.Minute
	case attempt == 3:
		return 15 * time.Minute
	}
	return time.Hour
}

// DB is what Enqueue needs: a transaction (the usual case), a connection or a pool.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// New is a job to enqueue.
type New struct {
	Feature string // FeatureCore or a feature's name
	Kind    string
	Payload []byte // Protobuf wire format
	// RunAt is when the job is due; the zero value means at once.
	RunAt time.Time
	// IdempotencyKey, when set, makes a second Enqueue with the same key a no-op.
	IdempotencyKey string
}

// Enqueue stores a job. now is the instant of the injected clock. Call Wake on
// the runner after the transaction has committed.
func Enqueue(ctx context.Context, db DB, now time.Time, job New) error {
	if job.Feature == "" || job.Kind == "" {
		return errors.New("jobs: a job needs a feature and a kind")
	}
	runAt := job.RunAt
	if runAt.IsZero() {
		runAt = now
	}
	var key *string
	if job.IdempotencyKey != "" {
		key = &job.IdempotencyKey
	}
	payload := job.Payload
	if payload == nil {
		payload = []byte{}
	}
	_, err := db.Exec(ctx, `
		INSERT INTO background_jobs (feature, kind, payload, idempotency_key, status, run_at, created_at)
		VALUES ($1, $2, $3, $4, 'QUEUED', $5, $6)
		ON CONFLICT (idempotency_key) DO NOTHING`,
		job.Feature, job.Kind, payload, key, runAt, now)
	if err != nil {
		return fmt.Errorf("jobs: enqueueing %s: %w", job.Kind, err)
	}
	return nil
}

// EnqueueAll stores a job of one kind for each payload, due at once, in one statement.
func EnqueueAll(ctx context.Context, db DB, now time.Time, feature, kind string, payloads [][]byte) error {
	if len(payloads) == 0 {
		return nil
	}
	if feature == "" || kind == "" {
		return errors.New("jobs: a job needs a feature and a kind")
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO background_jobs (feature, kind, payload, status, run_at, created_at)
		SELECT $1, $2, p.payload, 'QUEUED', $4, $4 FROM unnest($3::bytea[]) WITH ORDINALITY p (payload, n) ORDER BY p.n`,
		feature, kind, payloads, now); err != nil {
		return fmt.Errorf("jobs: enqueueing %s: %w", kind, err)
	}
	return nil
}

// Job is a claimed job as its handler sees it.
type Job struct {
	ID      string
	Feature string
	Kind    string
	Payload []byte
	Attempt int // 1 for the first run
}

// Handler runs one job. An error queues the job again (see Backoff); wrap it
// with Classify to name its class in background_jobs.last_error.
type Handler func(ctx context.Context, job Job) error

type classified struct {
	class string
	err   error
}

func (c *classified) Error() string { return c.class + ": " + c.err.Error() }
func (c *classified) Unwrap() error { return c.err }

// Classify names the class of an error ("smtp_unavailable"). Only the class is
// stored with the job and logged: never a name, an address, a body or a reason
// (AGENTS.md §5).
func Classify(class string, err error) error {
	if err == nil {
		return nil
	}
	return &classified{class: class, err: err}
}

// Class returns the class of a handler's error: the one given to Classify, else "error".
func Class(err error) string {
	var c *classified
	if errors.As(err, &c) {
		return c.class
	}
	return "error"
}

type later struct {
	at    time.Time
	class string
}

func (l *later) Error() string { return l.class + ": later" }

// Later is what a handler returns for a job that has to wait until an instant because of something that is not its own fault, such as a service
// that is left alone for a while: the run does not count as an attempt. The handler itself ends a wait that has lasted too long.
func Later(class string, at time.Time) error { return &later{at: at, class: class} }

// Runner runs the due jobs of one process, one after the other. What may take long because of somebody else has a lane beside it (Lane).
type Runner struct {
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger

	handlers map[string]Handler
	limits   map[string]time.Duration // of the kinds with a limit of their own
	kinds    []string

	lanes []*Runner

	looked    chan struct{} // closed after the first look of the loop
	firstLook sync.Once

	batch sync.Mutex // one RunDue at a time: Quiesce waits for a batch of the loop
	loop  Loop

	onStep func() // set by tests only (export_test.go): called after every look of the runner
}

// NewRunner returns a runner without handlers. Register them before Start or RunDue.
func NewRunner(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Runner {
	return &Runner{pool: pool, clock: c, log: log, handlers: map[string]Handler{}, limits: map[string]time.Duration{}, looked: make(chan struct{})}
}

// Register sets the handler of a kind. Not safe for use next to Start or RunDue.
func (r *Runner) Register(kind string, h Handler) {
	if _, dup := r.handlers[kind]; dup {
		panic("jobs: two handlers for the kind " + kind)
	}
	r.handlers[kind] = h
	r.kinds = append(r.kinds, kind)
}

// RegisterWithin sets the handler of a kind whose run may take longer than HandlerTimeout, at most half of Lease. The other jobs wait meanwhile.
func (r *Runner) RegisterWithin(kind string, limit time.Duration, h Handler) {
	r.Register(kind, h)
	r.limits[kind] = min(limit, Lease/2)
}

// Lane returns a runner that goes beside this one: whoever registers there delays nobody here. It runs, wakes and ends with this one. Not safe for
// use next to Start or RunDue.
func (r *Runner) Lane() *Runner {
	lane := NewRunner(r.pool, r.clock, r.log)
	r.lanes = append(r.lanes, lane)
	return lane
}

// Start looks for due jobs until ctx is done: every PollInterval, and at once after Wake. The channel it returns is closed when the runner and its lanes
// have ended. Every goroutine of them exists when Start returns, so whoever counts the goroutines of a server that is ready counts them all.
func (r *Runner) Start(ctx context.Context) <-chan struct{} {
	lanes := make([]<-chan struct{}, len(r.lanes))
	for i, lane := range r.lanes {
		lanes[i] = lane.Start(ctx)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.look(ctx)
		for _, lane := range lanes {
			<-lane
		}
	}()
	return done
}

func (r *Runner) look(ctx context.Context) {
	r.loop.Run(ctx, PollInterval, func(ctx context.Context) {
		if _, err := r.runDue(ctx); err != nil && ctx.Err() == nil {
			// The next look follows after the interval: that is the backoff while the database is down.
			r.log.Warn("jobs: looking for due jobs failed", "class", "database")
		}
		r.firstLook.Do(func() { close(r.looked) })
		if r.onStep != nil {
			r.onStep()
		}
	})
}

// Settled waits until the runner and its lanes, once started, have looked for the first time. Until then a look may still open a connection to the
// database, with a goroutine of the pool: whoever measures a server at rest waits for it.
func (r *Runner) Settled(ctx context.Context) error {
	select {
	case <-r.looked:
	case <-ctx.Done():
		return ctx.Err()
	}
	for _, lane := range r.lanes {
		if err := lane.Settled(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Wake makes the runner look now. Call it after a transaction that enqueued a job has committed.
func (r *Runner) Wake() {
	r.loop.Wake()
	for _, lane := range r.lanes {
		lane.Wake()
	}
}

// RunDue runs every job that is due at the clock's instant, one after the
// other, then those of the lanes, and returns how many it ran. It returns when
// none is left, and it waits for a batch that is under way: after RunDue
// nothing that was due is still running in this process. The test build's
// quiesce calls it.
func (r *Runner) RunDue(ctx context.Context) (int, error) {
	ran, err := r.runDue(ctx)
	for _, lane := range r.lanes {
		if err != nil {
			break
		}
		var n int
		n, err = lane.RunDue(ctx)
		ran += n
	}
	return ran, err
}

func (r *Runner) runDue(ctx context.Context) (int, error) {
	r.batch.Lock()
	defer r.batch.Unlock()

	// The bookkeeping queries are short and are not cut by a shutdown: a job is never left RUNNING
	// because its last UPDATE was cancelled.
	db := context.WithoutCancel(ctx)
	now := r.clock.Now()
	if _, err := r.pool.Exec(db, `
		UPDATE background_jobs SET status = 'QUEUED', locked_at = NULL
		WHERE status = 'RUNNING' AND locked_at <= $1`, now.Add(-Lease)); err != nil {
		return 0, fmt.Errorf("jobs: requeueing abandoned jobs: %w", err)
	}
	if _, err := r.pool.Exec(db, `
		DELETE FROM background_jobs WHERE status = 'DONE' AND finished_at <= $1`, now.Add(-KeepDone)); err != nil {
		return 0, fmt.Errorf("jobs: deleting finished jobs: %w", err)
	}

	ran := 0
	for ctx.Err() == nil {
		job, found, err := r.claim(db)
		if err != nil {
			return ran, err
		}
		if !found {
			break
		}
		runCtx, cancel := context.WithTimeout(ctx, cmp.Or(r.limits[job.Kind], HandlerTimeout))
		runErr := r.handlers[job.Kind](runCtx, job)
		cancel()
		if err := r.finish(db, job, runErr); err != nil {
			return ran, err
		}
		ran++
	}
	return ran, ctx.Err()
}

// claim takes the job that has been due the longest, among the kinds that have a handler.
func (r *Runner) claim(ctx context.Context) (Job, bool, error) {
	var job Job
	err := r.pool.QueryRow(ctx, `
		UPDATE background_jobs SET status = 'RUNNING', locked_at = $1, attempts = attempts + 1
		WHERE job_id = (
			SELECT job_id FROM background_jobs
			WHERE status = 'QUEUED' AND run_at <= $1 AND kind = ANY($2)
			ORDER BY run_at, job_id
			LIMIT 1
			FOR UPDATE SKIP LOCKED)
		RETURNING job_id::text, feature, kind, payload, attempts`,
		r.clock.Now(), r.kinds).Scan(&job.ID, &job.Feature, &job.Kind, &job.Payload, &job.Attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, fmt.Errorf("jobs: claiming a job: %w", err)
	}
	return job, true, nil
}

// finish records the outcome of a run. A finished job keeps no payload.
func (r *Runner) finish(ctx context.Context, job Job, runErr error) error {
	now := r.clock.Now()
	var err error
	var wait *later
	switch {
	case errors.As(runErr, &wait):
		_, err = r.pool.Exec(ctx, `
			UPDATE background_jobs
			SET status = 'QUEUED', run_at = greatest($2, $3::timestamptz + interval '1 second'), locked_at = NULL, last_error = $4, attempts = attempts - 1
			WHERE job_id = $1::uuid`, job.ID, wait.at, now, wait.class)
	case runErr == nil:
		_, err = r.pool.Exec(ctx, `
			UPDATE background_jobs
			SET status = 'DONE', finished_at = $2, locked_at = NULL, last_error = NULL, payload = ''
			WHERE job_id = $1::uuid`, job.ID, now)
	case job.Attempt >= MaxAttempts:
		r.log.Error("jobs: a job is dead", "kind", job.Kind, "class", Class(runErr), "attempts", job.Attempt)
		_, err = r.pool.Exec(ctx, `
			UPDATE background_jobs
			SET status = 'DEAD', finished_at = $2, locked_at = NULL, last_error = $3
			WHERE job_id = $1::uuid`, job.ID, now, Class(runErr))
	default:
		r.log.Warn("jobs: a job failed and is queued again", "kind", job.Kind, "class", Class(runErr), "attempt", job.Attempt)
		_, err = r.pool.Exec(ctx, `
			UPDATE background_jobs
			SET status = 'QUEUED', run_at = $2, locked_at = NULL, last_error = $3
			WHERE job_id = $1::uuid`, job.ID, now.Add(Backoff(job.Attempt)), Class(runErr))
	}
	if err != nil {
		return fmt.Errorf("jobs: finishing a job: %w", err)
	}
	return nil
}
