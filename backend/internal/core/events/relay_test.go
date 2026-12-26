package events_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/outbox"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

var at = time.Date(2027, 1, 11, 8, 0, 0, 0, time.UTC)

// startRelay runs a relay on the pool until the test ends and returns once it leads (or not).
func startRelay(t *testing.T, pool *pgxpool.Pool, hub *events.Hub) *events.Relay {
	t.Helper()
	r := events.NewRelay(pool, nil, hub, quiet())
	ctx, cancel := context.WithCancel(context.Background())
	ready, done := make(chan struct{}), make(chan struct{})
	go func() {
		r.Run(ctx, ready)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	<-ready
	return r
}

// appendEvent writes one event in a transaction of its own, as a change does.
func appendEvent(t *testing.T, pool *pgxpool.Pool, scope, entity string, createdAt time.Time) {
	t.Helper()
	appendTyped(t, pool, "test.Thing", scope, entity, createdAt)
}

func appendTyped(t *testing.T, pool *pgxpool.Pool, eventType, scope, entity string, createdAt time.Time) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Error(err)
		return
	}
	defer tx.Rollback(ctx)
	if err := events.Append(ctx, tx, createdAt, events.New{Scopes: []string{scope}, Type: eventType, EntityID: entity, RowVersion: 1, Payload: []byte{1}}); err != nil {
		t.Error(err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		t.Error(err)
	}
}

func uuidN(n int) string {
	const hex = "0123456789abcdef"
	b := []byte("0190a000-0000-7000-8000-000000000000")
	for i := len(b) - 1; n > 0; i-- {
		b[i] = hex[n%16]
		n /= 16
	}
	return string(b)
}

// REQ-TECH-DB-003: 50 writers commit at once while the relay stamps; every event gets a
// published_seq, the numbers have no gap and no double, and a subscriber sees them in order.
func TestRelay_fiftyConcurrentWritersLeaveNoGapInPublishedSeq(t *testing.T) {
	pool := testfx.NewPool(t)
	hub := events.NewHub()
	r := startRelay(t, pool, hub)
	if !r.Leading() {
		t.Fatal("the only relay is not the leader")
	}
	sub, _ := hub.Subscribe([]string{"user:all"})
	defer hub.Unsubscribe(sub)

	const writers = 50
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			// Instants that do not follow the commit order: the relay numbers what has committed.
			appendEvent(t, pool, "user:all", uuidN(i+1), at.Add(time.Duration(writers-i)*time.Millisecond))
		})
		if i%10 == 0 {
			wg.Go(func() {
				if err := r.Drain(context.Background()); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	if err := r.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}

	rows, err := pool.Query(context.Background(), `SELECT published_seq FROM domain_events ORDER BY published_seq NULLS FIRST`)
	if err != nil {
		t.Fatal(err)
	}
	var seqs []*int64
	for rows.Next() {
		var s *int64
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		seqs = append(seqs, s)
	}
	if len(seqs) != writers {
		t.Fatalf("%d events stored, want %d", len(seqs), writers)
	}
	for i, s := range seqs {
		if s == nil || *s != int64(i+1) {
			t.Fatalf("published_seq #%d = %v, want %d (no gap, none left unstamped)", i, s, i+1)
		}
	}
	var cursor int64
	if err := pool.QueryRow(context.Background(), `SELECT last_seq FROM outbox_cursor`).Scan(&cursor); err != nil || cursor != writers {
		t.Fatalf("outbox_cursor.last_seq = %d (%v), want %d", cursor, err, writers)
	}

	seen := map[string]bool{}
	var last int64
	var queue []events.Event
	for range writers {
		if len(queue) == 0 {
			queue = <-sub.Events()
		}
		e := queue[0]
		queue = queue[1:]
		if e.Seq != last+1 || seen[e.EntityID] {
			t.Fatalf("event %d after %d (entity %s twice: %v)", e.Seq, last, e.EntityID, seen[e.EntityID])
		}
		seen[e.EntityID], last = true, e.Seq
	}
	if hub.Head() != writers {
		t.Fatalf("hub head %d, want %d", hub.Head(), writers)
	}
}

// The same event for many accounts in one statement (outbox.AppendToUsers) is what one Append for each of them writes: the same rows,
// published in the order the accounts were named, between the events before and after it.
func TestRelay_oneStatementForManyAccountsIsOneEventForEach(t *testing.T) {
	ctx := context.Background()
	users := make([]string, 120)
	for i := range users {
		users[i] = uuidN((i*37)%len(users) + 1) // no order of their own
	}
	school := func(name string) events.New {
		return events.New{Scopes: []string{"school"}, Type: name, EntityID: uuidN(500), RowVersion: 1}
	}
	published := func(append func(tx pgx.Tx) error) []string {
		pool := testfx.NewPool(t)
		r := startRelay(t, pool, events.NewHub())
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if err := events.Append(ctx, tx, at, school("test.Before")); err != nil {
				return err
			}
			if err := append(tx); err != nil {
				return err
			}
			return events.Append(ctx, tx, at, school("test.After"))
		}); err != nil {
			t.Fatal(err)
		}
		if err := r.Drain(ctx); err != nil {
			t.Fatal(err)
		}
		rows, err := pool.Query(ctx, `SELECT concat_ws(' ', published_seq, created_at, scopes, type, entity_id, row_version, payload) FROM domain_events ORDER BY published_seq NULLS FIRST`)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	each := published(func(tx pgx.Tx) error {
		for _, id := range users {
			if err := events.Append(ctx, tx, at, events.New{Scopes: []string{events.UserScope(id)}, Type: "test.Thing", EntityID: id, RowVersion: 1}); err != nil {
				return err
			}
		}
		return nil
	})
	together := published(func(tx pgx.Tx) error { return outbox.AppendToUsers(ctx, tx, at, "test.Thing", users) })
	if len(each) != len(users)+2 || !slices.Equal(together, each) {
		t.Fatalf("one statement publishes\n%s\none for each\n%s", strings.Join(together, "\n"), strings.Join(each, "\n"))
	}
	if none := published(func(tx pgx.Tx) error { return outbox.AppendToUsers(ctx, tx, at, "test.Thing", nil) }); len(none) != 2 {
		t.Fatalf("nobody to tell: %v", none)
	}
}

