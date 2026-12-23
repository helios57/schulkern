package auth_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// Personal API keys (slice 1D.20; REQ-TECH-SEC-014, REQ-CUST-GOV-031): the store, its step-up, the checks of every
// call and the notices.

const (
	key4 = "0194a000-0000-7000-8000-000000000004"
	key5 = "0194a000-0000-7000-8000-000000000005"
	key6 = "0194a000-0000-7000-8000-000000000006"
	key7 = "0194a000-0000-7000-8000-000000000007"
)

func (f *fixture) access(t *testing.T, access string) {
	t.Helper()
	if err := settings.SaveAPIAccess(context.Background(), f.pool, f.clock.Now(), access); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) runJobs(t *testing.T) {
	t.Helper()
	if _, err := f.runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestAPIRoles(t *testing.T) {
	teacherGuardian := authz.RoleTeacher | authz.RoleGuardian
	for _, tc := range []struct {
		access      string
		person, key authz.Role
		want        authz.Role
		reason      string
	}{
		{auth.APIAccessOff, authz.RoleSchoolAdmin, authz.RoleSchoolAdmin, 0, "off"},
		{"", authz.RoleSchoolAdmin, authz.RoleSchoolAdmin, 0, "off"},
		{auth.APIAccessAll, teacherGuardian, teacherGuardian, teacherGuardian, ""},
		{auth.APIAccessAll, authz.RoleTeacher, teacherGuardian, authz.RoleTeacher, ""},
		{auth.APIAccessStaff, teacherGuardian, teacherGuardian, authz.RoleTeacher, ""},
		{auth.APIAccessStaff, authz.RoleGuardian, authz.RoleGuardian, 0, "staff"},
		{auth.APIAccessStaff, teacherGuardian, authz.RoleGuardian, 0, "staff"},
	} {
		got, reason := auth.APIRoles(tc.access, tc.person, tc.key)
		if got != tc.want || reason != tc.reason {
			t.Errorf("APIRoles(%q, %v, %v) = %v %q, want %v %q", tc.access, tc.person, tc.key, got, reason, tc.want, tc.reason)
		}
	}
	if ok, reason := auth.APIAllows(auth.APIAccessStaff, authz.RoleGuardian); ok || reason != "staff" {
		t.Errorf("a guardian under staff: %v %q", ok, reason)
	}
}

// UJ-11.S22 (Go): Karin creates a key after the step-up; only its hash is stored, it is shown once, the email goes
// out, and a call with it acts with her roles until she revokes it.
func TestAPIKey_createdAfterTheStepUpAndShownOnce(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin := f.fullStaff(t, seed.Karin)
	in := auth.NewAPIKey{Name: "  Claude Datenübernahme ", Mode: auth.APIModeWrite}

	// Off by default: nothing is created.
	var disabled *auth.APIDisabledError
	if _, _, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, karin.id.SessionID, key1, in); !errors.As(err, &disabled) || disabled.Reason != "off" {
		t.Fatalf("with the access off: %v", err)
	}
	f.access(t, auth.APIAccessAll)

	// The second factor is 25 minutes old: the step-up first, nothing written.
	f.clock.Advance(25 * time.Minute)
	if _, _, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, karin.id.SessionID, key1, in); !errors.Is(err, auth.ErrStepUpRequired) {
		t.Fatalf("a stale second factor: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys`); n != 0 {
		t.Fatalf("%d keys after the refused step-up", n)
	}
	if err := f.svc.VerifyTOTP(ctx, karin.id, f.code(t, karin.secret)); err != nil {
		t.Fatal(err)
	}
	secret, k, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, karin.id.SessionID, key1, in)
	if err != nil {
		t.Fatalf("the retry after the code: %v", err)
	}
	if !strings.HasPrefix(secret, auth.APIKeyPrefix) || len(secret) != auth.APIKeyLength {
		t.Fatalf("the key %q has the wrong form", secret[:4])
	}
	if k.Name != "Claude Datenübernahme" || k.Mode != auth.APIModeWrite || k.Roles != authz.RoleSchoolAdmin || !k.AllRoles() ||
		!k.ExpiresAt.Equal(f.clock.Now().AddDate(0, 0, 30)) || k.LastUsedAt != nil || !k.Valid(f.clock.Now()) {
		t.Fatalf("the key: %+v", k)
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys WHERE key_hash = $1 AND position($2::bytea IN key_hash) = 0`, sha(secret), []byte(secret)); n != 1 {
		t.Fatal("the key is not stored as its SHA-256 alone")
	}
	// A repeated key answers the key's data without its value.
	again, k2, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, karin.id.SessionID, key1, in)
	if err != nil || again != "" || k2.ID != k.ID {
		t.Fatalf("the repeat: %q %v %v", again, k2.ID, err)
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys`); n != 1 {
		t.Fatalf("%d keys after the repeat", n)
	}
	// The email.
	f.runJobs(t)
	mails := f.box.To(t, seed.Karin.Email)
	if len(mails) == 0 || mails[0].Subject != "Ein API-Schlüssel wurde erstellt" ||
		!strings.Contains(mails[0].Text, "«Claude Datenübernahme»") || !strings.Contains(mails[0].Text, "10.02.2027") ||
		!strings.Contains(mails[0].Text, baseURL+"/account/api") || strings.Contains(mails[0].Text, secret) {
		t.Fatalf("the email: %+v", mails)
	}

	// A call with it.
	id, err := f.svc.AuthenticateAPIKey(ctx, secret, "api")
	if err != nil || id.UserID != karin.id.UserID || id.KeyID != k.ID || id.Roles != authz.RoleSchoolAdmin || id.Name != k.Name || id.Mode != auth.APIModeWrite {
		t.Fatalf("AuthenticateAPIKey: %+v %v", id, err)
	}
	keys, err := f.svc.APIKeys(ctx, karin.id.UserID)
	if err != nil || len(keys) != 1 || keys[0].LastUsedAt == nil || !keys[0].LastUsedAt.Equal(f.clock.Now()) {
		t.Fatalf("the last use: %+v %v", keys, err)
	}
	// The last use is written at most once a minute.
	f.clock.Advance(30 * time.Second)
	if _, err := f.svc.AuthenticateAPIKey(ctx, secret, "api"); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys WHERE last_used_at = $1`, f.clock.Now().Add(-30*time.Second)); n != 1 {
		t.Fatal("the last use was written again within the minute")
	}
	// A change of the channel is written at once, also within the minute.
	if _, err := f.svc.AuthenticateAPIKey(ctx, secret, "mcp"); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys WHERE last_used_channel = 'mcp' AND last_used_at = $1`, f.clock.Now()); n != 1 {
		t.Fatal("the channel of the last use was not updated within the minute")
	}

	// Revoked: the next call is refused; the person's own revocation tells nobody.
	if err := f.svc.RevokeAPIKey(ctx, karin.id.UserID, key2, k.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AuthenticateAPIKey(ctx, secret, "api"); !errors.Is(err, auth.ErrAPIKeyInvalid) {
		t.Fatalf("after the revocation: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications`); n != 0 {
		t.Fatalf("%d notices after revoking the own key", n)
	}
	// Another person's key is not found.
	if err := f.svc.RevokeAPIKey(ctx, seedUser(t, f, seed.Mirjam), key3, k.ID); !errors.Is(err, auth.ErrAPIKeyNotFound) {
		t.Fatalf("another person's key: %v", err)
	}
	if err := f.svc.RevokeAPIKey(ctx, karin.id.UserID, key4, "not-a-uuid"); !errors.Is(err, auth.ErrAPIKeyNotFound) {
		t.Fatalf("not an ID: %v", err)
	}
	// The key of another command.
	if _, _, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, karin.id.SessionID, key2, in); !errors.Is(err, auth.ErrKeyReused) {
		t.Fatalf("the key of RevokeApiKey: %v", err)
	}
}

