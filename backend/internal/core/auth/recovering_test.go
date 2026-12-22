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
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

// After a recovery only its link opens the account, until a new second factor is set up (slice 5C.2, UJ-11.S3, E47;
// AUTH-AND-SECURITY §4): whoever holds the mailbox, or got a credential back into the account, gets the answer of an
// account that does not exist, also when the 15 minutes passed unused. The operator's recover-admin works the same way.
// @UJ-11.E47
func TestRecovering_onlyTheRecoveryLinkSignsIn(t *testing.T) {
	for name, recover := range map[string]struct {
		who seed.Person
		do  func(ctx context.Context, tx pgx.Tx, now time.Time, userID string) error
	}{
		"two people": {seed.Lukas, func(ctx context.Context, tx pgx.Tx, now time.Time, userID string) error {
			_, err := auth.RecoverStaff(ctx, tx, now, userID)
			return err
		}},
		"the operator": {seed.Karin, func(ctx context.Context, tx pgx.Tx, now time.Time, _ string) error {
			_, err := auth.RecoverAdmin(ctx, tx, now, seed.Karin.Email)
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			o := setupOAuth(t)
			ctx := context.Background()
			who := recover.who
			staff := o.fullStaff(t, who).id
			d := device(t)
			o.addPasskey(t, staff, d, "Laptop")
			older := o.link(t, who)
			recoverNow := func() {
				t.Helper()
				if err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error { return recover.do(ctx, tx, o.clock.Now(), staff.UserID) }); err != nil {
					t.Fatal(err)
				}
				if _, err := o.runner.RunDue(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := o.pool.Exec(ctx, `CREATE TABLE kept_passkeys AS SELECT * FROM auth_passkeys`); err != nil {
				t.Fatal(err)
			}
			var hash string
			if err := o.svc.SetPassword(ctx, staff, "Waldweg-Sieben-14", ""); err != nil {
				t.Fatal(err)
			}
			if err := o.pool.QueryRow(ctx, `SELECT hash FROM auth_passwords WHERE user_id = $1::uuid`, staff.UserID).Scan(&hash); err != nil {
				t.Fatal(err)
			}
			if _, err := o.runner.RunDue(ctx); err != nil { // the email about the password
				t.Fatal(err)
			}
			older = o.link(t, who)
			recoverNow()
			if _, err := o.pool.Exec(ctx, `INSERT INTO auth_passwords (user_id, hash, set_at) VALUES ($1::uuid, $2, $3)`, staff.UserID, hash, o.clock.Now()); err != nil {
				t.Fatal(err)
			}
			if _, _, err := o.svc.ConfirmLink(ctx, older); !errors.Is(err, auth.ErrLinkInvalid) {
				t.Errorf("a link sent before: %v", err)
			}
			// Credentials that found their way back: what stands between them and the account is the recovery itself.
			if _, err := o.pool.Exec(ctx, `INSERT INTO auth_passkeys SELECT * FROM kept_passkeys`); err != nil {
				t.Fatal(err)
			}
			if _, err := o.pool.Exec(ctx, `
				INSERT INTO auth_oauth_links (provider, subject, user_id, linked_at) VALUES ('GOOGLE', 'g-1', $1::uuid, $2)`,
				staff.UserID, o.clock.Now()); err != nil {
				t.Fatal(err)
			}
			o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "g-1", Email: who.Email, EmailVerified: oidctest.Verified(true)})
			refused := func(when string) {
				t.Helper()
				sessions := o.count(t, `SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`, staff.UserID)
				mails := len(o.box.To(t, who.Email))
				if err := o.svc.RequestLink(ctx, who.Email); err != nil {
					t.Errorf("%s: asking for a link: %v", when, err)
				}
				if _, err := o.runner.RunDue(ctx); err != nil {
					t.Fatal(err)
				}
				if n := len(o.box.To(t, who.Email)); n != mails {
					t.Errorf("%s: an ordinary sign-in link was mailed", when)
				}
				token := o.plantLink(t, staff.UserID)
				if _, _, err := o.svc.ConfirmLink(ctx, token); !errors.Is(err, auth.ErrLinkInvalid) {
					t.Errorf("%s: an ordinary link: %v", when, err)
				}
				if _, _, err := o.passkeySignIn(t, d); !errors.Is(err, auth.ErrPasskeyInvalid) {
					t.Errorf("%s: a passkey: %v", when, err)
				}
				if _, _, err := o.svc.SignInWithPassword(ctx, who.Email, "Waldweg-Sieben-14"); !errors.Is(err, auth.ErrPasswordInvalid) {
					t.Errorf("%s: the password: %v", when, err)
				}
				if _, err := o.complete(oidc.Google, o.run(t, oidc.Google, nil)); !errors.Is(err, auth.ErrNotInvited) {
					t.Errorf("%s: Google: %v", when, err)
				}
				if n := o.count(t, `SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`, staff.UserID); n != sessions {
					t.Errorf("%s: %d sessions opened", when, n-sessions)
				}
			}
			refused("at once")
			o.clock.Advance(auth.RecoveryTTL + time.Minute)
			refused("after the 15 minutes")

			// The way forward is a new recovery; its session sets up the factor, and every way in works again.
			if _, err := o.pool.Exec(ctx, `DELETE FROM auth_oauth_links`); err != nil {
				t.Fatal(err)
			}
			recoverNow()
			link := linkInMail.FindStringSubmatch(o.box.To(t, who.Email)[0].Text)
			back, tokens, err := o.svc.ConfirmLink(ctx, link[1])
			if err != nil || back.State != auth.StateSetupRequired || !back.Recovered {
				t.Fatalf("the new link: %+v, %v", back, err)
			}
			refused("while she sets it up")
			back = o.again(t, tokens)
			d = device(t)
			if codes := o.addPasskey(t, back, d, "Telefon"); len(codes) != auth.RecoveryCodes {
				t.Fatalf("%d recovery codes", len(codes))
			}
			if next, _ := o.identity(t, who); next.State != auth.StateRequired {
				t.Fatalf("an ordinary link afterwards: %s", next.State)
			}
			if in, _, err := o.passkeySignIn(t, d); err != nil || in.State != auth.StateFull {
				t.Fatalf("the new passkey: %+v, %v", in, err)
			}
		})
	}
}

