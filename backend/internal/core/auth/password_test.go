package auth_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/passwords"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The password of slice 1C.1 (UJ-11.S14, E3, E11), on a clone: set from a session, signed in with,
// locked out per address on the injected clock.

const (
	mirjamChoice = "Sonnenblume-2027"
	andreaChoice = "Rosenweg-14-Fribourg"
)

// session signs a person in with the link and returns the session's identity.
func (f *fixture) session(t *testing.T, p seed.Person) auth.Identity {
	t.Helper()
	id, _, err := f.svc.ConfirmLink(context.Background(), f.link(t, p))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// setPassword sets a person's password from a fresh session and runs the notice job.
func (f *fixture) setPassword(t *testing.T, p seed.Person, password string) {
	t.Helper()
	if err := f.svc.SetPassword(context.Background(), f.session(t, p), password); err != nil {
		t.Fatalf("SetPassword(%s): %v", p.Email, err)
	}
	if _, err := f.runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// For UJ-11.S14 (Go part): the hash is Argon2id on the policy, the email names the method and never
// the password, and a staff member still needs her second factor afterwards.
func TestPassword_setThenSignInLikeAfterALink(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.setPassword(t, seed.Mirjam, mirjamChoice)

	var hash string
	var setAt time.Time
	if err := f.pool.QueryRow(ctx, `
		SELECT p.hash, p.set_at FROM auth_passwords p JOIN users u USING (user_id) WHERE u.email = $1`, seed.Mirjam.Email).Scan(&hash, &setAt); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") || strings.Contains(hash, mirjamChoice) || !setAt.Equal(testfx.FixtureStart()) {
		t.Fatalf("stored %q at %s", hash, setAt)
	}
	mails := f.box.To(t, seed.Mirjam.Email)
	notice := mails[0]
	if notice.Subject != "Neue Anmeldemethode: Passwort" || !strings.Contains(notice.Text, "ist jetzt ein Passwort festgelegt") ||
		!strings.Contains(notice.Text, baseURL+"/login") || strings.Contains(notice.Text, mirjamChoice) {
		t.Fatalf("the notice: %q\n%s", notice.Subject, notice.Text)
	}
	if at, ok, err := auth.PasswordSetAt(ctx, f.pool, f.session(t, seed.Mirjam).UserID); !ok || err != nil || !at.Equal(setAt) {
		t.Fatalf("PasswordSetAt = %s %v %v", at, ok, err)
	}

	// Any spelling of her address works; the session is a full one of method PASSWORD.
	id, tokens, err := f.svc.SignInWithPassword(ctx, " Mirjam@Example.CH ", mirjamChoice)
	if err != nil || id.State != auth.StateFull || id.Email != seed.Mirjam.Email || tokens.Session == "" {
		t.Fatalf("sign-in: %+v %v", id, err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE session_id = $1::uuid AND method = 'PASSWORD'`, id.SessionID); n != 1 {
		t.Fatalf("%d PASSWORD sessions", n)
	}
	if got, err := f.svc.Authenticate(ctx, tokens.Session); err != nil || got.UserID != id.UserID {
		t.Fatalf("Authenticate: %+v %v", got, err)
	}

	// A staff member: the password is the first factor only.
	staff := f.session(t, seed.Andrea)
	if staff.State != auth.StateSetupRequired {
		t.Fatalf("Andrea's first session: %s", staff.State)
	}
	if err := f.svc.SetPassword(ctx, staff, andreaChoice); err != nil {
		t.Fatal(err)
	}
	if id, _, err := f.svc.SignInWithPassword(ctx, seed.Andrea.Email, andreaChoice); err != nil || id.State != auth.StateSetupRequired {
		t.Fatalf("staff sign-in: %s %v", id.State, err)
	}
}

// For UJ-11.E11 (Go part): fewer than 12 characters (counted as characters, not bytes) or more than
// 256 save nothing; a session that still owes its second factor, or a demo session, cannot set one.
func TestPassword_refusedWithoutSaving(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id := f.session(t, seed.Mirjam)
	for password, want := range map[string]error{
		"Elf-Zeichen":            auth.ErrPasswordTooShort, // 11
		"äöüäöüäöüäö":            auth.ErrPasswordTooShort, // 11 characters, 22 bytes
		strings.Repeat("x", 257): auth.ErrPasswordTooLong,
	} {
		if err := f.svc.SetPassword(ctx, id, password); !errors.Is(err, want) {
			t.Errorf("SetPassword(%d characters) = %v, want %v", len([]rune(password)), err, want)
		}
	}
	if err := f.svc.SetPassword(ctx, id, "äöüäöüäöüäöü"); err != nil {
		t.Fatalf("12 characters: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_passwords`); n != 1 {
		t.Fatalf("%d passwords stored", n)
	}
	if n := f.count(t, `SELECT count(*) FROM background_jobs WHERE kind = $1`, auth.JobPasswordNotice); n != 1 {
		t.Fatalf("%d notices queued for one saved password", n)
	}

	waiting := id
	waiting.State = auth.StateRequired
	if err := f.svc.SetPassword(ctx, waiting, andreaChoice); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("a session owing its second factor: %v", err)
	}
	gone := id
	gone.SessionID = "00000000-0000-0000-0000-000000000000"
	if err := f.svc.SetPassword(ctx, gone, andreaChoice); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("an ended session: %v", err)
	}

	demo, _, err := f.demo().DemoSignIn(ctx, seed.Lukas.Email)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetPassword(ctx, demo, andreaChoice); !errors.Is(err, auth.ErrDemoSession) {
		t.Fatalf("a demo session: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_passwords`); n != 1 {
		t.Fatalf("%d passwords stored after the refusals", n)
	}
}

// For UJ-11.E3 (Go part): the lockout is per typed address and progressive on the injected clock;
// an address without an account fails and locks the same way, with one Argon2id computation per
// attempt, and a locked address costs none.
func TestPassword_lockoutPerAddressOnTheClock(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.setPassword(t, seed.Andrea, andreaChoice)
	f.setPassword(t, seed.Mirjam, mirjamChoice)

	fail := func(address string, n int) {
		t.Helper()
		for i := range n {
			before := passwords.Stats().Total
			if _, _, err := f.svc.SignInWithPassword(ctx, address, "falsches-Passwort"); i < n-1 && !errors.Is(err, auth.ErrPasswordInvalid) {
				t.Fatalf("%s attempt %d: %v", address, i+1, err)
			}
			if passwords.Stats().Total != before+1 {
				t.Fatalf("%s attempt %d ran %d Argon2id computations, want 1", address, i+1, passwords.Stats().Total-before)
			}
		}
	}
	locked := func(address, password string, until time.Time) {
		t.Helper()
		before := passwords.Stats().Total
		_, _, err := f.svc.SignInWithPassword(ctx, address, password)
		var l *auth.LockedError
		if !errors.As(err, &l) || !l.Until.Equal(until) {
			t.Fatalf("%s: %v, want locked until %s", address, err, until)
		}
		if passwords.Stats().Total != before {
			t.Fatalf("a locked address ran Argon2id")
		}
	}

	start := testfx.FixtureStart()
	fail(seed.Andrea.Email, 5)
	locked(seed.Andrea.Email, andreaChoice, start.Add(time.Minute))
	// Mirjam's account, and an address without one, are untouched.
	if _, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, mirjamChoice); err != nil {
		t.Fatalf("another account during Andrea's lockout: %v", err)
	}
	const nobody = "niemand@example.ch"
	fail(nobody, 5)
	locked(nobody, "irgendwas-Langes", start.Add(time.Minute))

	// After the minute, five more failures lock for 5 minutes, five more for 15.
	f.clock.Advance(time.Minute)
	fail(seed.Andrea.Email, 5)
	locked(seed.Andrea.Email, andreaChoice, f.clock.Now().Add(5*time.Minute))
	f.clock.Advance(5 * time.Minute)
	fail(seed.Andrea.Email, 5)
	locked(seed.Andrea.Email, andreaChoice, f.clock.Now().Add(15*time.Minute))

	// Run out: the right password works and clears the count.
	f.clock.Advance(15 * time.Minute)
	if _, _, err := f.svc.SignInWithPassword(ctx, seed.Andrea.Email, andreaChoice); err != nil {
		t.Fatalf("after the lockout: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_password_attempts WHERE email = $1`, seed.Andrea.Email); n != 0 {
		t.Fatalf("%d attempt rows after a successful sign-in", n)
	}
	// A failure a day after the last one starts counting anew; quiet addresses are cleared.
	f.clock.Advance(25 * time.Hour)
	fail(seed.Mirjam.Email, 1)
	if n := f.count(t, `SELECT count(*) FROM auth_password_attempts WHERE email = $1`, nobody); n != 0 {
		t.Fatalf("the quiet address was not cleared")
	}
	fail(seed.Mirjam.Email, 3)
	if _, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, mirjamChoice); err != nil {
		t.Fatalf("4 failures do not lock: %v", err)
	}
	// A new password ends the lockout.
	fail(seed.Mirjam.Email, 5)
	f.setPassword(t, seed.Mirjam, "Neues-Passwort-2027")
	if _, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, "Neues-Passwort-2027"); err != nil {
		t.Fatalf("after a new password: %v", err)
	}
	if _, _, err := f.svc.SignInWithPassword(ctx, "kein text", mirjamChoice); !errors.Is(err, auth.ErrInvalidEmail) {
		t.Fatalf("no address: %v", err)
	}
}

