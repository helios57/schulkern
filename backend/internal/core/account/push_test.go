package account_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"io"
	"log/slog"
	"testing"
	"uuid"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/push"
	"github.com/helios57/schulkern/backend/internal/crypto"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// GetPush and SetPush (slice 8A.5; UJ-04.S11): each device of a person has a switch of its own.
func TestPush(t *testing.T) {
	f := setup(t)
	phone, _ := f.signIn(t, seed.Mirjam)
	desktop, _ := f.signIn(t, seed.Mirjam)
	pair, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sub := &accountv1.PushSubscription{Endpoint: "https://fcm.googleapis.com/fcm/send/abc", P256Dh: pair.PublicKey().Bytes(), Auth: make([]byte, 16)}

	if got, err := f.svc.GetPush(phone, &accountv1.GetPushRequest{}); err != nil || len(got.PublicKey) != 0 {
		t.Errorf("a school without push: %v %v", got, err)
	}
	if got, err := f.svc.RenewPush(phone, &accountv1.RenewPushRequest{Endpoint: sub.Endpoint, Subscription: sub}); err != nil || got.Push.On {
		t.Errorf("a school without push: %v %v", got, err)
	}
	if _, err := f.svc.SetPush(phone, &accountv1.SetPushRequest{Subscription: sub}); code(err) != codes.FailedPrecondition {
		t.Errorf("a school without push: %v", err)
	}
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	options := push.Options{Pool: f.pool, Clock: f.clock, Log: log, Keys: keys, Notices: notify.NewReader(notify.NewRegistry()), BaseURL: "https://schule.example.ch"}
	f.svc.WithPush(push.New(options))
	on, err := f.svc.SetPush(phone, &accountv1.SetPushRequest{Subscription: sub})
	if err != nil || !on.Push.On || len(on.Push.PublicKey) != 65 {
		t.Fatalf("switching it on: %v %v", on, err)
	}
	if got, err := f.svc.GetPush(phone, &accountv1.GetPushRequest{Endpoint: sub.Endpoint}); err != nil || !got.On {
		t.Errorf("read again: %v %v", got, err)
	}
	if got, err := f.svc.GetPush(desktop, &accountv1.GetPushRequest{}); err != nil || got.On {
		t.Errorf("her other device: %v %v", got, err)
	}
	// Her sessions run out, and signing in elsewhere sweeps the dead ones: the phone keeps its pushes until she comes back to it.
	if _, err := f.pool.Exec(context.Background(), `UPDATE auth_sessions SET refresh_expires_at = $1`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	phone, _ = f.signIn(t, seed.Mirjam)
	desktop, _ = f.signIn(t, seed.Mirjam)
	var left int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM auth_sessions a JOIN users u USING (user_id) WHERE u.email = $1`, seed.Mirjam.Email).Scan(&left); err != nil || left != 3 {
		t.Errorf("%d sessions, want the two new ones and the one with the pushes (%v)", left, err)
	}
	if got, err := f.svc.GetPush(phone, &accountv1.GetPushRequest{Endpoint: sub.Endpoint}); err != nil || !got.On {
		t.Errorf("in a new session: %v %v", got, err)
	}
	// The phone may be lost: it stands in her list of devices, marked, and can be stopped there.
	list, err := f.svc.ListSessions(desktop, &accountv1.ListSessionsRequest{})
	lost := ""
	for _, x := range list.GetSessions() {
		if x.PushOnly {
			lost += x.Id
		}
	}
	if err != nil || len(list.Sessions) != 3 || len(lost) != 36 {
		t.Fatalf("her devices: %v %v", list, err)
	}
	keep := sub.Endpoint
	if _, err := f.svc.EndSession(desktop, &accountv1.EndSessionRequest{IdempotencyKey: uuid.New().String(), SessionId: lost}); err != nil {
		t.Fatal(err)
	}
	if got, err := f.svc.GetPush(phone, &accountv1.GetPushRequest{Endpoint: keep}); err != nil || got.On {
		t.Errorf("a phone that was stopped: %v %v", got, err)
	}
	if on, err := f.svc.SetPush(phone, &accountv1.SetPushRequest{Subscription: sub}); err != nil || !on.Push.On {
		t.Errorf("on again: %v %v", on, err)
	}
	known := sub.Endpoint
	moved := &accountv1.PushSubscription{Endpoint: known + "/2", P256Dh: sub.P256Dh, Auth: sub.Auth}
	if got, err := f.svc.RenewPush(phone, &accountv1.RenewPushRequest{Endpoint: known, Subscription: moved}); err != nil || !got.Push.On {
		t.Errorf("at the next start: %v %v", got, err)
	}
	if got, err := f.svc.RenewPush(phone, &accountv1.RenewPushRequest{Endpoint: known, Subscription: sub}); err != nil || got.Push.On || len(got.Push.PublicKey) != 65 {
		t.Errorf("an address the server does not know any more: %v %v", got, err)
	}
	sub.Endpoint = "https://127.0.0.1/abc"
	if _, err := f.svc.RenewPush(phone, &accountv1.RenewPushRequest{Endpoint: known, Subscription: sub}); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "subscription" {
		t.Errorf("another address at the start: %v", err)
	}
	if _, err := f.svc.SetPush(desktop, &accountv1.SetPushRequest{Subscription: sub}); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "subscription" {
		t.Errorf("an address that is no push service: %v", err)
	}
	if off, err := f.svc.SetPush(phone, &accountv1.SetPushRequest{}); err != nil || off.Push.On {
		t.Errorf("switching it off: %v %v", off, err)
	}
	options.Off = true
	if _, err := account.NewService(f.pool, f.clock, log).WithPush(push.New(options)).SetPush(phone, &accountv1.SetPushRequest{Subscription: sub}); code(err) != codes.FailedPrecondition {
		t.Errorf("on the demo: %v", err)
	}
	for what, ctx := range map[string]context.Context{"without a session": context.Background()} {
		_, err1 := f.svc.GetPush(ctx, &accountv1.GetPushRequest{})
		_, err2 := f.svc.SetPush(ctx, &accountv1.SetPushRequest{})
		_, err3 := f.svc.RenewPush(ctx, &accountv1.RenewPushRequest{})
		if code(err1) != codes.Unauthenticated || code(err2) != codes.Unauthenticated || code(err3) != codes.Unauthenticated {
			t.Errorf("%s: %v %v %v", what, err1, err2, err3)
		}
	}
	f.pool.Close()
	_, err1 := f.svc.GetPush(phone, &accountv1.GetPushRequest{})
	_, err2 := f.svc.SetPush(phone, &accountv1.SetPushRequest{})
	if code(err1) != codes.Internal || code(err2) != codes.Internal {
		t.Errorf("without a database: %v %v", err1, err2)
	}
}
