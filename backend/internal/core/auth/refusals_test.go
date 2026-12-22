package auth_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/auth/passwords"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

// Eight browsers send the same recovery code at once: one of them is in, the code is used up, and the others still owe their factor. On a slow
// machine a browser may be told that the server is busy (passwords.ErrBusy): that lets nobody in either.
func TestSecondFactor_oneRecoveryCodeInManyBrowsersAtOnce(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas := f.fullStaff(t, seed.Lukas)
	ids, tokens := make([]auth.Identity, 8), make([]auth.Tokens, 8)
	for i := range ids {
		if i%3 == 0 {
			f.clock.Advance(time.Hour) // the limit of links an hour
		}
		ids[i], tokens[i] = f.identity(t, seed.Lukas)
	}
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() { errs[i] = f.svc.UseRecoveryCode(ctx, id, lukas.codes[0]) })
	}
	wg.Wait()
	in := 0
	for i, err := range errs {
		state := f.again(t, f.refreshed(t, tokens[i])).State
		switch {
		case err == nil && state == auth.StateFull:
			in++
		case !errors.Is(err, auth.ErrCodeInvalid) && !errors.Is(err, passwords.ErrBusy) || state != auth.StateRequired:
			t.Errorf("browser %d: %v, %s", i, err, state)
		}
	}
	if used := f.count(t, `SELECT count(*) FROM auth_recovery_codes WHERE used_at IS NOT NULL`); in != 1 || used != 1 {
		t.Errorf("%d browsers are in with %d used codes, want one with one", in, used)
	}
}

// A guardian confirms the new authenticator app in two tabs at once: one tab shows the recovery codes, and these are the ones that work.
func TestSecondFactor_activatedInTwoTabsAtOnce(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, _ := f.identity(t, seed.Mirjam)
	setup, err := f.svc.BeginTOTP(ctx, mirjam, "")
	if err != nil {
		t.Fatal(err)
	}
	code := f.code(t, setup.Secret)
	shown, errs := make([][]string, 4), make([]error, 4)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { shown[i], errs[i] = f.svc.ActivateTOTP(ctx, mirjam, code, "") })
	}
	wg.Wait()
	var codes []string
	for i, err := range errs {
		switch {
		case err == nil && codes == nil:
			codes = shown[i]
		case err == nil || shown[i] != nil:
			t.Errorf("tab %d shows codes too", i)
		case !errors.Is(err, auth.ErrCodeInvalid) && !errors.Is(err, auth.ErrWrongState) && !errors.Is(err, passwords.ErrBusy):
			t.Errorf("tab %d: %v", i, err)
		}
	}
	if len(codes) != auth.RecoveryCodes {
		t.Fatalf("no tab shows the codes: %v", errs)
	}
	f.runJobs(t) // the notice about the new method leaves
	next, _ := f.identity(t, seed.Mirjam)
	if err := f.svc.UseRecoveryCode(ctx, next, codes[9]); err != nil {
		t.Errorf("a code she wrote down: %v", err)
	}
}

// Whoever has only the sign-in link of a staff member cannot set up a factor of his own: neither while the account has one, nor with a
// session that was opened before she set hers up.
func TestSecondFactor_noOwnAppForWhoeverHasTheLinkOnly(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	early, _ := f.identity(t, seed.Lukas)
	lukas := f.fullStaff(t, seed.Lukas)
	f.clock.Advance(time.Minute)
	late, _ := f.identity(t, seed.Lukas)
	for name, id := range map[string]auth.Identity{"opened before": early, "opened after": late} {
		if _, err := f.svc.BeginTOTP(ctx, id, ""); !errors.Is(err, auth.ErrWrongState) {
			t.Errorf("%s: begins a set-up: %v", name, err)
		}
		if _, err := f.svc.ActivateTOTP(ctx, id, f.code(t, lukas.secret), ""); !errors.Is(err, auth.ErrWrongState) {
			t.Errorf("%s: activates one: %v", name, err)
		}
	}
	if err := f.svc.VerifyTOTP(ctx, late, f.code(t, lukas.secret)); err != nil {
		t.Errorf("his own app does not work any more: %v", err)
	}
}