// The lockout schedule beyond 15 failures: an hour, then a day; a day later it is forgotten.
func TestPassword_lockoutReachesADay(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	// After a day without a failure, the count starts anew.
	want := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 24 * time.Hour, time.Minute}
	for _, d := range want {
		for range 5 {
			_, _, _ = f.svc.SignInWithPassword(ctx, "probe@example.ch", "falsches-Passwort")
		}
		_, _, err := f.svc.SignInWithPassword(ctx, "probe@example.ch", "falsches-Passwort")
		var l *auth.LockedError
		if !errors.As(err, &l) || l.Until.Sub(f.clock.Now()) != d {
			t.Fatalf("lock %v, want %s", err, d)
		}
		f.clock.Advance(d)
	}
}

// Every way to be wrong answers the same, and each costs one Argon2id computation: an unknown
// address, an invited account, an account without a password, a wrong password.
func TestPassword_unknownAndWrongAnswerAlike(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.setPassword(t, seed.Mirjam, mirjamChoice)
	for _, address := range []string{"fremd@example.ch", seed.Nora.Email, seed.Lukas.Email, seed.Mirjam.Email} {
		before := passwords.Stats().Total
		if _, _, err := f.svc.SignInWithPassword(ctx, address, "nicht-das-Passwort"); !errors.Is(err, auth.ErrPasswordInvalid) {
			t.Errorf("%s: %v", address, err)
		}
		if got := passwords.Stats().Total - before; got != 1 {
			t.Errorf("%s: %d Argon2id computations, want 1", address, got)
		}
	}
	// A password longer than allowed is checked against the dummy hash, never against hers.
	if _, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, strings.Repeat("a", 300)); !errors.Is(err, auth.ErrPasswordInvalid) {
		t.Fatalf("an overlong password: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE method = 'PASSWORD'`); n != 0 {
		t.Fatalf("%d sessions from wrong passwords", n)
	}
	// A locked account cannot sign in with its right password.
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE email = $1`, seed.Mirjam.Email); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, mirjamChoice); !errors.Is(err, auth.ErrPasswordInvalid) {
		t.Fatalf("a locked account: %v", err)
	}
}

// MigrateOnLogin: a password stored under other parameters is on the policy after the next sign-in.
func TestPassword_movesOntoThePolicyAtSignIn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.setPassword(t, seed.Mirjam, mirjamChoice)
	old, err := passwords.Hash(ctx, mirjamChoice, passwords.Params{Memory: 32 * 1024, Iterations: 3, Parallelism: 1, SaltLength: 16, KeyLength: 32})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE auth_passwords SET hash = $1`, old); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, mirjamChoice); err != nil {
		t.Fatal(err)
	}
	var hash string
	if err := f.pool.QueryRow(ctx, `SELECT hash FROM auth_passwords`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash == old || !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("still %s", hash)
	}
	if _, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, mirjamChoice); err != nil {
		t.Fatalf("after the migration: %v", err)
	}
}

