package account_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/passkeytest"
)

// UJ-11.S18 (Go): the account page lists the caller's passkeys and removes only her own; an older session, a
// staff member's stale or only factor, a demo session and a broken database each have their answer.
func TestRemovePasskey_ownOnly(t *testing.T) {
	f := setup(t)
	add := func(id auth.Identity) string {
		t.Helper()
		d := passkeytest.New(t, "https://schule.example.ch", "schule.example.ch")
		c, err := f.auth.BeginPasskey(context.Background(), id, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.auth.FinishPasskey(context.Background(), id, c.Token, "Gerät", d.Create(c.Options)); err != nil {
			t.Fatal(err)
		}
		if _, err := f.runner.RunDue(context.Background()); err != nil {
			t.Fatal(err)
		}
		list, err := f.auth.Passkeys(context.Background(), id.UserID)
		if err != nil || len(list) != 1 {
			t.Fatalf("%v %v", list, err)
		}
		return list[0].ID
	}
	mine, mirjam := f.signIn(t, seed.Mirjam)
	staff, lukas := f.signIn(t, seed.Lukas)
	own, his := add(mirjam), add(lukas)

	res, err := f.svc.GetSignInMethods(mine, &accountv1.GetSignInMethodsRequest{})
	if err != nil || len(res.GetPasskeys()) != 1 || res.GetPasskeys()[0].GetId() != own || res.GetPasskeys()[0].GetLabel() != "Gerät" ||
		!res.GetPasskeys()[0].GetCreatedAt().AsTime().Equal(f.clock.Now()) {
		t.Fatalf("her methods: %v, %v", res, err)
	}
	expect := func(name string, ctx context.Context, key, id string, code codes.Code, message string) {
		t.Helper()
		_, err := f.svc.RemovePasskey(ctx, &accountv1.RemovePasskeyRequest{IdempotencyKey: key, PasskeyId: id})
		if got := status.Convert(err); got.Code() != code || (message != "" && got.Message() != message) {
			t.Errorf("%s: %v, want %s %s", name, err, code, message)
		}
	}
	expect("another person's", mine, keyA, his, codes.NotFound, "not found")
	expect("not an ID", mine, keyA, "iPhone", codes.NotFound, "not found")
	expect("no key", mine, "", own, codes.InvalidArgument, "idempotency_key")
	expect("without a session", context.Background(), keyA, own, codes.Unauthenticated, "")
	expect("his only factor", staff, keyA, his, codes.FailedPrecondition, "last_factor")
	f.clock.Advance(11 * time.Minute)
	expect("an older session", mine, keyA, own, codes.FailedPrecondition, "SIGN_IN_AGAIN")
	expect("a stale factor", staff, keyA, his, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	fresh, _ := f.signIn(t, seed.Mirjam)
	expect("her own", fresh, keyA, own, codes.OK, "")
	expect("the same key for another command", staff, keyA, his, codes.InvalidArgument, "idempotency_key")
	expect("from the session it ended", mine, keyB, own, codes.Unauthenticated, "")
	if _, err := f.pool.Exec(context.Background(), `UPDATE auth_sessions SET method = 'DEMO'`); err != nil {
		t.Fatal(err)
	}
	expect("a demo session", fresh, keyB, own, codes.FailedPrecondition, "demo")
	f.pool.Close()
	expect("a broken database", fresh, keyB, own, codes.Internal, "internal")
}
