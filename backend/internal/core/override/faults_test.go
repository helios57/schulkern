package override_test

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/override"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// breaker is the database going away in the middle of a change: the query with the number at gets a cancelled context.
type breaker struct{ at, n atomic.Int32 }

func (b *breaker) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if b.n.Add(1) != b.at.Load() {
		return ctx
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return ctx
}

func (*breaker) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Whatever query of a change to the open requests fails, nothing of the change stays.
func TestChanges_areWholeOrNothing(t *testing.T) {
	s := newSite(t)
	lukas, lukasCtx := s.user(seed.Lukas)
	andrea, _ := s.user(seed.Andrea)
	karin, _ := s.user(seed.Karin)
	s.owners = []string{lukas}
	config := s.pool.Config().Copy()
	b := &breaker{}
	config.ConnConfig.Tracer = b
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	student, target := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`), uuid.New().String()
	state := func() string {
		return s.id(`SELECT concat_ws('|', (SELECT string_agg(concat_ws(',', payload, status, requested_by, also_requested_by, request_reason, also_reasons, row_version), ';' ORDER BY request_id) FROM override_requests),
			(SELECT count(*) FROM domain_events), (SELECT count(*) FROM notifications))`)
	}
	try := func(what string, call func(tx pgx.Tx) error) {
		t.Helper()
		for at := int32(1); at < 200; at++ {
			before := state()
			b.n.Store(0)
			b.at.Store(at)
			err := pgx.BeginFunc(context.Background(), pool, call)
			if b.n.Load() < at {
				if err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				return
			}
			if err != nil && state() != before {
				t.Fatalf("%s, query %d: something of it stayed", what, at)
			}
		}
		t.Fatalf("%s never succeeds", what)
	}
	ask := func(who, payload, reason string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			_, _, err := s.reg.Ask(context.Background(), tx, s.clock.Now(), override.New{Kind: kindName, Payload: []byte(payload), StudentID: student, TargetID: target, Requester: who, Reason: reason})
			return err
		}
	}
	try("asking", ask(andrea, "a", "weil"))
	try("joining", ask(karin, "a", "auch"))
	try("asking for something else", ask(karin, "b", "doch nicht"))
	try("joining again", ask(karin, "a", "doch"))
	try("closing", func(tx pgx.Tx) error {
		_, err := s.reg.CloseWithout(context.Background(), tx, s.clock.Now(), kindName, target, func(person, _ string) (bool, error) { return person != karin, nil })
		return err
	})
	try("taking back", func(tx pgx.Tx) error {
		_, err := s.reg.Withdraw(context.Background(), tx, s.clock.Now(), kindName, student, target, andrea)
		return err
	})
	b.at.Store(0)
	if err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
		if err := ask(andrea, "a", "")(tx); err != nil {
			return err
		}
		return ask(karin, "b", "")(tx)
	}); err != nil {
		t.Fatal(err)
	}
	// The decision about one of the two, on the service with the same database.
	svc := override.NewService(pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), s.reg, nil)
	id := s.id(`SELECT request_id::text FROM override_requests WHERE requested_by = $1::uuid`, andrea)
	for at := int32(1); at < 200; at++ {
		before := state()
		b.n.Store(0)
		b.at.Store(at)
		_, err := svc.DecideOverrideRequest(lukasCtx, &corev1.DecideOverrideRequestRequest{IdempotencyKey: uuid.New().String(), RequestId: id, Approve: true, Reason: "ja"})
		if err == nil {
			break
		}
		if b.n.Load() < at {
			t.Fatalf("the decision: %v", err)
		}
		if state() != before {
			t.Fatalf("the decision, query %d: something of it stayed", at)
		}
	}
	if n := s.count(`SELECT count(*) FROM override_requests WHERE status = 'PENDING'`); n != 1 {
		t.Errorf("%d requests are open", n)
	}
}