func seedUser(t *testing.T, f *fixture, p seed.Person) string {
	t.Helper()
	var id string
	if err := f.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// UJ-11.E23 (Go): what the form refuses, and the roles a key may hold.
func TestAPIKey_refusesWhatIsNotValid(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.access(t, auth.APIAccessAll)
	karin := f.fullStaff(t, seed.Karin)
	var input *auth.APIKeyInputError
	for _, tc := range []struct {
		in    auth.NewAPIKey
		field string
	}{
		{auth.NewAPIKey{Name: "", Mode: auth.APIModeRead}, "name"},
		{auth.NewAPIKey{Name: strings.Repeat("ü", 61), Mode: auth.APIModeRead}, "name"},
		{auth.NewAPIKey{Name: "x", Days: 91, Mode: auth.APIModeRead}, "expires_in_days"},
		{auth.NewAPIKey{Name: "x", Days: -1, Mode: auth.APIModeRead}, "expires_in_days"},
		{auth.NewAPIKey{Name: "x", Mode: "ALL"}, "mode"},
		{auth.NewAPIKey{Name: "x", Mode: auth.APIModeRead, Roles: authz.RoleTeacher}, "roles"},
	} {
		if _, _, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, karin.id.SessionID, key1, tc.in); !errors.As(err, &input) || input.Field != tc.field {
			t.Errorf("%+v: %v, want %s", tc.in, err, tc.field)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys`); n != 0 {
		t.Fatalf("%d keys after the refusals", n)
	}
	// Under staff only, a guardian creates none.
	f.access(t, auth.APIAccessStaff)
	mirjam, _ := f.identity(t, seed.Mirjam)
	var disabled *auth.APIDisabledError
	if _, _, err := f.svc.CreateAPIKey(ctx, mirjam.UserID, mirjam.SessionID, key2, auth.NewAPIKey{Name: "x", Mode: auth.APIModeRead}); !errors.As(err, &disabled) || disabled.Reason != "staff" {
		t.Fatalf("a guardian under staff: %v", err)
	}
	if allowed, reason, err := f.svc.APIAccess(ctx, authz.RoleGuardian); err != nil || allowed || reason != "staff" {
		t.Fatalf("APIAccess of a guardian: %v %q %v", allowed, reason, err)
	}
	if allowed, _, err := f.svc.APIAccess(ctx, authz.RoleSchoolAdmin); err != nil || !allowed {
		t.Fatalf("APIAccess of the school admin: %v %v", allowed, err)
	}
	if v, err := f.svc.APIAccessSetting(ctx); err != nil || v != auth.APIAccessStaff {
		t.Fatalf("APIAccessSetting: %q %v", v, err)
	}
	// A session that ended creates nothing.
	if _, _, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, "", key3, auth.NewAPIKey{Name: "x", Mode: auth.APIModeRead}); !errors.Is(err, auth.ErrStepUpRequired) {
		t.Fatalf("without a session: %v", err)
	}
}

// UJ-11.E24 and E25 (Go): every call is decided anew, from the roles of the moment, the expiry, the account, a
// revocation by Alle Sitzungen abmelden and the school's setting.
func TestAPIKey_everyCallIsDecidedAnew(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.access(t, auth.APIAccessAll)
	karin := f.fullStaff(t, seed.Karin)
	create := func(key string, in auth.NewAPIKey) string {
		t.Helper()
		if err := f.svc.VerifyTOTP(ctx, karin.id, f.code(t, karin.secret)); err != nil && !errors.Is(err, auth.ErrCodeInvalid) {
			t.Fatal(err)
		}
		secret, _, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, karin.id.SessionID, key, in)
		if err != nil {
			t.Fatal(err)
		}
		return secret
	}
	read := create(key1, auth.NewAPIKey{Name: "Lesen", Mode: auth.APIModeRead, Days: 1})
	if id, err := f.svc.AuthenticateAPIKey(ctx, read, "mcp"); err != nil || id.Mode != auth.APIModeRead {
		t.Fatalf("the read key: %+v %v", id, err)
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys WHERE last_used_channel = 'mcp'`); n != 1 {
		t.Fatal("the channel of the last use")
	}
	// A role the person no longer holds: the key keeps only what she has now.
	if _, err := f.pool.Exec(ctx, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, karin.id.UserID, int32(authz.RoleSchoolAdmin|authz.RoleTeacher)); err != nil {
		t.Fatal(err)
	}
	if id, err := f.svc.AuthenticateAPIKey(ctx, read, "api"); err != nil || id.Roles != authz.RoleSchoolAdmin {
		t.Fatalf("a key made before a new role: %+v %v", id, err)
	}
	teacher := create(key2, auth.NewAPIKey{Name: "Lehrperson", Mode: auth.APIModeWrite, Roles: authz.RoleTeacher})
	if id, err := f.svc.AuthenticateAPIKey(ctx, teacher, "api"); err != nil || id.Roles != authz.RoleTeacher {
		t.Fatalf("a key with the role teacher: %+v %v", id, err)
	}
	// The school's setting: staff keeps the staff, off refuses.
	f.access(t, auth.APIAccessStaff)
	if _, err := f.svc.AuthenticateAPIKey(ctx, teacher, "api"); err != nil {
		t.Fatalf("staff only: %v", err)
	}
	f.access(t, auth.APIAccessOff)
	var disabled *auth.APIDisabledError
	if _, err := f.svc.AuthenticateAPIKey(ctx, teacher, "api"); !errors.As(err, &disabled) || disabled.Reason != "off" {
		t.Fatalf("the access off: %v", err)
	}
	f.access(t, auth.APIAccessAll)
	// The expiry (1 day).
	f.clock.Advance(24 * time.Hour)
	if _, err := f.svc.AuthenticateAPIKey(ctx, read, "api"); !errors.Is(err, auth.ErrAPIKeyInvalid) {
		t.Fatalf("an expired key: %v", err)
	}
	// A locked account; the key stays dead after the unlock only while the account is locked.
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, karin.id.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AuthenticateAPIKey(ctx, teacher, "api"); !errors.Is(err, auth.ErrAPIKeyInvalid) {
		t.Fatalf("a locked account: %v", err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, karin.id.UserID); err != nil {
		t.Fatal(err)
	}
	// Alle Sitzungen abmelden revokes every key.
	if err := f.svc.VerifyTOTP(ctx, karin.id, f.code(t, karin.secret)); err != nil && !errors.Is(err, auth.ErrCodeInvalid) {
		t.Fatal(err)
	}
	if err := f.svc.EndAllSessions(ctx, karin.id.UserID, karin.id.SessionID, key3); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AuthenticateAPIKey(ctx, teacher, "api"); !errors.Is(err, auth.ErrAPIKeyInvalid) {
		t.Fatalf("after Alle Sitzungen abmelden: %v", err)
	}
	// What is no key.
	for _, bad := range []string{"", "skt_", "skt_" + strings.Repeat("1", 52), "xyz_" + strings.Repeat("A", 52), strings.Repeat("A", 56),
		"skt_" + strings.Repeat("A", 52)} {
		if _, err := f.svc.AuthenticateAPIKey(ctx, bad, "api"); !errors.Is(err, auth.ErrAPIKeyInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// WhoAmI of a key reads the person without a session.
	who, err := f.svc.UserIdentity(ctx, karin.id.UserID)
	if err != nil || who.Email != seed.Karin.Email || who.SessionID != "" {
		t.Fatalf("UserIdentity: %+v %v", who, err)
	}
	// After the last day of a role the key's WhoAmI has it no more (roles_at).
	if _, err := f.pool.Exec(ctx, `INSERT INTO role_terms (user_id, role, valid_until, given_at) VALUES ($1::uuid, 256, '2020-01-01', '2020-01-01')`, karin.id.UserID); err != nil {
		t.Fatal(err)
	}
	if who, err = f.svc.UserIdentity(ctx, karin.id.UserID); err != nil || who.Roles != authz.RoleTeacher {
		t.Fatalf("after the last day: %v %v", who.Roles, err)
	}
	if _, err := f.svc.UserIdentity(ctx, "0194a000-0000-7000-8000-0000000000ff"); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("an unknown account: %v", err)
	}
}

// UJ-17.S86 (Go): the school admin lists and revokes every key; the person is told, the own key tells nobody; a
// narrowed setting tells the people whose keys stop working.
func TestAPIKey_theSchoolAdminRevokesAndTheSettingTells(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.access(t, auth.APIAccessAll)
	karin := f.fullStaff(t, seed.Karin)
	lukas := f.fullStaff(t, seed.Lukas)
	mirjam, _ := f.identity(t, seed.Mirjam)
	_, own, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, karin.id.SessionID, key1, auth.NewAPIKey{Name: "Claude Datenübernahme", Mode: auth.APIModeWrite})
	if err != nil {
		t.Fatal(err)
	}
	_, planning, err := f.svc.CreateAPIKey(ctx, lukas.id.UserID, lukas.id.SessionID, key2, auth.NewAPIKey{Name: "Unterrichtsplanung", Mode: auth.APIModeRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateAPIKey(ctx, mirjam.UserID, mirjam.SessionID, key3, auth.NewAPIKey{Name: "Familie", Mode: auth.APIModeRead}); err != nil {
		t.Fatal(err)
	}
	all, err := f.svc.SchoolAPIKeys(ctx)
	if err != nil || len(all) != 3 || all[0].OwnerFirstName == "" {
		t.Fatalf("SchoolAPIKeys: %+v %v", all, err)
	}
	admin := authz.Subject{UserID: karin.id.UserID, Roles: authz.RoleSchoolAdmin}
	f.runJobs(t)
	before := len(f.box.To(t, seed.Lukas.Email))
	if err := f.svc.RevokeSchoolAPIKey(ctx, admin, key4, planning.ID); err != nil {
		t.Fatal(err)
	}
	// Again: nothing more happens.
	if err := f.svc.RevokeSchoolAPIKey(ctx, admin, key5, planning.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = 'core.api_key_revoked'`, lukas.id.UserID); n != 1 {
		t.Fatalf("%d notices to Lukas", n)
	}
	f.runJobs(t)
	mails := f.box.To(t, seed.Lukas.Email)
	if len(mails) != before+1 || !strings.Contains(mails[0].Text, "Dein API-Schlüssel «Unterrichtsplanung» wurde von Karin Tobler (Schulleitung) widerrufen.") {
		t.Fatalf("Lukas's email: %+v", mails)
	}
	if err := f.svc.RevokeSchoolAPIKey(ctx, admin, key6, own.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid`, karin.id.UserID); n != 0 {
		t.Fatalf("%d notices to Karin for her own key", n)
	}
	if err := f.svc.RevokeSchoolAPIKey(ctx, admin, key7, "0194a000-0000-7000-8000-0000000000ff"); !errors.Is(err, auth.ErrAPIKeyNotFound) {
		t.Fatalf("an unknown key: %v", err)
	}
	if err := f.svc.RevokeSchoolAPIKey(ctx, admin, key7, "x"); !errors.Is(err, auth.ErrAPIKeyNotFound) {
		t.Fatalf("not an ID: %v", err)
	}

	// From all to staff: Mirjam's key stops working, she is told; back to all tells nobody.
	narrow := func(before, after string) {
		t.Helper()
		err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
			return auth.APIAccessNarrowed(ctx, tx, karin.id.UserID, before, after, f.clock.Now())
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	narrow(auth.APIAccessAll, auth.APIAccessStaff)
	narrow(auth.APIAccessStaff, auth.APIAccessAll)
	narrow(auth.APIAccessAll, auth.APIAccessAll)
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE kind = 'core.api_access_narrowed'`); n != 1 {
		t.Fatalf("%d notices of a narrowed access", n)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE kind = 'core.api_access_narrowed' AND user_id = $1::uuid`, mirjam.UserID); n != 1 {
		t.Fatal("Mirjam is not told")
	}
	if n := f.count(t, `SELECT count(*) FROM background_jobs WHERE kind = 'notify.notice_email'`); n != 1 {
		t.Fatalf("%d neutral emails", n)
	}
}

// RecordAPICall writes the trail of a command made with a key, with the key's name from the call.
func TestAPIKey_recordAPICallCarriesTheKeysName(t *testing.T) {
	f := setup(t)
	ctx := audit.WithTrace(context.Background(), &audit.Trace{Via: "Claude Datenübernahme"})
	user := seedUser(t, f, seed.Karin)
	if err := f.svc.RecordAPICall(ctx, user, authz.RoleSchoolAdmin, "/schulkern.core.v1.ChoreService/AddChore", "INVALID_ARGUMENT"); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM admin_audit_log WHERE action = 'API_CALL' AND via_api_key = 'Claude Datenübernahme'
		AND field = '/schulkern.core.v1.ChoreService/AddChore' AND after_value = 'INVALID_ARGUMENT'`); n != 1 {
		t.Fatal("the row of the call")
	}
}

// The jobs of the keys: a payload that cannot be read ends, a gone key sends nothing.
func TestAPIKeyJobs_badPayloadsAndGoneKeys(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, kind := range []string{auth.JobAPIKeyCreated, auth.JobAPIKeyRevoked} {
		for _, payload := range [][]byte{{0xff}, {0x08, 0x01}, {0x08}, {0x0a, 0x05}, auth.EncodeKeyJob("", "x", ""), auth.EncodeKeyJob(seedUser(t, f, seed.Karin), "0194a000-0000-7000-8000-0000000000ff", "")} {
			if err := jobs.Enqueue(ctx, f.pool, f.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: kind, Payload: payload}); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.runJobs(t)
	if n := f.count(t, `SELECT count(*) FROM background_jobs WHERE kind LIKE 'auth.api_key%' AND status NOT IN ('DONE', 'DEAD')`); n != 0 {
		t.Fatalf("%d jobs left", n)
	}
	if mails := f.box.To(t, seed.Karin.Email); len(mails) != 0 {
		t.Fatalf("mails: %+v", mails)
	}
}

// A demo session creates no key (its persona is shared by every visitor); a database that fails is no refusal.
func TestAPIKey_demoAndDatabaseErrors(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.access(t, auth.APIAccessAll)
	mirjam, _ := f.identity(t, seed.Mirjam)
	if _, err := f.pool.Exec(ctx, `UPDATE auth_sessions SET method = 'DEMO' WHERE session_id = $1::uuid`, mirjam.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateAPIKey(ctx, mirjam.UserID, mirjam.SessionID, key1, auth.NewAPIKey{Name: "x", Mode: auth.APIModeRead}); !errors.Is(err, auth.ErrAPIKeyDemo) {
		t.Fatalf("a demo session: %v", err)
	}
	// A locked account creates nothing.
	lukas := f.fullStaff(t, seed.Lukas)
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, lukas.id.UserID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateAPIKey(ctx, lukas.id.UserID, lukas.id.SessionID, key5, auth.NewAPIKey{Name: "x", Mode: auth.APIModeRead}); !errors.Is(err, auth.ErrNoSession) {
		t.Fatalf("a locked account: %v", err)
	}
	if got := (&auth.APIDisabledError{Reason: "staff"}).Error(); !strings.Contains(got, "staff") {
		t.Errorf("APIDisabledError: %q", got)
	}
	if got := (&auth.APIKeyInputError{Field: "name"}).Error(); !strings.Contains(got, "name") {
		t.Errorf("APIKeyInputError: %q", got)
	}

	dead, cancel := context.WithCancel(ctx)
	cancel()
	refusal := func(err error) bool {
		var disabled *auth.APIDisabledError
		var input *auth.APIKeyInputError
		return err == nil || errors.As(err, &disabled) || errors.As(err, &input) || errors.Is(err, auth.ErrAPIKeyInvalid) ||
			errors.Is(err, auth.ErrAPIKeyNotFound) || errors.Is(err, auth.ErrNoSession) || errors.Is(err, auth.ErrStepUpRequired)
	}
	_, _, err := f.svc.CreateAPIKey(dead, mirjam.UserID, mirjam.SessionID, key2, auth.NewAPIKey{Name: "x", Mode: auth.APIModeRead})
	checks := map[string]error{"create": err}
	_, checks["list"] = f.svc.APIKeys(dead, mirjam.UserID)
	_, checks["school"] = f.svc.SchoolAPIKeys(dead)
	checks["revoke"] = f.svc.RevokeAPIKey(dead, mirjam.UserID, key3, "0194a000-0000-7000-8000-0000000000ff")
	checks["revokeSchool"] = f.svc.RevokeSchoolAPIKey(dead, authz.Subject{UserID: mirjam.UserID}, key4, "0194a000-0000-7000-8000-0000000000ff")
	_, checks["authenticate"] = f.svc.AuthenticateAPIKey(dead, "skt_"+strings.Repeat("A", 52), "api")
	checks["record"] = f.svc.RecordAPICall(dead, mirjam.UserID, authz.RoleGuardian, "/x/Y", "OK")
	_, _, checks["access"] = f.svc.APIAccess(dead, authz.RoleGuardian)
	_, checks["identity"] = f.svc.UserIdentity(dead, mirjam.UserID)
	for name, err := range checks {
		if refusal(err) {
			t.Errorf("%s with a failing database: %v", name, err)
		}
	}
}

// The jobs of the keys with a failing database are retried; a locked person gets no email of a revocation.
func TestAPIKeyJobs_failingDatabaseAndALockedPerson(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.access(t, auth.APIAccessAll)
	mirjam, _ := f.identity(t, seed.Mirjam)
	_, k, err := f.svc.CreateAPIKey(ctx, mirjam.UserID, mirjam.SessionID, key1, auth.NewAPIKey{Name: "Familie", Mode: auth.APIModeRead})
	if err != nil {
		t.Fatal(err)
	}
	karin := seedUser(t, f, seed.Karin)
	dead, cancel := context.WithCancel(ctx)
	cancel()
	for _, created := range []bool{true, false} {
		if err := f.svc.SendAPIKeyJob(dead, created, auth.EncodeKeyJob(mirjam.UserID, k.ID, karin)); err == nil {
			t.Errorf("created %v with a failing database: no error", created)
		}
	}
	if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		return auth.APIAccessNarrowed(dead, tx, karin, auth.APIAccessAll, auth.APIAccessOff, f.clock.Now())
	}); err == nil {
		t.Error("APIAccessNarrowed with a failing database: no error")
	}
	// A statement the database refuses (an actor that is no ID) is no refusal of the person either.
	if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		return auth.APIAccessNarrowed(ctx, tx, "not-an-id", auth.APIAccessAll, auth.APIAccessOff, f.clock.Now())
	}); err == nil {
		t.Error("APIAccessNarrowed with an actor that is no ID: no error")
	}
	if _, _, err := f.svc.CreateAPIKey(ctx, mirjam.UserID, "not-an-id", key2, auth.NewAPIKey{Name: "x", Mode: auth.APIModeRead}); err == nil ||
		errors.Is(err, auth.ErrNoSession) || errors.Is(err, auth.ErrStepUpRequired) {
		t.Errorf("a session that is no ID: %v", err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, mirjam.UserID); err != nil {
		t.Fatal(err)
	}
	before := len(f.box.To(t, seed.Mirjam.Email))
	if err := f.svc.SendAPIKeyJob(ctx, false, auth.EncodeKeyJob(mirjam.UserID, k.ID, karin)); err != nil {
		t.Fatal(err)
	}
	if got := len(f.box.To(t, seed.Mirjam.Email)); got != before {
		t.Fatalf("a locked person got %d emails", got-before)
	}
}

// UJ-11.E25 (Go): the operator's recover-admin revokes the keys of the account with its credentials; a new
// password ends sessions only and leaves the keys (deliberate: the person keeps her tools).
func TestAPIKey_recoverAdminRevokesTheKeys(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.access(t, auth.APIAccessAll)
	karin := f.fullStaff(t, seed.Karin)
	secret, _, err := f.svc.CreateAPIKey(ctx, karin.id.UserID, karin.id.SessionID, key1, auth.NewAPIKey{Name: "Claude", Mode: auth.APIModeRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED', status_before_lock = 'ACTIVE' WHERE user_id = $1::uuid`, karin.id.UserID); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		_, err := auth.RecoverAdmin(ctx, tx, f.clock.Now(), seed.Karin.Email)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AuthenticateAPIKey(ctx, secret, "api"); !errors.Is(err, auth.ErrAPIKeyInvalid) {
		t.Fatalf("after recover-admin: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys WHERE user_id = $1::uuid AND revoked_at IS NULL`, karin.id.UserID); n != 0 {
		t.Fatalf("%d keys left", n)
	}
}

// At most ten valid keys per person and ten created a day: the eleventh is refused.
func TestAPIKey_atMostTenValidKeys(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.access(t, auth.APIAccessAll)
	mirjam, _ := f.identity(t, seed.Mirjam)
	var last auth.APIKey
	for i := range auth.APIKeyMax {
		_, k, err := f.svc.CreateAPIKey(ctx, mirjam.UserID, mirjam.SessionID, fmt.Sprintf("0194a000-0000-7000-8000-0000000001%02d", i), auth.NewAPIKey{Name: "k", Mode: auth.APIModeRead})
		if err != nil {
			t.Fatal(err)
		}
		last = k
	}
	if _, _, err := f.svc.CreateAPIKey(ctx, mirjam.UserID, mirjam.SessionID, key2, auth.NewAPIKey{Name: "k", Mode: auth.APIModeRead}); !errors.Is(err, auth.ErrTooManyAPIKeys) {
		t.Fatalf("the eleventh: %v", err)
	}
	// A revocation makes room for a valid key, but not within the day: at most ten created in 24 hours, so revoking and
	// creating again neither widens the limits nor floods the emails.
	if err := f.svc.RevokeAPIKey(ctx, mirjam.UserID, key3, last.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateAPIKey(ctx, mirjam.UserID, mirjam.SessionID, key2, auth.NewAPIKey{Name: "k", Mode: auth.APIModeRead}); !errors.Is(err, auth.ErrTooManyAPIKeys) {
		t.Fatalf("the eleventh of the day after a revocation: %v", err)
	}
	f.clock.Advance(24 * time.Hour)
	if _, _, err := f.svc.CreateAPIKey(ctx, mirjam.UserID, mirjam.SessionID, key2, auth.NewAPIKey{Name: "k", Mode: auth.APIModeRead}); err != nil {
		t.Fatalf("a day later: %v", err)
	}
}

// ForgetCommand removes the stored answer of the throwaway key of a dry run, and only that one.
func TestAPIKey_forgetCommandRemovesTheStoredAnswer(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	user := seedUser(t, f, seed.Karin)
	const gone, kept = "0194a000-0000-7000-8000-0000000000a1", "0194a000-0000-7000-8000-0000000000a2"
	for _, key := range []string{gone, kept} {
		if _, err := f.pool.Exec(ctx, `INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, 'CancelOffering', ''::bytea, $3)`, key, user, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.svc.ForgetCommand(ctx, gone); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM processed_commands WHERE idempotency_key = '`+gone+`'::uuid`); n != 0 {
		t.Fatal("the key of the dry run is still stored")
	}
	if n := f.count(t, `SELECT count(*) FROM processed_commands WHERE idempotency_key = '`+kept+`'::uuid`); n != 1 {
		t.Fatal("another command's key is gone")
	}
}

// A command key that cannot be removed is an error of the caller's to log, not a silent success.
func TestAPIKey_forgetCommandReportsADatabaseThatIsGone(t *testing.T) {
	f := setup(t)
	f.pool.Close()
	if err := f.svc.ForgetCommand(context.Background(), "0194a000-0000-7000-8000-0000000000a3"); err == nil {
		t.Fatal("a closed database removed a key")
	}
}

// The transport checks the form of a key before any limit: a key of the right prefix, length and alphabet has it, the rest does not.
func TestAPIKey_wellFormedIsTheFormOfAKey(t *testing.T) {
	made := strings.Repeat("A", auth.APIKeyLength-len(auth.APIKeyPrefix))
	if !auth.WellFormedAPIKey(auth.APIKeyPrefix + made) {
		t.Fatalf("a key of the right prefix and length is not well formed: %q", auth.APIKeyPrefix+made)
	}
	for name, key := range map[string]string{
		"empty": "", "no prefix": made, "short": auth.APIKeyPrefix + made[1:], "long": auth.APIKeyPrefix + made + "A",
		"not base64": auth.APIKeyPrefix + strings.Repeat("!", len(made)),
	} {
		if auth.WellFormedAPIKey(key) {
			t.Errorf("%s: %q is well formed", name, key)
		}
	}
}

// The MCP tool whoami names the school year of a day, and ok is false for a day no school year holds.
func TestSchoolYearOn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var name string
	var first, last time.Time
	if err := f.pool.QueryRow(ctx, `SELECT name, lower(period), upper(period) - 1 FROM academic_years WHERE period @> $1::date`, f.clock.Now().Format(time.DateOnly)).
		Scan(&name, &first, &last); err != nil {
		t.Fatal(err)
	}
	got, from, to, ok, err := f.svc.SchoolYearOn(ctx, f.clock.Now())
	if err != nil || !ok || got != name || !from.Equal(first) || !to.Equal(last) {
		t.Fatalf("the school year of today: %q %v %v %v %v", got, from, to, ok, err)
	}
	if _, _, _, ok, err := f.svc.SchoolYearOn(ctx, first.AddDate(-10, 0, 0)); err != nil || ok {
		t.Fatalf("a day of no school year: ok %v, %v", ok, err)
	}
	f.pool.Close()
	if _, _, _, _, err := f.svc.SchoolYearOn(ctx, f.clock.Now()); err == nil {
		t.Fatal("a closed database named a school year")
	}
}
