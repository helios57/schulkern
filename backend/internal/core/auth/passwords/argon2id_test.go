package passwords

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestHashVerify_roundTripWithThePolicyParameters(t *testing.T) {
	ctx := context.Background()
	encoded, err := Hash(ctx, "K7QM-4XPA", DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("not on the policy m=19456, t=2, p=1: %s", encoded)
	}
	if ok, err := Verify(ctx, encoded, "K7QM-4XPA"); !ok || err != nil {
		t.Fatalf("Verify(right) = %v, %v", ok, err)
	}
	if ok, err := Verify(ctx, encoded, "K7QM-4XPB"); ok || err != nil {
		t.Fatalf("Verify(wrong) = %v, %v", ok, err)
	}
	other, _ := Hash(ctx, "K7QM-4XPA", DefaultParams)
	if other == encoded {
		t.Fatal("two hashes of the same secret are equal: the salt is not fresh")
	}
	for _, bad := range []string{"", "$argon2i$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA", "$argon2id$v=18$m=19456,t=2,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=0,t=2,p=1$c2FsdA$aGFzaA", "$argon2id$v=19$m=19456,t=2,p=1$!!$aGFzaA", "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$",
		"$argon2id$v=19$m=x$c2FsdA$aGFzaA"} {
		if _, err := Verify(ctx, bad, "x"); !errors.Is(err, errInvalidFormat) {
			t.Errorf("Verify(%q) = %v, want errInvalidFormat", bad, err)
		}
	}
}

// The semaphore (AGENTS.md §3): never more than 4 Argon2id computations at once. With all 4 slots
// taken, a fifth waits and gives up with its context; many at once never exceed 4.
func TestSemaphore_capsConcurrentHashesAtFour(t *testing.T) {
	hold := make(chan struct{})
	var held sync.WaitGroup
	taken := make(chan struct{}, Slots)
	for range Slots {
		held.Add(1)
		go func() {
			defer held.Done()
			_ = withSlot(context.Background(), func() {
				taken <- struct{}{}
				<-hold
			})
		}()
	}
	for range Slots {
		<-taken
	}
	ctx, cancel := context.WithCancel(context.Background())
	waiting := make(chan error, 1)
	go func() {
		_, err := Hash(ctx, "geheim", DefaultParams)
		waiting <- err
	}()
	cancel()
	if err := <-waiting; !errors.Is(err, context.Canceled) {
		t.Fatalf("a fifth hash with all slots taken returned %v, want it to wait until its context ended", err)
	}
	if _, err := Verify(ctx, "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA", "x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("a verify with all slots taken returned %v", err)
	}
	close(hold)
	held.Wait()

	peak.Store(0)
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			encoded, err := Hash(context.Background(), "code-"+string(rune('A'+i)), DefaultParams)
			if err == nil {
				_, err = Verify(context.Background(), encoded, "code")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if p := peak.Load(); p < 1 || p > Slots {
		t.Fatalf("peak of concurrent computations = %d, want 1..%d", p, Slots)
	}
	if busy.Load() != 0 {
		t.Fatalf("%d computations still counted as busy", busy.Load())
	}
}

// The dummy hash costs exactly what a real password costs: it is on the policy.
func TestDummyHash_isOnThePolicy(t *testing.T) {
	needs, err := NeedsMigration(DummyHash, DefaultParams)
	if err != nil || needs {
		t.Fatalf("NeedsMigration(DummyHash) = %v, %v: the unknown-account path would cost other than a known one", needs, err)
	}
	if ok, err := Verify(context.Background(), DummyHash, "irgendein Passwort"); ok || err != nil {
		t.Fatalf("Verify(DummyHash) = %v, %v", ok, err)
	}
}

// MigrateOnLogin moves a hash onto the policy in either direction and leaves one on it alone.
func TestMigrateOnLogin_movesOffOtherParametersInBothDirections(t *testing.T) {
	ctx := context.Background()
	const secret = "Sonnenblume-2027"
	weaker := Params{Memory: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	stronger := Params{Memory: 32 * 1024, Iterations: 3, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	for name, p := range map[string]Params{"weaker": weaker, "stronger": stronger} {
		old, err := Hash(ctx, secret, p)
		if err != nil {
			t.Fatal(err)
		}
		updated, ok, err := MigrateOnLogin(ctx, old, secret, DefaultParams)
		if err != nil || !ok {
			t.Fatalf("%s: MigrateOnLogin = %v, %v", name, ok, err)
		}
		if !strings.HasPrefix(updated, "$argon2id$v=19$m=19456,t=2,p=1$") {
			t.Fatalf("%s: migrated to %s", name, updated)
		}
		if right, err := Verify(ctx, updated, secret); !right || err != nil {
			t.Fatalf("%s: the migrated hash does not verify: %v %v", name, right, err)
		}
	}
	current, _ := Hash(ctx, secret, DefaultParams)
	if _, ok, err := MigrateOnLogin(ctx, current, secret, DefaultParams); ok || err != nil {
		t.Fatalf("a hash on the policy was migrated: %v %v", ok, err)
	}
	if _, ok, err := MigrateOnLogin(ctx, current, secret, weaker); ok || err == nil {
		t.Fatalf("a policy below the minimum was accepted: %v %v", ok, err)
	}
	if _, _, err := MigrateOnLogin(ctx, "kein hash", secret, DefaultParams); !errors.Is(err, errInvalidFormat) {
		t.Fatalf("a broken hash: %v", err)
	}
}

func TestStats_countsComputations(t *testing.T) {
	before := Stats()
	if _, err := Verify(context.Background(), DummyHash, "x"); err != nil {
		t.Fatal(err)
	}
	ResetPeak()
	after := Stats()
	if after.Total != before.Total+1 || after.Busy != 0 || after.Peak != 0 {
		t.Fatalf("stats %+v → %+v", before, after)
	}
}
