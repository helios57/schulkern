package events

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

const (
	// PollInterval is the pause between two looks of the relay when no notification wakes it.
	PollInterval = 10 * time.Second
	// LeaderPoll is how often an instance that is not the leader tries to become it: a second
	// instance takes over within this time when the leader stops (UJ-12.E6). The Deployment uses the
	// Recreate strategy, so a roll-out has no second instance; the new pod leads at its first attempt.
	LeaderPoll = 5 * time.Second
	// BatchSize is how many events one stamping claims.
	BatchSize = 256
	// LeaderLock is the session advisory lock of the one relay per database ("schulkern.outbox").
	LeaderLock int64 = 0x5343_4b5f_4f55_5442
)

// Backoff is the pause before reconnecting after the failure-th failure in a row: 1, 2, 4, 8, 16 s,
// then 30 s.
func Backoff(failure int) time.Duration {
	if failure < 1 {
		failure = 1
	}
	if failure > 5 {
		return 30 * time.Second
	}
	return time.Second << (failure - 1)
}

// Connector opens the relay's own connection (it holds the leader lock and listens on Channel).
type Connector func(ctx context.Context) (*pgx.Conn, error)

// ConnectorFor returns a Connector for the pool's database, with application_name schulkern-relay.
func ConnectorFor(pool *pgxpool.Pool) Connector {
	return func(ctx context.Context) (*pgx.Conn, error) {
		cfg := pool.Config().ConnConfig.Copy()
		cfg.RuntimeParams["application_name"] = "schulkern-relay"
		return pgx.ConnectConfig(ctx, cfg)
	}
}

// Relay stamps published_seq on committed events and publishes them to the hub. Only the leader
// (the holder of the advisory lock on its own connection) stamps; the stamping itself runs on the
// pool, one batch at a time.
type Relay struct {
	pool    *pgxpool.Pool
	connect Connector
	hub     *Hub
	log     *slog.Logger

	leading atomic.Bool
	stamp   sync.Mutex // one Drain at a time: Quiesce waits for a batch of the loop
	loop    jobs.Loop
}

// NewRelay returns a relay; connect defaults to ConnectorFor(pool).
func NewRelay(pool *pgxpool.Pool, connect Connector, hub *Hub, log *slog.Logger) *Relay {
	if connect == nil {
		connect = ConnectorFor(pool)
	}
	return &Relay{pool: pool, connect: connect, hub: hub, log: log}
}

// Leading reports whether this relay holds the leader lock.
func (r *Relay) Leading() bool { return r.leading.Load() }

// Run keeps the relay going until ctx is done: it becomes the leader when it can, listens for
// notifications and stamps on every notification and every PollInterval. A lost connection (the
// database restarted or is down) is retried with Backoff; an instance that is not the leader
// tries again every LeaderPoll. ready, if not nil, is closed after the first attempt to lead,
// successful or not, so a caller can start serving with the leadership settled.
func (r *Relay) Run(ctx context.Context, ready chan<- struct{}) {
	stampDone := make(chan struct{})
	go func() {
		defer close(stampDone)
		r.loop.Run(ctx, PollInterval, func(ctx context.Context) {
			if err := r.Drain(ctx); err != nil && ctx.Err() == nil {
				r.log.Warn("events: stamping failed", "class", "database")
			}
		})
	}()
	defer func() { <-stampDone }()

	failures := 0
	for ctx.Err() == nil {
		led, err := r.lead(ctx, ready)
		ready = nil
		if ctx.Err() != nil {
			return
		}
		pause := LeaderPoll
		if err != nil {
			if led {
				failures = 0 // it was the leader until the connection broke
			}
			failures++
			pause = Backoff(failures)
			r.log.Warn("events: the relay lost its database connection", "class", "database", "retry_in", pause.String())
		} else {
			failures = 0 // another instance is the leader
		}
		_ = clock.Wait(ctx, pause)
	}
}

// lead opens the relay's connection, takes the leader lock and listens until the connection ends.
// led reports whether it was the leader; err is nil when it was simply not the leader.
func (r *Relay) lead(ctx context.Context, ready chan<- struct{}) (led bool, err error) {
	settled := func() {
		if ready != nil {
			close(ready)
			ready = nil
		}
	}
	defer settled()
	conn, err := r.connect(ctx)
	if err != nil {
		return false, fmt.Errorf("events: connecting: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, LeaderLock).Scan(&led); err != nil {
		return false, fmt.Errorf("events: taking the leader lock: %w", err)
	}
	if !led {
		return false, nil
	}
	if _, err := conn.Exec(ctx, "LISTEN "+Channel); err != nil {
		return true, fmt.Errorf("events: listening: %w", err)
	}
	var head int64
	if err := conn.QueryRow(ctx, `SELECT last_seq FROM outbox_cursor`).Scan(&head); err != nil {
		return true, fmt.Errorf("events: reading the cursor: %w", err)
	}
	r.hub.raiseHead(head)
	r.leading.Store(true)
	defer r.leading.Store(false)
	settled()
	// What was committed while nobody was the leader is stamped now.
	r.loop.Wake()

	for {
		if _, err := conn.WaitForNotification(ctx); err != nil {
			if ctx.Err() != nil {
				return true, nil
			}
			return true, fmt.Errorf("events: waiting for a notification: %w", err)
		}
		r.loop.Wake()
	}
}

// Drain stamps and publishes every committed event that has no published_seq yet, batch by batch,
// and returns when none is left. It does nothing when this relay is not the leader. The test
// build's quiesce calls it after the due jobs.
func (r *Relay) Drain(ctx context.Context) error {
	r.stamp.Lock()
	defer r.stamp.Unlock()
	for r.leading.Load() {
		batch, err := r.stampBatch(context.WithoutCancel(ctx))
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		r.hub.Publish(batch)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return nil
}

// stampQuery numbers up to BatchSize committed events in (created_at, event_id) order, continuing
// the cursor without a gap (REALTIME-AND-TRANSPORT §2.2). Rows of transactions that have not
// committed are invisible and are stamped in a later batch.
const stampQuery = `
	WITH claimed AS (
		SELECT event_id, row_number() OVER (ORDER BY created_at, event_id) AS rn
		FROM (SELECT event_id, created_at FROM domain_events
		      WHERE published_seq IS NULL
		      ORDER BY created_at, event_id LIMIT $1
		      FOR UPDATE SKIP LOCKED) c),
	base AS (
		UPDATE outbox_cursor SET last_seq = last_seq + (SELECT count(*) FROM claimed)
		RETURNING last_seq - (SELECT count(*) FROM claimed) AS start)
	UPDATE domain_events e SET published_seq = base.start + claimed.rn
	FROM claimed, base WHERE e.event_id = claimed.event_id
	RETURNING e.published_seq, e.scopes, e.type, e.entity_id::text, e.row_version, e.payload`

func (r *Relay) stampBatch(ctx context.Context) ([]Event, error) {
	rows, err := r.pool.Query(ctx, stampQuery, BatchSize)
	if err != nil {
		return nil, fmt.Errorf("events: stamping: %w", err)
	}
	batch, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Event, error) {
		var e Event
		err := row.Scan(&e.Seq, &e.Scopes, &e.Type, &e.EntityID, &e.RowVersion, &e.Payload)
		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("events: stamping: %w", err)
	}
	// RETURNING has no order of its own.
	slices.SortFunc(batch, func(a, b Event) int { return cmp.Compare(a.Seq, b.Seq) })
	return batch, nil
}
