package app

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// appConn bootstraps an empty database and signs in as the app role, as an installation does.
func appConn(t *testing.T) (*pgx.Conn, string) {
	t.Helper()
	ctx := context.Background()
	pool := testfx.NewEmpty(t)
	appDSN := dsnFor(pool.Config().ConnConfig, AppRole, testAppPassword)
	if _, err := bootstrapRun(t, map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": superDSN(pool), "SCHULKERN_DB_URL": appDSN}); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgx.ParseConfig(appDSN)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn, appDSN
}

// The app's database role has INSERT only on the administrative audit trail (REQ-TECH-DB-010,
// UJ-17.E12; migration 0033): it writes and reads entries, and PostgreSQL refuses UPDATE, DELETE
// and TRUNCATE for lack of the right, before any trigger, on a school's database.
func TestAuditTrail_theAppRoleHasInsertOnly(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	ctx := context.Background()
	conn, _ := appConn(t)
	if _, err := migrate.Apply(ctx, conn, migrations.FS, testfx.FixtureStart()); err != nil {
		t.Fatal(err)
	}
	for privilege, want := range map[string]bool{"INSERT": true, "SELECT": true, "UPDATE": false, "DELETE": false, "TRUNCATE": false} {
		var has bool
		if err := conn.QueryRow(ctx, `SELECT has_table_privilege(current_user, 'admin_audit_log', $1)`, privilege).Scan(&has); err != nil {
			t.Fatal(err)
		}
		if has != want {
			t.Errorf("%s on admin_audit_log: %v, want %v", privilege, has, want)
		}
	}
	if err := audit.Append(ctx, conn, testfx.FixtureStart(), audit.Entry{Action: audit.PersonCreated, SubjectKind: audit.KindStudent,
		SubjectID: "00000000-0000-7000-8000-000000000003", Before: "a", After: "b"}); err != nil {
		t.Fatalf("the app appends: %v", err)
	}
	for _, q := range []string{
		`UPDATE admin_audit_log SET reason = 'anders'`,
		`UPDATE admin_audit_log SET before_value = NULL, after_value = NULL`,
		`DELETE FROM admin_audit_log`,
		`TRUNCATE admin_audit_log`,
	} {
		if _, err := conn.Exec(ctx, q); err == nil || !strings.Contains(err.Error(), "permission denied for table admin_audit_log") {
			t.Errorf("%s as the app role: %v", q, err)
		}
	}
	rows, err := audit.Recent(ctx, conn, 5)
	if err != nil || len(rows) != 1 || rows[0].Before != "a" || rows[0].After != "b" {
		t.Fatalf("the trail: %+v, %v", rows, err)
	}
}

// A demo instance's database is reset every night as the app role (`schulkern demo-reset`): it
// takes TRUNCATE back on its own database, also on an empty one that migration 0033 met before it
// was a demo, and only there (the trigger of 0029 refuses it anywhere else).
func TestAuditTrail_theDemoResetEmptiesItAsTheAppRole(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	ctx := context.Background()
	conn, appDSN := appConn(t)
	env := map[string]string{"SCHULKERN_ENV": "development", "SCHULKERN_DB_URL": appDSN, "SCHULKERN_BLOB_DIR": t.TempDir()}
	reset := func() {
		t.Helper()
		var out bytes.Buffer
		if err := DemoResetCommand(ctx, func(k string) string { return env[k] }, clocktest.NewFakeClock(testfx.FixtureStart()), nil, &out); err != nil {
			t.Fatalf("demo-reset as the app role: %v", err)
		}
	}
	reset()
	if err := audit.Append(ctx, conn, testfx.FixtureStart(), audit.Entry{Action: audit.PersonCreated, SubjectKind: audit.KindStudent,
		SubjectID: "00000000-0000-7000-8000-000000000004"}); err != nil {
		t.Fatal(err)
	}
	reset()
	if rows, err := audit.Recent(ctx, conn, 5); err != nil || len(rows) != 0 {
		t.Fatalf("the trail after the second reset: %d rows, %v", len(rows), err)
	}
	// Still no row change: UPDATE and DELETE stay refused on the demo's database too.
	if _, err := conn.Exec(ctx, `DELETE FROM admin_audit_log`); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("DELETE on the demo's database: %v", err)
	}
}
