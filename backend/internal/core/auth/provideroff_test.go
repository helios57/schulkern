package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx/oidctest"
)

// UJ-01.E11 (Go): whoever connected Google is mailed that it is off and that the sign-in link works, in her language; and it
// does work, although Google was all she used. Nobody can use Google meanwhile; on again, the connection still stands.
func TestProviderOff_nobodyIsLockedOut(t *testing.T) {
	o := setupOAuth(t)
	ctx := context.Background()
	me := o.session(t, seed.Mirjam)
	o.idp.SetIdentity(oidc.Google, oidctest.Identity{Subject: "google-mirjam", Email: seed.Mirjam.Email, EmailVerified: oidctest.Verified(true)})
	if _, err := o.complete(oidc.Google, o.run(t, oidc.Google, &me)); err != nil {
		t.Fatal(err)
	}
	if _, err := o.pool.Exec(ctx, `UPDATE users SET preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, me.UserID); err != nil {
		t.Fatal(err)
	}
	o.switchProviders(t, false)
	if err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error {
		return auth.ProviderSwitchedOff(ctx, tx, o.userID(t, seed.Karin.Email), oidc.Google, o.clock.Now())
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	mail := o.box.To(t, seed.Mirjam.Email)[0]
	if mail.Subject != "La connexion avec Google est désactivée" || !strings.Contains(mail.Text, baseURL+"/login") || !strings.Contains(mail.Text, "lien de connexion") {
		t.Errorf("the email: %q\n%s", mail.Subject, mail.Text)
	}
	if on, err := o.svc.ProvidersOn(ctx); err != nil || len(on) != 0 {
		t.Errorf("providers: %v, %v", on, err)
	}
	if _, err := o.svc.StartOAuth(ctx, oidc.Google, nil, "", ""); !errors.Is(err, auth.ErrProviderOff) {
		t.Errorf("starting with Google: %v", err)
	}
	if got := o.session(t, seed.Mirjam); got.UserID != me.UserID {
		t.Errorf("the sign-in link opened %s", got.UserID)
	}
	o.switchProviders(t, true)
	if back, err := o.complete(oidc.Google, o.run(t, oidc.Google, nil)); err != nil || back.Identity.UserID != me.UserID {
		t.Errorf("Google on again: %+v, %v", back.Identity, err)
	}

	// A job of an account that is locked or gone, and one that cannot be read, mail nothing.
	before := len(o.box.To(t, seed.Mirjam.Email))
	if _, err := o.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, me.UserID); err != nil {
		t.Fatal(err)
	}
	for _, payload := range [][]byte{auth.EncodeProviderJob(me.UserID, oidc.Google), auth.EncodeProviderJob(me.UserID, "OTHER"), {0xff},
		auth.EncodeProviderJob("00000000-0000-7000-8000-000000000000", oidc.Google)} {
		if err := jobs.Enqueue(ctx, o.pool, o.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: auth.JobProviderOff, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := o.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(o.box.To(t, seed.Mirjam.Email)); n != before {
		t.Errorf("%d more emails", n-before)
	}
	if n := o.count(t, `SELECT count(*) FROM background_jobs WHERE kind = 'auth.provider_off' AND status <> 'DONE'`); n != 0 {
		t.Errorf("%d jobs are tried again", n)
	}
}
