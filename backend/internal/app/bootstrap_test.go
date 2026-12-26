package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The app role is a role of the whole server, shared by every database of the test server: every
// run gives it this password, so runs at the same time agree.
const testAppPassword = "app-password-for-tests-only"

func bootstrapRun(t *testing.T, env map[string]string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := BootstrapCommand(context.Background(), func(k string) string { return env[k] }, clocktest.NewFakeClock(testfx.FixtureStart()), &out)
	return out.String(), err
}

// The bootstrap Job on a new installation, and again before the next upgrade.
func TestBootstrapCommand_createsTheRolesOnceAndTheAppMigratesAsItsRole(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	ctx := context.Background()
	pool := testfx.NewEmpty(t)
	c := pool.Config().ConnConfig
	appDSN := dsnFor(c, AppRole, testAppPassword)
	env := map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": superDSN(pool), "SCHULKERN_DB_URL": appDSN}

	out, err := bootstrapRun(t, env)
	if err != nil || out != "schulkern bootstrap: version 0 → 2.\n" {
		t.Fatalf("first run: %q, %v", out, err)
	}
	var owner string
	var auditLogin bool
	if err := pool.QueryRow(ctx, `
		SELECT pg_get_userbyid(d.datdba), (SELECT rolcanlogin FROM pg_roles WHERE rolname = $1)
		FROM pg_database d WHERE d.datname = current_database()`, AuditOwnerRole).Scan(&owner, &auditLogin); err != nil {
		t.Fatal(err)
	}
	if owner != AppRole || auditLogin {
		t.Fatalf("database owner %s, %s may sign in: %v", owner, AuditOwnerRole, auditLogin)
	}

	// Again, as before every upgrade: nothing changes.
	out, err = bootstrapRun(t, env)
	if err != nil || out != "schulkern bootstrap: version 2 is current; the roles are in place.\n" {
		t.Fatalf("second run: %q, %v", out, err)
	}
	var versions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM bootstrap.versions`).Scan(&versions); err != nil || versions != 2 {
		t.Fatalf("recorded versions: %d, %v", versions, err)
	}
	if strings.Contains(out, testAppPassword) {
		t.Fatal("the output shows the password")
	}

	// The app signs in with its own DSN and migrates the empty database (extensions included), and
	// it has no right on the bootstrap record.
	appCfg, err := pgx.ParseConfig(appDSN)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ConnectConfig(ctx, appCfg)
	if err != nil {
		t.Fatalf("the app cannot sign in: %v", err)
	}
	defer conn.Close(ctx)
	if n, err := migrate.Apply(ctx, conn, migrations.FS, testfx.FixtureStart()); err != nil || n == 0 {
		t.Fatalf("migrations as %s: %d, %v", AppRole, n, err)
	}
	if _, err := conn.Exec(ctx, `DELETE FROM bootstrap.versions`); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("the app on the bootstrap record: %v", err)
	}
}

// The Secret's mistakes an operator makes: the Job names them and changes nothing.
func TestBootstrapCommand_refusesAWrongSecret(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	pool := testfx.NewEmpty(t)
	c := pool.Config().ConnConfig
	super := superDSN(pool)
	other := c.Copy()
	other.Database = "schulkern_andere"
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"no superuser DSN", map[string]string{"SCHULKERN_DB_URL": dsnFor(c, AppRole, testAppPassword)}, "SCHULKERN_BOOTSTRAP_DB_URL (the superuser's DSN) is required"},
		{"no app DSN", map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": super}, "SCHULKERN_DB_URL (the app's DSN) is required"},
		{"the app DSN signs in as the superuser", map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": super, "SCHULKERN_DB_URL": super}, "SCHULKERN_DB_URL must sign in as schulkern_app"},
		{"the app DSN in both", map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": dsnFor(c, AppRole, testAppPassword), "SCHULKERN_DB_URL": dsnFor(c, AppRole, testAppPassword)}, "must be the superuser's DSN"},
		{"two databases", map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": super, "SCHULKERN_DB_URL": dsnFor(other, AppRole, testAppPassword)}, "must name the same database"},
		{"a DSN that is none", map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": "postgres://u:hunter2@[::1", "SCHULKERN_DB_URL": super}, "SCHULKERN_BOOTSTRAP_DB_URL is not a valid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := bootstrapRun(t, tc.env)
			if err == nil || out != "" || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("bootstrap: %q, %v; want %q", out, err, tc.want)
			}
			if strings.Contains(err.Error(), testAppPassword) || strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("the error shows a password: %v", err)
			}
		})
	}
	var exists bool
	if err := pool.QueryRow(context.Background(), `SELECT to_regclass('bootstrap.versions') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatalf("a refused run wrote the record: %v, %v", exists, err)
	}
}

// Two schools on one server: the Job of the second waits until the first has set the roles, which belong to the server.
func TestBootstrapCommand_waitsForTheJobOfAnotherDatabase(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	ctx := context.Background()
	first, second := testfx.NewEmpty(t), testfx.NewEmpty(t)
	c := second.Config().ConnConfig
	env := map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": superDSN(second), "SCHULKERN_DB_URL": dsnFor(c, AppRole, testAppPassword)}

	tx, err := first.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := bootstrapRoles(ctx, tx, bootstrapTarget{database: first.Config().ConnConfig.Database, appPassword: testAppPassword}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := bootstrapRun(t, env)
		done <- err
	}()
	testfx.Eventually(t, "the second Job waits for the first", func() bool {
		var waits bool
		err := first.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = $1 AND wait_event_type = 'Lock')`, c.Database).Scan(&waits)
		return err == nil && waits
	})
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the Job of the second database: %v", err)
	}
}

// The password of the Secret changed: the next run applies it. Rolled back, because the other tests of this server sign in with the usual one.
func TestBootstrapRoles_aChangedPasswordApplies(t *testing.T) {
	// Serial: it locks the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	ctx := context.Background()
	pool := testfx.NewEmpty(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, password := range []string{testAppPassword, testAppPassword + "-neu"} {
		if err := bootstrapRoles(ctx, tx, bootstrapTarget{database: pool.Config().ConnConfig.Database, appPassword: password}); err != nil {
			t.Fatal(err)
		}
		var verifier string
		if err := tx.QueryRow(ctx, `SELECT rolpassword FROM pg_authid WHERE rolname = $1`, AppRole).Scan(&verifier); err != nil {
			t.Fatal(err)
		}
		if !scramMatches(t, verifier, password) {
			t.Errorf("the role does not have the password %q", password)
		}
	}
}

// scramMatches checks a password against what PostgreSQL stores: SCRAM-SHA-256$<rounds>:<salt>$<StoredKey>:<ServerKey>.
func scramMatches(t *testing.T, verifier, password string) bool {
	t.Helper()
	parts := strings.FieldsFunc(verifier, func(r rune) bool { return r == '$' || r == ':' })
	if len(parts) != 5 || parts[0] != "SCRAM-SHA-256" {
		t.Fatalf("no SCRAM verifier of five parts: %d", len(parts))
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	salt, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	salted, err := pbkdf2.Key(sha256.New, password, salt, rounds, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, salted)
	mac.Write([]byte("Client Key"))
	stored := sha256.Sum256(mac.Sum(nil))
	return base64.StdEncoding.EncodeToString(stored[:]) == parts[3]
}