// The authenticator app ends the recovery too; and an account without a staff role owes no second factor, so its
// sign-in link works again.
func TestRecovering_endsWithTheAppOrTheRole(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas := f.fullStaff(t, seed.Lukas).id
	recoverNow := func() auth.Identity {
		t.Helper()
		if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
			_, err := auth.RecoverStaff(ctx, tx, f.clock.Now(), lukas.UserID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.runner.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
		id, _, err := f.svc.ConfirmLink(ctx, linkInMail.FindStringSubmatch(f.box.To(t, seed.Lukas.Email)[0].Text)[1])
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := recoverNow()
	app, err := f.svc.BeginTOTP(ctx, id, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ActivateTOTP(ctx, id, f.code(t, app.Secret), ""); err != nil {
		t.Fatal(err)
	}
	if next, _ := f.identity(t, seed.Lukas); next.State != auth.StateRequired {
		t.Fatalf("after the app: %s", next.State)
	}

	recoverNow()
	// Another session of the account, however it came to be, sets nothing up.
	if _, err := f.svc.BeginTOTP(ctx, auth.Identity{UserID: lukas.UserID, State: auth.StateSetupRequired, Recovering: true}, ""); !errors.Is(err, auth.ErrWrongState) {
		t.Errorf("the set-up from another session: %v", err)
	}
	if _, err := f.svc.BeginPasskey(ctx, auth.Identity{UserID: lukas.UserID, State: auth.StateSetupRequired, Recovering: true}); !errors.Is(err, auth.ErrWrongState) {
		t.Errorf("a passkey from another session: %v", err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, lukas.UserID, int32(authz.RoleGuardian)); err != nil {
		t.Fatal(err)
	}
	if next, _ := f.identity(t, seed.Lukas); next.State != auth.StateFull {
		t.Fatalf("as a guardian only: %s", next.State)
	}
}

// An admin whose account waits for the new factor of a recovery cannot act, so she does not count as the other school
// admin: the operator can recover the one who is left when she loses her factors too, and not one more.
func TestRecovering_anAdminUnderRecoveryDoesNotCount(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin := f.fullStaff(t, seed.Karin).id
	if _, err := f.pool.Exec(ctx, `UPDATE users SET roles = roles | $2 WHERE email = $1`, seed.Lukas.Email, int32(authz.RoleSchoolAdmin)); err != nil {
		t.Fatal(err)
	}
	lukas := f.fullStaff(t, seed.Lukas).id
	in := func(do func(tx pgx.Tx) error) error { return pgx.BeginFunc(ctx, f.pool, do) }
	// The school recovers Karin; she does not use the link.
	if err := in(func(tx pgx.Tx) error { _, err := auth.RecoverStaff(ctx, tx, f.clock.Now(), karin.UserID); return err }); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Hour)
	recover := func(p seed.Person) error {
		return in(func(tx pgx.Tx) error { _, err := auth.RecoverAdmin(ctx, tx, f.clock.Now(), p.Email); return err })
	}
	if err := recover(seed.Karin); !errors.Is(err, auth.ErrOtherAdmin) {
		t.Fatalf("while Lukas can act: %v", err)
	}
	// Lukas loses his factors: nobody at the school can act any more.
	if err := recover(seed.Lukas); err != nil {
		t.Fatalf("the last one who can act: %v", err)
	}
	if err := recover(seed.Karin); err != nil {
		t.Fatalf("and the other one: %v", err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if id, _, err := f.svc.ConfirmLink(ctx, linkInMail.FindStringSubmatch(f.box.To(t, seed.Lukas.Email)[0].Text)[1]); err != nil || id.UserID != lukas.UserID {
		t.Fatalf("Lukas' link: %+v, %v", id, err)
	}
}

// The new factor is activated at the moment a second recovery is approved: whichever comes first, the account ends with
// the recovery that came last, never with a factor, a secret or a session of the one before.
func TestRecovering_activationAgainstASecondApproval(t *testing.T) {
	for range 4 {
		f := setup(t)
		ctx := context.Background()
		lukas := f.fullStaff(t, seed.Lukas).id
		approve := func() error {
			return pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
				// The approval holds the account first, as every command that changes one (the lock order).
				if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, lukas.UserID); err != nil {
					return err
				}
				// The approval holds the account first, as every command that changes one (the lock order).
				if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, lukas.UserID); err != nil {
					return err
				}
				_, err := auth.RecoverStaff(ctx, tx, f.clock.Now(), lukas.UserID)
				return err
			})
		}
		if err := approve(); err != nil {
			t.Fatal(err)
		}
		if _, err := f.runner.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
		id, _, err := f.svc.ConfirmLink(ctx, linkInMail.FindStringSubmatch(f.box.To(t, seed.Lukas.Email)[0].Text)[1])
		if err != nil {
			t.Fatal(err)
		}
		app, err := f.svc.BeginTOTP(ctx, id, "")
		if err != nil {
			t.Fatal(err)
		}
		code := f.code(t, app.Secret)
		var wg sync.WaitGroup
		var activated, begun error
		wg.Go(func() { _, activated = f.svc.ActivateTOTP(ctx, id, code, "") })
		wg.Go(func() { _, begun = f.svc.BeginTOTP(ctx, id, "") })
		wg.Go(func() { err = approve() })
		wg.Wait()
		if err != nil {
			t.Fatal(err)
		}
		for name, got := range map[string]error{"activating": activated, "beginning": begun} {
			if got != nil && !errors.Is(got, auth.ErrNoSession) && !errors.Is(got, auth.ErrWrongState) && !errors.Is(got, auth.ErrCodeInvalid) {
				t.Errorf("%s: %v", name, got)
			}
		}
		if n := f.count(t, `SELECT (SELECT count(*) FROM auth_totp WHERE user_id = $1::uuid) + (SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid)
			+ (SELECT count(*) FROM auth_recovery_codes WHERE user_id = $1::uuid) + (SELECT count(*) FROM users WHERE user_id = $1::uuid AND recovering_since IS NULL)`, lukas.UserID); n != 0 {
			t.Fatalf("%d leftovers of the recovery before", n)
		}
	}
}

// plantLink stores an ordinary sign-in link of the account, as one that left before anybody thought of a recovery.
func (f *fixture) plantLink(t *testing.T, userID string) string {
	t.Helper()
	const token = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if _, err := f.pool.Exec(context.Background(), `
		INSERT INTO auth_email_tokens (token_hash, kind, user_id, created_at, expires_at) VALUES ($1, 'MAGIC_LINK', $2::uuid, $3, $4)
		ON CONFLICT (token_hash) DO UPDATE SET expires_at = excluded.expires_at`,
		sha(token), userID, f.clock.Now(), f.clock.Now().Add(auth.LinkTTL)); err != nil {
		t.Fatal(err)
	}
	return token
}
