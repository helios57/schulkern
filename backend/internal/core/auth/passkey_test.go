package auth_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/passkeytest"
)

// device is an authenticator on the installation's own page.
func device(t *testing.T) *passkeytest.Device {
	return passkeytest.New(t, baseURL, "schule.example.ch")
}

// addPasskey adds a passkey of d to the session's account and returns the recovery codes, if any.
func (f *fixture) addPasskey(t *testing.T, id auth.Identity, d *passkeytest.Device, label string) []string {
	t.Helper()
	ctx := context.Background()
	c, err := f.svc.BeginPasskey(ctx, id)
	if err != nil {
		t.Fatalf("BeginPasskey: %v", err)
	}
	codes, err := f.svc.FinishPasskey(ctx, id, c.Token, label, d.Create(c.Options))
	if err != nil {
		t.Fatalf("FinishPasskey: %v", err)
	}
	f.runJobs(t) // the notice leaves
	return codes
}

// passkeySignIn signs in with d.
func (f *fixture) passkeySignIn(t *testing.T, d *passkeytest.Device) (auth.Identity, auth.Tokens, error) {
	t.Helper()
	ctx := context.Background()
	c, err := f.svc.BeginPasskeySignIn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return f.svc.SignInWithPasskey(ctx, c.Token, d.Get(c.Options))
}

// again reads a session's identity anew.
func (f *fixture) again(t *testing.T, tokens auth.Tokens) auth.Identity {
	t.Helper()
	id, err := f.svc.Authenticate(context.Background(), tokens.Session)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *fixture) only(t *testing.T, userID string) string {
	t.Helper()
	list, err := f.svc.Passkeys(context.Background(), userID)
	if err != nil || len(list) != 1 {
		t.Fatalf("passkeys %+v, %v", list, err)
	}
	return list[0].ID
}

