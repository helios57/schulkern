package account_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

const (
	keyA = "0194a000-0000-7000-8000-00000000000a"
	keyB = "0194a000-0000-7000-8000-00000000000b"
)

// UJ-11.S1, S9 (Go): the caller lists and ends only her own sessions; the other person's session is
// NOT_FOUND; a bad key or session ID is refused; without a session nothing works.
func TestSessionRPCs_ownSessionsOnly(t *testing.T) {
	f := setup(t)
	f.svc.WithSessions(f.auth)
	first, _ := f.signIn(t, seed.Mirjam)
	second, other := f.signIn(t, seed.Mirjam)
	_, lukas := f.signIn(t, seed.Lukas)

	list, err := f.svc.ListSessions(second, &accountv1.ListSessionsRequest{})
	if err != nil || len(list.GetSessions()) != 2 || !list.GetSessions()[0].GetCurrent() || list.GetSecondFactor() {
		t.Fatalf("list: %v, %v", list, err)
	}
	for name, req := range map[string]*accountv1.EndSessionRequest{
		"another person's":   {IdempotencyKey: keyA, SessionId: lukas.SessionID},
		"not an ID":          {IdempotencyKey: keyA, SessionId: "iPad"},
		"no idempotency key": {SessionId: other.SessionID},
	} {
		want := codes.NotFound
		if name == "no idempotency key" {
			want = codes.InvalidArgument
		}
		if _, err := f.svc.EndSession(first, req); status.Code(err) != want {
			t.Errorf("%s: %v, want %s", name, err, want)
		}
	}
	if _, err := f.svc.EndSession(first, &accountv1.EndSessionRequest{IdempotencyKey: keyA, SessionId: other.SessionID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.EndSession(first, &accountv1.EndSessionRequest{IdempotencyKey: keyA, SessionId: lukas.SessionID}); status.Code(err) != codes.OK {
		t.Fatalf("the same key again returns the first answer: %v", err)
	}
	if _, err := f.svc.EndAllSessions(first, &accountv1.EndAllSessionsRequest{IdempotencyKey: keyA}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("a key of another command: %v", err)
	}
	if _, err := f.svc.EndAllSessions(first, &accountv1.EndAllSessionsRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("no key: %v", err)
	}
	if _, err := f.svc.EndAllSessions(first, &accountv1.EndAllSessionsRequest{IdempotencyKey: keyB}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.EndAllSessions(first, &accountv1.EndAllSessionsRequest{IdempotencyKey: "0194a000-0000-7000-8000-00000000000c"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("after signing out everywhere: %v", err)
	}
	for name, call := range map[string]func(context.Context) error{
		"list": func(ctx context.Context) error {
			_, err := f.svc.ListSessions(ctx, &accountv1.ListSessionsRequest{})
			return err
		},
		"end": func(ctx context.Context) error {
			_, err := f.svc.EndSession(ctx, &accountv1.EndSessionRequest{})
			return err
		},
		"all": func(ctx context.Context) error {
			_, err := f.svc.EndAllSessions(ctx, &accountv1.EndAllSessionsRequest{})
			return err
		},
	} {
		if err := call(context.Background()); status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", name, err)
		}
	}
	// A broken database answers INTERNAL and names nothing.
	f.pool.Close()
	broken := session.WithPrincipal(context.Background(), session.Principal{UserID: other.UserID, SessionID: other.SessionID})
	if _, err := f.svc.ListSessions(broken, &accountv1.ListSessionsRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("list on a closed pool: %v", err)
	}
	if _, err := f.svc.EndSession(broken, &accountv1.EndSessionRequest{IdempotencyKey: keyA, SessionId: other.SessionID}); status.Code(err) != codes.Internal {
		t.Fatalf("end on a closed pool: %v", err)
	}
	if _, err := f.svc.EndAllSessions(broken, &accountv1.EndAllSessionsRequest{IdempotencyKey: keyA}); status.Code(err) != codes.Internal {
		t.Fatalf("end all on a closed pool: %v", err)
	}
}

// UJ-11.S12 (Go): with a second factor older than 10 minutes, EndAllSessions answers
// FAILED_PRECONDITION "STEP_UP_REQUIRED" and changes nothing.
func TestEndAllSessions_stepUpRequired(t *testing.T) {
	f := setup(t)
	f.svc.WithSessions(f.auth)
	ctx, karin := f.signIn(t, seed.Karin)
	// Her account has a confirmed second factor, passed when the session opened.
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`,
		karin.UserID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`,
		karin.SessionID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(25 * time.Minute)
	_, err := f.svc.EndAllSessions(ctx, &accountv1.EndAllSessionsRequest{IdempotencyKey: keyA})
	if status.Code(err) != codes.FailedPrecondition || status.Convert(err).Message() != auth.StepUpRequired {
		t.Fatalf("a stale second factor: %v", err)
	}
	list, err := f.svc.ListSessions(ctx, &accountv1.ListSessionsRequest{})
	if err != nil || len(list.GetSessions()) != 1 || !list.GetSecondFactor() {
		t.Fatalf("after the refusal: %v, %v", list, err)
	}
}