// The semaphore (AGENTS.md §3) under 20 sign-ins at once: never more than 4 Argon2id computations
// run together, every right one opens a session, every wrong one is refused.
func TestPassword_twentyConcurrentSignInsShareFourSlots(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.setPassword(t, seed.Mirjam, mirjamChoice)
	passwords.ResetPeak()
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 20)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			// The right ones are Mirjam's; the wrong ones go to an address without an account, which
			// may lock out on the way without touching her.
			address, password := seed.Mirjam.Email, mirjamChoice
			if i%2 == 1 {
				address, password = "fremd@example.ch", "falsch-"+mirjamChoice
			}
			_, _, errs[i] = f.svc.SignInWithPassword(ctx, address, password)
		}()
	}
	close(start)
	wg.Wait()
	var locked *auth.LockedError
	for i, err := range errs {
		switch {
		case i%2 == 0 && err != nil:
			t.Errorf("sign-in %d with the right password: %v", i, err)
		case i%2 == 1 && !errors.Is(err, auth.ErrPasswordInvalid) && !errors.As(err, &locked):
			t.Errorf("sign-in %d with a wrong password: %v", i, err)
		}
	}
	if u := passwords.Stats(); u.Peak < 2 || u.Peak > passwords.Slots || u.Busy != 0 {
		t.Fatalf("semaphore usage %+v: want a peak of 2..%d and none busy", u, passwords.Slots)
	}
}