// A passkey check that cannot hold leaves the session where it was: an answer that is none, a passkey that was removed on another device
// meanwhile, an account that was locked while the device asked for the finger.
func TestPasskey_checksThatFail(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas := f.fullStaff(t, seed.Lukas)
	d := device(t)
	f.addPasskey(t, lukas.id, d, "Laptop")
	pending, tokens := f.identity(t, seed.Lukas)
	begin := func() auth.Ceremony {
		t.Helper()
		c, err := f.svc.BeginPasskeyCheck(ctx, pending)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := begin()
	if err := f.svc.VerifyPasskey(ctx, pending, c.Token, []byte(`{"id":"x"}`)); !errors.Is(err, auth.ErrPasskeyInvalid) {
		t.Errorf("an answer that is none: %v", err)
	}
	if err := f.svc.VerifyPasskey(ctx, pending, c.Token, d.Get(c.Options)); !errors.Is(err, auth.ErrCeremonyOver) {
		t.Errorf("the right answer to a question that was answered: %v", err)
	}
	c = begin()
	status := func(to string) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `UPDATE users SET status = $2 WHERE user_id = $1::uuid`, pending.UserID, to); err != nil {
			t.Fatal(err)
		}
	}
	status("LOCKED")
	if err := f.svc.VerifyPasskey(ctx, pending, c.Token, d.Get(c.Options)); !errors.Is(err, auth.ErrPasskeyInvalid) {
		t.Errorf("of an account that was locked meanwhile: %v", err)
	}
	status("ACTIVE")
	if got := f.again(t, tokens); got.State != auth.StateRequired {
		t.Errorf("after the checks that failed the session is %s", got.State)
	}
	c = begin()
	if err := f.svc.RemovePasskey(ctx, lukas.id.UserID, lukas.id.SessionID, key1, f.only(t, lukas.id.UserID)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.VerifyPasskey(ctx, pending, c.Token, d.Get(c.Options)); !errors.Is(err, auth.ErrCeremonyOver) {
		t.Errorf("a passkey that was removed meanwhile: %v", err)
	}
	if _, err := f.svc.BeginPasskeyCheck(ctx, pending); !errors.Is(err, auth.ErrWrongState) {
		t.Errorf("a check without a passkey: %v", err)
	}
	if f.opens(t, tokens) != "" {
		t.Error("the sign-in that waited for the passkey outlived it")
	}
}

// The password is changed in the moment in which somebody signs in with the old one: it opens nothing.
func TestPassword_changedWhileTheOldOneSignsIn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.setPassword(t, seed.Mirjam, mirjamChoice)
	before := f.sessions(t, seed.Mirjam)
	hash, err := passwords.Hash(ctx, "Uebernahme-2027", passwords.DefaultParams)
	if err != nil {
		t.Fatal(err)
	}
	// The change holds the account and has written the new password, but not committed yet.
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE email = $1 FOR NO KEY UPDATE`, seed.Mirjam.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE auth_passwords SET hash = $1`, hash); err != nil {
		t.Fatal(err)
	}
	var signIn error
	var wg sync.WaitGroup
	wg.Go(func() { _, _, signIn = f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, mirjamChoice) })
	testfx.Eventually(t, "the sign-in waits for the change", func() bool {
		return f.count(t, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) == 1
	})
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if !errors.Is(signIn, auth.ErrPasswordInvalid) || f.sessions(t, seed.Mirjam) != before {
		t.Errorf("the old password: %v, %d sessions, want %d", signIn, f.sessions(t, seed.Mirjam), before)
	}
	if _, _, err := f.svc.SignInWithPassword(ctx, seed.Mirjam.Email, "Uebernahme-2027"); err != nil {
		t.Errorf("the new one: %v", err)
	}
}

// Google is connected from a session that owes a second factor by the time the browser comes back: nothing is connected, or whoever has only
// the link would add a way in.
func TestOAuth_notConnectedOnceTheFactorIsOwed(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	other := o.session(t, seed.Mirjam)
	o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "google-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	a := o.run(t, oidc.Google, &other)
	mine := o.session(t, seed.Mirjam)
	setup, err := o.svc.BeginTOTP(ctx, mine, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.svc.ActivateTOTP(ctx, mine, o.code(t, setup.Secret), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := o.complete(oidc.Google, a); !errors.Is(err, auth.ErrNotInvited) || o.links(t) != 0 {
		t.Errorf("%v, %d connections", err, o.links(t))
	}
}

// The school admin who switches Google off reads it on her own page: she gets no email about it, everybody else who used it does.
func TestProviderOff_tellsTheOthersOnly(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	for _, p := range []seed.Person{seed.Mirjam, seed.Karin} {
		id := o.session(t, p)
		o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "google-" + p.FirstName, Email: p.Email, EmailVerified: oidctest.Verified(true)})
		if _, err := o.complete(oidc.Google, o.run(t, oidc.Google, &id)); err != nil {
			t.Fatal(err)
		}
	}
	o.runJobs(t)
	mirjams, karins := len(o.box.To(t, seed.Mirjam.Email)), len(o.box.To(t, seed.Karin.Email))
	if err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error {
		return auth.ProviderSwitchedOff(ctx, tx, o.userID(t, seed.Karin.Email), oidc.Google, o.clock.Now())
	}); err != nil {
		t.Fatal(err)
	}
	o.runJobs(t)
	if got := len(o.box.To(t, seed.Mirjam.Email)) - mirjams; got != 1 {
		t.Errorf("Mirjam got %d emails, want 1", got)
	}
	if got := len(o.box.To(t, seed.Karin.Email)) - karins; got != 0 {
		t.Errorf("Karin got %d emails about what she did herself", got)
	}
}
