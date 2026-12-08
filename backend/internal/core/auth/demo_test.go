package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// demo builds the fixture's service as a demo instance's (SCHULKERN_DEMO=1).
func (f *fixture) demo() *auth.Service {
	return auth.New(auth.Options{Pool: f.pool, Clock: f.clock, Log: quiet(), Mailer: f.box, BaseURL: baseURL, FieldKeys: f.keys, Demo: true})
}

// Without the switch the code path is dead: no profile is listed and no session opened, whatever
// the address (UJ-13.E7).
func TestDemo_offRefusesEverything(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.DemoProfiles(ctx, []string{seed.Karin.Email}); !errors.Is(err, auth.ErrDemoOff) {
		t.Fatalf("DemoProfiles without the switch: %v", err)
	}
	for _, p := range seed.People() {
		if _, tokens, err := f.svc.DemoSignIn(ctx, p.Email); !errors.Is(err, auth.ErrDemoOff) || tokens.Session != "" {
			t.Fatalf("DemoSignIn(%s) without the switch: %v", p.Persona, err)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions`); n != 0 {
		t.Fatalf("%d sessions after refused demo sign-ins", n)
	}
}

// A demo session is FULL at once, also for staff, holds exactly the account's roles and is a
// session like any other: it authenticates, refreshes and ends (UJ-13.S11, E8).
func TestDemo_signInOpensAFullSessionWithThePersonasRoles(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	svc := f.demo()
	id, tokens, err := svc.DemoSignIn(ctx, "  "+strings.ToUpper(seed.Karin.Email))
	if err != nil {
		t.Fatal(err)
	}
	if id.State != auth.StateFull || id.Roles != authz.RoleSchoolAdmin || id.Email != seed.Karin.Email || id.SessionID == "" {
		t.Fatalf("demo session: %+v", id)
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions WHERE session_id = $1::uuid AND method = 'DEMO' AND second_factor_at = $2`,
		id.SessionID, f.clock.Now()); n != 1 {
		t.Fatal("the session is not stored as DEMO with its second factor counted")
	}
	who, err := svc.Authenticate(ctx, tokens.Session)
	if err != nil || who.UserID != id.UserID || who.State != auth.StateFull {
		t.Fatalf("Authenticate: %+v, %v", who, err)
	}
	// Nothing was mailed: no link, no notice.
	if mails := f.box.To(t, seed.Karin.Email); len(mails) != 0 {
		t.Fatalf("%d mails after a demo sign-in", len(mails))
	}
	if err := svc.SignOut(ctx, tokens.Session, tokens.Refresh); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, tokens.Session); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("after sign-out: %v", err)
	}

	mirjam, _, err := svc.DemoSignIn(ctx, seed.Mirjam.Email)
	if err != nil || mirjam.Roles != authz.RoleGuardian || mirjam.State != auth.StateFull {
		t.Fatalf("guardian: %+v, %v", mirjam, err)
	}
}

// Only an active account: an unknown address, an invited or a locked account, and no address at
// all open no session (UJ-13.E8).
func TestDemo_onlyActiveAccounts(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	svc := f.demo()
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE email = $1`, seed.Lukas.Email); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{seed.UnknownEmail, seed.Nora.Email /* invited */, seed.Lukas.Email /* locked */, "no address"} {
		if _, _, err := svc.DemoSignIn(ctx, address); !errors.Is(err, auth.ErrNoDemoProfile) {
			t.Errorf("DemoSignIn(%q): %v", address, err)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM auth_sessions`); n != 0 {
		t.Fatalf("%d sessions", n)
	}

	// The profiles: active accounts only, in the order asked for.
	var emails []string
	for _, p := range seed.DemoPeople() {
		emails = append(emails, p.Email)
	}
	emails = append(emails, seed.UnknownEmail)
	got, err := svc.DemoProfiles(ctx, emails)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, p := range seed.DemoPeople() {
		if p.Status == auth.StatusActive && p.Persona != seed.Lukas.Persona {
			want = append(want, p.Email)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%d profiles, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i].Email != want[i] {
			t.Errorf("profile %d: %s, want %s", i, got[i].Email, want[i])
		}
	}
	// A broken database is an error, not an empty list.
	f.pool.Close()
	if _, err := svc.DemoProfiles(ctx, emails); err == nil || errors.Is(err, auth.ErrDemoOff) {
		t.Fatalf("DemoProfiles on a closed pool: %v", err)
	}
	if _, _, err := svc.DemoSignIn(ctx, seed.Karin.Email); err == nil || errors.Is(err, auth.ErrNoDemoProfile) {
		t.Fatalf("DemoSignIn on a closed pool: %v", err)
	}
}