func TestPasswordNoticeJob_payloads(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam := f.session(t, seed.Mirjam)
	enqueue := func(payload []byte) {
		t.Helper()
		if err := jobs.Enqueue(ctx, f.pool, f.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: auth.JobPasswordNotice, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	user := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), mirjam.UserID)
	later := protowire.AppendVarint(protowire.AppendTag(nil, 7, protowire.VarintType), 42)
	enqueue(append(append(bytes.Clone(later), user...), later...))
	// Unreadable payloads end without a retry; an account that is gone gets nothing.
	enqueue([]byte{0x80})
	enqueue(user[:len(user)-3])
	enqueue(protowire.AppendTag(nil, 7, protowire.Fixed64Type))
	enqueue(later)
	enqueue(protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), "00000000-0000-0000-0000-000000000000"))
	before := len(f.box.To(t, seed.Mirjam.Email))
	if ran, err := f.runner.RunDue(ctx); err != nil || ran != 6 {
		t.Fatalf("ran %d jobs, %v", ran, err)
	}
	if got := f.count(t, `SELECT count(*) FROM background_jobs WHERE status = 'DONE' AND kind = $1`, auth.JobPasswordNotice); got != 6 {
		t.Fatalf("%d of 6 notice jobs are done", got)
	}
	if got := len(f.box.To(t, seed.Mirjam.Email)) - before; got != 1 {
		t.Fatalf("%d notices, want the one of the readable job", got)
	}
	if _, ok, err := auth.PasswordSetAt(ctx, f.pool, mirjam.UserID); ok || err != nil {
		t.Fatalf("PasswordSetAt without a password: %v %v", ok, err)
	}
	if (&auth.LockedError{}).Error() == "" {
		t.Fatal("LockedError has no text")
	}
}