// The events of one transaction, all of one instant, are published in the order they were appended.
func TestRelay_eventsOfOneTransactionKeepTheirOrder(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	r := startRelay(t, pool, events.NewHub())
	want := []string{"test.Third", "test.First", "test.Second", "test.Fifth", "test.Fourth"} // no order of their own
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for i, name := range want {
			if err := events.Append(ctx, tx, at, events.New{Scopes: []string{"school"}, Type: name,
				EntityID: "00000000-0000-4000-8000-000000000001", RowVersion: int64(len(want) - i)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT type FROM domain_events WHERE published_seq IS NOT NULL ORDER BY published_seq`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("published %v, appended %v", got, want)
	}
}

// One relay per database: a second instance does not lead and does not stamp.
func TestRelay_aSecondInstanceIsNotTheLeader(t *testing.T) {
	pool := testfx.NewPool(t)
	first := startRelay(t, pool, events.NewHub())
	otherHub := events.NewHub()
	second := startRelay(t, pool, otherHub)
	if !first.Leading() || second.Leading() {
		t.Fatalf("leading: first %v, second %v; want exactly the first", first.Leading(), second.Leading())
	}
	sub, _ := otherHub.Subscribe([]string{"school"})
	defer otherHub.Unsubscribe(sub)
	appendEvent(t, pool, "school", uuidN(1), at)
	if err := second.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := first.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The first relay may have stamped it already on its notification; the second never does.
	select {
	case b := <-sub.Events():
		t.Fatalf("the second relay published %+v", b)
	default:
	}
}

// The relay's connection is cut (the database restarted, a network failure): it reconnects after
// its backoff, leads again, and what was committed meanwhile reaches the subscribers.
func TestRelay_reconnectsAfterItsConnectionIsCut(t *testing.T) {
	pool := testfx.NewPool(t)
	hub := events.NewHub()
	r := startRelay(t, pool, hub)
	sub, _ := hub.Subscribe([]string{"school"})
	defer hub.Unsubscribe(sub)

	var killed int
	if err := pool.QueryRow(context.Background(), `
		SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity
		WHERE datname = current_database() AND application_name = 'schulkern-relay'`).Scan(&killed); err != nil || killed != 1 {
		t.Fatalf("terminated %d relay connections (%v), want 1", killed, err)
	}
	testfx.Eventually(t, "the relay noticed the cut", func() bool { return !r.Leading() })
	appendEvent(t, pool, "school", uuidN(7), at)

	testfx.Eventually(t, "the relay leads again", r.Leading)
	if err := r.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-sub.Events():
		if len(b) != 1 || b[0].EntityID != uuidN(7) || b[0].Seq != 1 {
			t.Fatalf("after the reconnect: %+v", b)
		}
	default:
		t.Fatal("the event committed while the relay was away was not published")
	}
}