// UJ-11.S18 (Go): a guardian's passkey signs her in with a full session; the sign-in link keeps working without
// it; only a hash of the ceremony's token is stored; removing it ends her other sessions and both changes are
// mailed.
func TestPasskey_addSignInRemove(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var closed ended
	f.svc.OnSessionEnd(closed.hook)
	mirjam, tokens := f.identity(t, seed.Mirjam)
	d := device(t)
	c, err := f.svc.BeginPasskey(ctx, mirjam)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"userVerification":"required"`, `"residentKey":"required"`, `"id":"schule.example.ch"`, seed.SchoolName} {
		if !strings.Contains(string(c.Options), want) {
			t.Errorf("the options lack %s:\n%s", want, c.Options)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM auth_passkey_ceremonies WHERE token_hash = $1 AND session_id = $2::uuid AND expires_at = $3`,
		sha(c.Token), mirjam.SessionID, f.clock.Now().Add(5*time.Minute)); n != 1 {
		t.Fatalf("%d ceremonies stored by their hash", n)
	}
	credential := d.Create(c.Options)
	if codes, err := f.svc.FinishPasskey(ctx, mirjam, c.Token, "  iPhone  von Mirjam ", credential); err != nil || codes != nil {
		t.Fatalf("FinishPasskey: %v, %v", codes, err)
	}
	f.runJobs(t)
	list, err := f.svc.Passkeys(ctx, mirjam.UserID)
	if err != nil || len(list) != 1 || list[0].Label != "iPhone von Mirjam" || !list[0].CreatedAt.Equal(f.clock.Now()) {
		t.Fatalf("list %+v, %v", list, err)
	}
	// The ceremony is used up, whatever it is tried with.
	if _, err := f.svc.FinishPasskey(ctx, mirjam, c.Token, "noch einmal", credential); !errors.Is(err, auth.ErrPasskeyRefused) {
		t.Fatalf("the same ceremony again: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_passkey_ceremonies`); n != 0 {
		t.Fatalf("%d ceremonies left", n)
	}

	id, passkeyTokens, err := f.passkeySignIn(t, d)
	if err != nil || id.UserID != mirjam.UserID || id.State != auth.StateFull || !id.HasPasskey || id.HasFactor {
		t.Fatalf("sign-in: %+v, %v", id, err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE session_id = $1::uuid AND method = 'PASSKEY' AND second_factor_at = $2`, id.SessionID, f.clock.Now()); n != 1 {
		t.Fatal("the session is not of method PASSKEY with its factor passed")
	}
	if n := f.count(t, `SELECT count(*) FROM auth_passkeys WHERE sign_count = 2 AND last_used_at = $1`, f.clock.Now()); n != 1 {
		t.Fatal("the use is not recorded")
	}
	// The other ways in ask for nothing more.
	if link := f.session(t, seed.Mirjam); link.State != auth.StateFull {
		t.Fatalf("her sign-in link: %s", link.State)
	}

	// Later: an older session signs in again first, then the passkey goes, and with it the other sessions.
	f.clock.Advance(11 * time.Minute)
	if err := f.svc.RemovePasskey(ctx, id.UserID, id.SessionID, key1, list[0].ID); !errors.Is(err, auth.ErrSignInAgain) {
		t.Fatalf("from a session of 11 minutes: %v", err)
	}
	check, err := f.svc.BeginPasskeyCheck(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.VerifyPasskey(ctx, id, check.Token, d.Get(check.Options)); err != nil {
		t.Fatalf("confirming with the passkey: %v", err)
	}
	for range 2 { // the same key again changes nothing
		if err := f.svc.RemovePasskey(ctx, id.UserID, id.SessionID, key1, list[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := closed.list(); len(got) != 2 {
		t.Fatalf("closed %v, want her two other sessions", got)
	}
	if _, err := f.svc.Authenticate(ctx, tokens.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("her first session: %v", err)
	}
	if _, _, err := f.svc.Refresh(ctx, passkeyTokens.Refresh); err != nil {
		t.Fatalf("the session that removed it stays: %v", err)
	}
	if _, _, err := f.passkeySignIn(t, d); !errors.Is(err, auth.ErrPasskeyInvalid) {
		t.Fatalf("the removed passkey: %v", err)
	}
	f.runJobs(t)
	mails := f.box.To(t, seed.Mirjam.Email)
	if mails[0].Subject != "Anmeldemethode entfernt: Passkey" || mails[2].Subject != "Neue Anmeldemethode: Passkey" ||
		strings.Contains(mails[2].Text, "iPhone") || !strings.Contains(mails[2].Text, baseURL+"/login") {
		t.Fatalf("mails %q, %q\n%s", mails[0].Subject, mails[2].Subject, mails[2].Text)
	}
}

// UJ-11.E5 (Go) and the port's rules: no user verification, another origin, another domain, an expired or
// foreign ceremony and a broken answer store nothing and tell nobody.
func TestPasskey_refusedRegistrations(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, _ := f.identity(t, seed.Mirjam)
	second, _ := f.identity(t, seed.Mirjam)
	f.runJobs(t)
	before := len(f.box.To(t, seed.Mirjam.Email))
	for name, try := range map[string]func(d *passkeytest.Device) error{
		"without user verification": func(d *passkeytest.Device) error { d.Verified = false; return nil },
		"another origin":            func(d *passkeytest.Device) error { d.Origin = "https://schule.example.com"; return nil },
		"another domain":            func(d *passkeytest.Device) error { d.RPID = "example.ch"; return nil },
		"after five minutes":        func(*passkeytest.Device) error { f.clock.Advance(auth.PasskeyCeremonyTTL); return nil },
	} {
		c, err := f.svc.BeginPasskey(ctx, mirjam)
		if err != nil {
			t.Fatal(err)
		}
		d := device(t)
		_ = try(d)
		if _, err := f.svc.FinishPasskey(ctx, mirjam, c.Token, "Gerät", d.Create(c.Options)); !errors.Is(err, auth.ErrPasskeyRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	c, err := f.svc.BeginPasskey(ctx, mirjam)
	if err != nil {
		t.Fatal(err)
	}
	made := device(t).Create(c.Options)
	// A name that is refused leaves the ceremony for the next try.
	for _, label := range []string{" ", strings.Repeat("x", 61)} {
		if _, err := f.svc.FinishPasskey(ctx, mirjam, c.Token, label, made); !errors.Is(err, auth.ErrPasskeyLabel) {
			t.Errorf("label %q: %v", label, err)
		}
	}
	// It belongs to the session that began it, and to its kind.
	if _, err := f.svc.FinishPasskey(ctx, second, c.Token, "Gerät", made); !errors.Is(err, auth.ErrPasskeyRefused) {
		t.Errorf("another session's ceremony: %v", err)
	}
	if _, _, err := f.svc.SignInWithPasskey(ctx, c.Token, made); !errors.Is(err, auth.ErrPasskeyInvalid) {
		t.Errorf("a registration as a sign-in: %v", err)
	}
	if _, err := f.svc.FinishPasskey(ctx, mirjam, "kurz", "Gerät", made); !errors.Is(err, auth.ErrPasskeyRefused) {
		t.Errorf("no token: %v", err)
	}
	if _, err := f.svc.FinishPasskey(ctx, mirjam, c.Token, "Gerät", []byte(`{"id":"x"}`)); !errors.Is(err, auth.ErrPasskeyRefused) {
		t.Errorf("a broken answer: %v", err)
	}
	f.runJobs(t)
	if n := f.count(t, `SELECT count(*) FROM auth_passkeys`); n != 0 {
		t.Fatalf("%d passkeys stored", n)
	}
	if got := len(f.box.To(t, seed.Mirjam.Email)); got != before {
		t.Fatalf("%d mails about nothing", got-before)
	}
}

// Every sign-in that fails gives the one answer: a wrong origin, no user verification, a copied key, a passkey
// nobody has, a locked account, a ceremony used twice or too late.
func TestPasskey_refusedSignIns(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, _ := f.identity(t, seed.Mirjam)
	d := device(t)
	f.addPasskey(t, mirjam, d, "iPhone")
	refused := func(name string, by *passkeytest.Device) {
		t.Helper()
		sessions := f.count(t, `SELECT count(*) FROM auth_sessions`)
		if _, _, err := f.passkeySignIn(t, by); !errors.Is(err, auth.ErrPasskeyInvalid) || errors.Is(err, auth.ErrCeremonyOver) {
			t.Errorf("%s: %v", name, err)
		}
		if n := f.count(t, `SELECT count(*) FROM auth_sessions`); n != sessions {
			t.Errorf("%s opened a session", name)
		}
	}
	copied := *d
	copied.Origin = "https://schule.example.com"
	refused("another origin", &copied)
	copied = *d
	copied.Verified = false
	refused("without user verification", &copied)
	copied = *d
	copied.Handle = make([]byte, 16)
	refused("another person's handle", &copied)
	copied = *d
	copied.ID = []byte("a passkey nobody has registered")
	refused("an unknown passkey", &copied)

	stale := *d
	if _, _, err := f.passkeySignIn(t, d); err != nil {
		t.Fatalf("the real one: %v", err)
	}
	stale.Counting, stale.Counter = false, 1
	refused("a copy whose counter lags behind", &stale)

	c, err := f.svc.BeginPasskeySignIn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	answer := d.Get(c.Options)
	f.clock.Advance(auth.PasskeyCeremonyTTL)
	if _, _, err := f.svc.SignInWithPasskey(ctx, c.Token, answer); !errors.Is(err, auth.ErrPasskeyInvalid) || !errors.Is(err, auth.ErrCeremonyOver) {
		t.Errorf("after five minutes: %v", err)
	}
	if _, err := f.svc.BeginPasskeySignIn(ctx); err != nil { // sweeps the expired one
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_passkey_ceremonies`); n != 1 {
		t.Errorf("%d ceremonies, want only the new one", n)
	}
	if _, _, err := f.svc.SignInWithPasskey(ctx, "", nil); !errors.Is(err, auth.ErrPasskeyInvalid) {
		t.Errorf("no token: %v", err)
	}
	c, err = f.svc.BeginPasskeySignIn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.SignInWithPasskey(ctx, c.Token, []byte("{}")); !errors.Is(err, auth.ErrPasskeyInvalid) {
		t.Errorf("a broken answer: %v", err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, mirjam.UserID); err != nil {
		t.Fatal(err)
	}
	refused("a locked account", d)
}

// One answer of the browser sent many times at once opens one session (DELETE … RETURNING).
func TestPasskey_concurrentSignInsWithOneCeremony(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, _ := f.identity(t, seed.Mirjam)
	d := device(t)
	d.Counting = false // a synced passkey: its counter stays 0
	f.addPasskey(t, mirjam, d, "iPhone")
	c, err := f.svc.BeginPasskeySignIn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	answer := d.Get(c.Options)
	var wg sync.WaitGroup
	var mu sync.Mutex
	opened := 0
	for range 8 {
		wg.Go(func() {
			_, _, err := f.svc.SignInWithPasskey(ctx, c.Token, answer)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				opened++
			} else if !errors.Is(err, auth.ErrPasskeyInvalid) {
				t.Errorf("a repeated answer: %v", err)
			}
		})
	}
	wg.Wait()
	if opened != 1 {
		t.Fatalf("%d sessions from one ceremony", opened)
	}
	if _, _, err := f.passkeySignIn(t, d); err != nil {
		t.Fatalf("a counter that stays 0 signs in again: %v", err)
	}
}

// Staff (REQ-TECH-SEC-002): a passkey is the second factor of the set-up, with its recovery codes; the next
// sign-in link asks for it, a recovery code works instead, it is the step-up, and it cannot be removed as the
// only factor.
func TestPasskey_isTheSecondFactorOfStaff(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	setupID, tokens := f.identity(t, seed.Lukas)
	if setupID.State != auth.StateSetupRequired {
		t.Fatalf("before: %s", setupID.State)
	}
	if _, err := f.svc.BeginTOTP(ctx, setupID, ""); err != nil { // began with the app, chose the passkey
		t.Fatal(err)
	}
	d := device(t)
	codes := f.addPasskey(t, setupID, d, "Laptop")
	if len(codes) != auth.RecoveryCodes {
		t.Fatalf("%d recovery codes", len(codes))
	}
	full := f.again(t, tokens)
	if full.State != auth.StateFull || !full.HasFactor || full.HasTOTP {
		t.Fatalf("after the set-up: %+v", full)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_totp`); n != 0 {
		t.Fatal("the unfinished set-up of the app stayed")
	}
	if _, err := f.svc.IssueTicket(ctx, full); err != nil {
		t.Fatalf("a ticket: %v", err)
	}

	next, nextTokens := f.identity(t, seed.Lukas)
	if next.State != auth.StateRequired {
		t.Fatalf("the next sign-in link: %s", next.State)
	}
	if _, err := f.svc.IssueTicket(ctx, next); !errors.Is(err, auth.ErrSecondFactorRequired) {
		t.Fatalf("a ticket before the passkey: %v", err)
	}
	if _, err := f.svc.BeginPasskey(ctx, next); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("a passkey added before the factor: %v", err)
	}
	if err := f.svc.VerifyTOTP(ctx, next, "123456"); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("a code of an app he does not have: %v", err)
	}
	c, err := f.svc.BeginPasskeyCheck(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.VerifyPasskey(ctx, full, c.Token, d.Get(c.Options)); !errors.Is(err, auth.ErrPasskeyInvalid) {
		t.Fatalf("another session's check: %v", err)
	}
	unverified := *d
	unverified.Verified = false
	if err := f.svc.VerifyPasskey(ctx, next, c.Token, unverified.Get(c.Options)); !errors.Is(err, auth.ErrPasskeyInvalid) || errors.Is(err, auth.ErrCeremonyOver) {
		t.Fatalf("a device that did not check him: %v", err)
	}
	if got := f.again(t, nextTokens); got.State != auth.StateRequired {
		t.Fatalf("after a check without user verification: %s", got.State)
	}
	if c, err = f.svc.BeginPasskeyCheck(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.VerifyPasskey(ctx, next, c.Token, d.Get(c.Options)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.VerifyPasskey(ctx, next, c.Token, d.Get(c.Options)); !errors.Is(err, auth.ErrCeremonyOver) {
		t.Fatalf("the same check again: %v", err)
	}
	if got := f.again(t, nextTokens); got.State != auth.StateFull {
		t.Fatalf("after the passkey: %s", got.State)
	}
	third, thirdTokens := f.identity(t, seed.Lukas)
	if err := f.svc.UseRecoveryCode(ctx, third, codes[0]); err != nil {
		t.Fatalf("a recovery code: %v", err)
	}
	third = f.again(t, thirdTokens)

	// Eleven minutes later the factor is stale: adding or removing asks for it again, whatever the password.
	f.clock.Advance(11 * time.Minute)
	for name, try := range map[string]func() error{
		"add a passkey": func() error { _, err := f.svc.BeginPasskey(ctx, third); return err },
		"add the app":   func() error { _, err := f.svc.BeginTOTP(ctx, third, ""); return err },
		"remove it": func() error {
			return f.svc.RemovePasskey(ctx, third.UserID, third.SessionID, key1, f.only(t, third.UserID))
		},
		"sign out everywhere": func() error {
			return f.svc.EndAllSessions(ctx, third.UserID, third.SessionID, key2)
		},
	} {
		if err := try(); !errors.Is(err, auth.ErrStepUpRequired) {
			t.Errorf("%s: %v, want a step-up", name, err)
		}
	}
	if c, err = f.svc.BeginPasskeyCheck(ctx, third); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.VerifyPasskey(ctx, third, c.Token, d.Get(c.Options)); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RemovePasskey(ctx, third.UserID, third.SessionID, key1, f.only(t, third.UserID)); !errors.Is(err, auth.ErrLastFactor) {
		t.Fatalf("his only factor: %v", err)
	}
	// With the app beside it the passkey may go, and the app is asked for from then on.
	app, err := f.svc.BeginTOTP(ctx, third, "")
	if err != nil {
		t.Fatalf("the app beside the passkey: %v", err)
	}
	if _, err := f.svc.ActivateTOTP(ctx, third, f.code(t, app.Secret), ""); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RemovePasskey(ctx, third.UserID, third.SessionID, key3, f.only(t, third.UserID)); err != nil {
		t.Fatalf("one of two factors: %v", err)
	}
	if left := f.again(t, thirdTokens); !left.HasFactor || left.HasPasskey {
		t.Fatalf("after the removal: %+v", left)
	}
}

// Two sessions of a staff member who has no second factor yet: once one has set it up, the other owes it and
// sets up none of its own, also when its own set-up had begun.
func TestPasskey_onlyOneSessionSetsUpTheFactor(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	stolen, _ := f.identity(t, seed.Lukas)
	own, _ := f.identity(t, seed.Lukas)
	c, err := f.svc.BeginPasskey(ctx, stolen)
	if err != nil {
		t.Fatal(err)
	}
	app, err := f.svc.BeginTOTP(ctx, stolen, "")
	if err != nil {
		t.Fatal(err)
	}
	var sealed []byte
	if err := f.pool.QueryRow(ctx, `SELECT secret FROM auth_totp`).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	// The passkey first: neither the app nor a passkey of the other session goes through.
	f.addPasskey(t, own, device(t), "Laptop")
	if _, err := f.svc.FinishPasskey(ctx, stolen, c.Token, "Fremdes Gerät", device(t).Create(c.Options)); !errors.Is(err, auth.ErrWrongState) {
		t.Errorf("a passkey: %v", err)
	}
	if _, err := f.svc.ActivateTOTP(ctx, stolen, f.code(t, app.Secret), ""); !errors.Is(err, auth.ErrWrongState) {
		t.Errorf("the app: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_passkeys`); n != 1 {
		t.Errorf("%d passkeys", n)
	}

	// The app again as it is between the request's read and its write: the row is there, the session is not
	// one that may set up a factor any more.
	if _, err := f.pool.Exec(ctx, `INSERT INTO auth_totp (user_id, secret, created_at) VALUES ($1::uuid, $2, $3)`,
		stolen.UserID, sealed, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ActivateTOTP(ctx, stolen, f.code(t, app.Secret), ""); !errors.Is(err, auth.ErrWrongState) {
		t.Errorf("the app of an old set-up: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE session_id = $1::uuid AND second_factor_at IS NOT NULL`, stolen.SessionID); n != 0 {
		t.Error("the other session passed a factor")
	}
}

// Who may add one: a recent full session, never an older one, a demo session, more than ten,
// or an ended session. A stranger's passkey is not found.
func TestPasskey_whoMayAddAndRemove(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, _ := f.identity(t, seed.Mirjam)
	f.clock.Advance(11 * time.Minute)
	if _, err := f.svc.BeginPasskey(ctx, mirjam); !errors.Is(err, auth.ErrSignInAgain) {
		t.Fatalf("an older session: %v", err)
	}

	recent, _ := f.identity(t, seed.Mirjam)
	for i := range auth.MaxPasskeys - 1 {
		f.addPasskey(t, recent, device(t), "Gerät "+string(rune('A'+i)))
	}
	last, err := f.svc.BeginPasskey(ctx, recent)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(last.Options), "excludeCredentials") {
		t.Error("the options do not name the passkeys she has")
	}
	d := device(t)
	f.addPasskey(t, recent, d, "das zehnte")
	if _, err := f.svc.BeginPasskey(ctx, recent); !errors.Is(err, auth.ErrTooManyPasskeys) {
		t.Fatalf("an eleventh: %v", err)
	}
	if _, err := f.svc.FinishPasskey(ctx, recent, last.Token, "das elfte", device(t).Create(last.Options)); !errors.Is(err, auth.ErrTooManyPasskeys) {
		t.Fatalf("an eleventh begun before: %v", err)
	}

	stranger, _ := f.identity(t, seed.Lukas)
	c, err := f.svc.BeginPasskey(ctx, stranger)
	if err != nil {
		t.Fatal(err)
	}
	same := device(t)
	made := same.Create(c.Options)
	if _, err := f.pool.Exec(ctx, `UPDATE auth_passkeys SET credential_id = $1 WHERE label = 'Gerät A'`, same.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.FinishPasskey(ctx, stranger, c.Token, "bekannt", made); !errors.Is(err, auth.ErrPasskeyKnown) {
		t.Fatalf("a passkey registered already: %v", err)
	}
	list, err := f.svc.Passkeys(ctx, recent.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RemovePasskey(ctx, stranger.UserID, stranger.SessionID, key1, list[0].ID); !errors.Is(err, auth.ErrPasskeyNotFound) {
		t.Fatalf("another person's passkey: %v", err)
	}
	if _, err := f.svc.BeginPasskeyCheck(ctx, stranger); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("a check without a passkey: %v", err)
	}
	if err := f.svc.VerifyPasskey(ctx, stranger, c.Token, made); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("an answer without a passkey: %v", err)
	}

	demo, _, err := f.demo().DemoSignIn(ctx, seed.Mirjam.Email)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.BeginPasskey(ctx, demo); !errors.Is(err, auth.ErrDemoSession) {
		t.Fatalf("a demo session adds one: %v", err)
	}
	if err := f.svc.RemovePasskey(ctx, demo.UserID, demo.SessionID, key2, list[0].ID); !errors.Is(err, auth.ErrDemoSession) {
		t.Fatalf("a demo session removes one: %v", err)
	}
	if _, err := f.svc.BeginPasskeyCheck(ctx, demo); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("a demo session confirms with one: %v", err)
	}

	gone, tokens := f.identity(t, seed.Lukas)
	c, err = f.svc.BeginPasskey(ctx, gone)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SignOut(ctx, tokens.Session, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.FinishPasskey(ctx, gone, c.Token, "zu spät", device(t).Create(c.Options)); !errors.Is(err, auth.ErrPasskeyRefused) {
		t.Fatalf("the ceremony of an ended session: %v", err)
	}
	if err := f.svc.RemovePasskey(ctx, gone.UserID, gone.SessionID, key3, list[0].ID); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("an ended session removes one: %v", err)
	}
}

// The operator's recovery takes the passkeys too: one left would sign in before she opens the link.
func TestPasskey_goesWithARecovery(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin, _ := f.identity(t, seed.Karin)
	d := device(t)
	f.addPasskey(t, karin, d, "Laptop")
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.RecoverAdmin(ctx, tx, f.clock.Now(), seed.Karin.Email); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.passkeySignIn(t, d); !errors.Is(err, auth.ErrPasskeyInvalid) {
		t.Fatalf("the passkey after the recovery: %v", err)
	}
}

// The role decides whether a passkey is owed: a guardian who becomes staff owes hers, and the reverse asks for
// nothing any more.
func TestPasskey_owedByTheRole(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, _ := f.identity(t, seed.Mirjam)
	f.addPasskey(t, mirjam, device(t), "iPhone")
	for _, c := range []struct {
		roles authz.Role
		want  auth.State
	}{{authz.RoleGuardian | authz.RoleTeacher, auth.StateRequired}, {authz.RoleGuardian, auth.StateFull}} {
		if _, err := f.pool.Exec(ctx, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, mirjam.UserID, int32(c.roles)); err != nil {
			t.Fatal(err)
		}
		if got := f.session(t, seed.Mirjam); got.State != c.want {
			t.Errorf("%s: %s, want %s", c.roles, got.State, c.want)
		}
	}
}

// An installation under an IP address offers no passkeys; a failing database is no refusal.
func TestPasskey_noneAndDatabaseErrors(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, _ := f.identity(t, seed.Mirjam)
	d := device(t)
	f.addPasskey(t, mirjam, d, "iPhone")
	mirjam.HasPasskey = true
	for _, address := range []string{"http://127.0.0.1:8080", "://"} {
		none := auth.New(auth.Options{Pool: f.pool, Clock: f.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Mailer: notify.Mailer(f.box), BaseURL: address})
		if none.PasskeysOn() || !f.svc.PasskeysOn() {
			t.Errorf("an invitation at %s offers a passkey, or one at %s does not", address, baseURL)
		}
		for name, err := range map[string]error{
			"begin":        second(none.BeginPasskey(ctx, mirjam)),
			"finish":       second(none.FinishPasskey(ctx, mirjam, "", "x", nil)),
			"start":        second(none.BeginPasskeySignIn(ctx)),
			"sign in":      third(none.SignInWithPasskey(ctx, "", nil)),
			"start check":  second(none.BeginPasskeyCheck(ctx, mirjam)),
			"finish check": none.VerifyPasskey(ctx, mirjam, "", nil),
		} {
			if !errors.Is(err, auth.ErrNoPasskeys) {
				t.Errorf("%s at %s: %v", name, address, err)
			}
		}
	}
	add, err := f.svc.BeginPasskey(ctx, mirjam)
	if err != nil {
		t.Fatal(err)
	}
	start, err := f.svc.BeginPasskeySignIn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check, err := f.svc.BeginPasskeyCheck(ctx, mirjam)
	if err != nil {
		t.Fatal(err)
	}
	down, cancel := context.WithCancel(ctx)
	cancel()
	id := f.only(t, mirjam.UserID)
	for name, err := range map[string]error{
		"begin":        second(f.svc.BeginPasskey(down, mirjam)),
		"finish":       second(f.svc.FinishPasskey(down, mirjam, add.Token, "x", device(t).Create(add.Options))),
		"start":        second(f.svc.BeginPasskeySignIn(down)),
		"sign in":      third(f.svc.SignInWithPasskey(down, start.Token, d.Get(start.Options))),
		"start check":  second(f.svc.BeginPasskeyCheck(down, mirjam)),
		"finish check": f.svc.VerifyPasskey(down, mirjam, check.Token, d.Get(check.Options)),
		"list":         second(f.svc.Passkeys(down, mirjam.UserID)),
		"remove":       f.svc.RemovePasskey(down, mirjam.UserID, mirjam.SessionID, key1, id),
	} {
		if err == nil || errors.Is(err, auth.ErrPasskeyInvalid) || errors.Is(err, auth.ErrPasskeyRefused) || errors.Is(err, auth.ErrNoSession) {
			t.Errorf("%s with the database gone: %v", name, err)
		}
	}
	// Without its table each step says so, and nothing is taken for a refusal.
	if _, err := f.pool.Exec(ctx, `ALTER TABLE auth_passkeys RENAME COLUMN public_key TO gone`); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"finish":       second(f.svc.FinishPasskey(ctx, mirjam, add.Token, "x", device(t).Create(add.Options))),
		"sign in":      third(f.svc.SignInWithPasskey(ctx, start.Token, d.Get(start.Options))),
		"finish check": f.svc.VerifyPasskey(ctx, mirjam, check.Token, d.Get(check.Options)),
	} {
		if err == nil || errors.Is(err, auth.ErrPasskeyInvalid) || errors.Is(err, auth.ErrPasskeyRefused) {
			t.Errorf("%s without the key: %v", name, err)
		}
	}
}

func second[T any](_ T, err error) error        { return err }
func third[A, B any](_ A, _ B, err error) error { return err }

// UJ-11.E46 (Go): a person signed in on a shared tablet adds no passkey there: a device everybody uses would keep it. Neither does a
// ceremony that began before the session became the tablet's.
func TestPasskey_noneOnASharedTablet(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id, _ := f.identity(t, seed.Mirjam)
	c, err := f.svc.BeginPasskey(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `WITH x AS (UPDATE auth_sessions SET idle_minutes = 2 WHERE session_id = $1::uuid RETURNING 1) SELECT count(*) FROM x`, id.SessionID); n != 1 {
		t.Fatalf("%d sessions", n)
	}
	if _, err := f.svc.FinishPasskey(ctx, id, c.Token, "Tablet Küche", device(t).Create(c.Options)); !errors.Is(err, auth.ErrWrongState) {
		t.Errorf("a passkey of the tablet: %v", err)
	}
	id.IdleMinutes = 2
	if _, err := f.svc.BeginPasskey(ctx, id); !errors.Is(err, auth.ErrWrongState) {
		t.Errorf("a ceremony on the tablet: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_passkeys`); n != 0 {
		t.Errorf("%d passkeys", n)
	}
}
