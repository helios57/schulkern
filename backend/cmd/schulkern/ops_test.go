package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/app"
	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The operations steps of UJ-12 in slice K8, on the release binary as the cluster runs it: serve,
// bootstrap, init, backup, restore and restore-test as processes with their environment, against
// PostgreSQL 18 and the shared Mailpit. pg_dump and pg_restore come from the toolchain image (the
// cluster's job pods use the PostgreSQL image's). The cluster itself is rehearsed by ci/rehearsal.sh.

// The app role is a role of the whole test server; every test gives it this password.
const appPassword = "app-password-for-tests-only"

// mailpit returns the SMTP host and port and the API of the shared Mailpit.
func mailpit(t *testing.T) (host, port, api string) {
	t.Helper()
	addr, api := os.Getenv(testfx.EnvSMTPAddr), os.Getenv(testfx.EnvMailpitURL)
	if addr == "" || api == "" {
		t.Fatal("SCHULKERN_TEST_SMTP_ADDR and SCHULKERN_TEST_MAILPIT_URL are not set; run the tests through ci/gates.sh or ci/dev.sh")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	return host, port, api
}

// tag is unique to one test: it goes into every address the test reads in Mailpit, which is
// shared and never cleared; the test takes its own mail away at its end.
func tag(t *testing.T) string {
	t.Helper()
	var b [6]byte
	_, _ = rand.Read(b[:])
	own := "t" + hex.EncodeToString(b[:])
	t.Cleanup(func() {
		if err := testfx.ForgetMail(os.Getenv(testfx.EnvMailpitURL), own); err != nil {
			t.Log(err)
		}
	})
	return own
}

// tagged is "<local>+<tag>@<domain>".
func tagged(address, tag string) string {
	local, domain, _ := strings.Cut(address, "@")
	return local + "+" + tag + "@" + domain
}

// retag gives every seeded account of a clone the test's tag, so its mail is the test's own.
func retag(t *testing.T, pool *pgxpool.Pool, tag string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE users SET email = split_part(email::text, '@', 1) || '+' || $1 || '@' || split_part(email::text, '@', 2)`, tag); err != nil {
		t.Fatal(err)
	}
}

// devEnv is the Secret of an installation in development (http on loopback, mail to Mailpit).
func devEnv(t *testing.T, db, operator string) map[string]string {
	t.Helper()
	host, port, _ := mailpit(t)
	addr := freeAddr(t)
	return map[string]string{
		"SCHULKERN_ENV":            "development",
		"SCHULKERN_BASE_URL":       "http://" + addr,
		"SCHULKERN_LISTEN_ADDR":    addr,
		"SCHULKERN_DB_URL":         db,
		"SCHULKERN_BLOB_DIR":       t.TempDir(),
		"SCHULKERN_BACKUP_DIR":     t.TempDir(),
		"SCHULKERN_FIELD_KEYS":     fieldKeys,
		"SCHULKERN_OPERATOR_EMAIL": operator,
		"SMTP_HOST":                host,
		"SMTP_PORT":                port,
		"SMTP_FROM":                "schule@demo.schulkern.test",
		// pg_dump and pg_restore are found on the PATH, as in the PostgreSQL image.
		"PATH": os.Getenv("PATH"),
	}
}

// server is a running `schulkern serve`.
type server struct {
	t      *testing.T
	env    map[string]string
	client *testfx.Client
	exited chan struct{}
	result result
	cmd    interface{ Signal(os.Signal) error }
}

// runServer starts the binary and waits for /readyz; the test's end stops it (SIGTERM, exit 0).
func runServer(t *testing.T, bin string, env map[string]string) *server {
	t.Helper()
	s := startServe(t, bin, env)
	s.waitReady()
	return s
}

// startServe starts the binary without waiting for it.
func startServe(t *testing.T, bin string, env map[string]string) *server {
	t.Helper()
	_, _, api := mailpit(t)
	cmd := startSchulkern(t, bin, env, "serve")
	s := &server{t: t, env: env, exited: make(chan struct{}), cmd: cmd.Process}
	go func() { _ = cmd.Wait(); s.result = collect(cmd); close(s.exited) }()
	s.client = testfx.NewClient(t, "http://"+env["SCHULKERN_LISTEN_ADDR"], env["SCHULKERN_BASE_URL"], api)
	t.Cleanup(func() { s.stop() })
	return s
}

// waitReady waits until /readyz answers 200; a process that ended fails the test.
func (s *server) waitReady() {
	s.t.Helper()
	testfx.EventuallyWithin(s.t, 30*time.Second, "the installation is ready", func() bool {
		select {
		case <-s.exited:
			s.t.Fatalf("serve ended: exit code %d; output:\n%s", s.result.code, s.result.output())
		default:
		}
		return s.client.Status("/readyz") == http.StatusOK
	})
}

// stop ends the process with SIGTERM and fails the test unless it exits with 0.
func (s *server) stop() result {
	select {
	case <-s.exited:
		return s.result
	default:
	}
	s.client.HTTP.CloseIdleConnections()
	if err := s.cmd.Signal(syscall.SIGTERM); err != nil {
		s.t.Fatal(err)
	}
	<-s.exited
	if s.result.code != 0 {
		s.t.Errorf("serve exited with %d; output:\n%s", s.result.code, s.result.output())
	}
	return s.result
}

// count runs a count(*) query.
func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// noPersonalData fails when an output names a person, an address or the school.
func noPersonalData(t *testing.T, outputs ...result) {
	t.Helper()
	for _, r := range outputs {
		for _, p := range seed.People() {
			for _, personal := range []string{p.FirstName, p.LastName, "@example.ch", "@demo.schulkern.test", "Spiel-Schule", appPassword} {
				if strings.Contains(r.output(), personal) {
					t.Fatalf("the output shows %q:\n%s", personal, r.output())
				}
			}
		}
	}
}

// @UJ-12.S1
func TestInstall_bootstrapInitAndTheFirstSignIn(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	bin := build(t)
	pool := testfx.NewEmpty(t)
	c := pool.Config().ConnConfig
	appCfg := c.Copy()
	appCfg.User, appCfg.Password = app.AppRole, appPassword
	appDSN := testfx.DSN(appCfg)
	mine := tag(t)
	admin := tagged("admin@demo.schulkern.test", mine)
	operator := tagged("betrieb@demo.schulkern.test", mine)

	// The bootstrap Job creates the roles; run again (before every upgrade) it changes nothing.
	jobEnv := map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": dsn(t, pool), "SCHULKERN_DB_URL": appDSN}
	first := schulkern(t, bin, jobEnv, "bootstrap")
	again := schulkern(t, bin, jobEnv, "bootstrap")
	if first.code != 0 || first.stdout != "schulkern bootstrap: version 0 → 2.\n" ||
		again.code != 0 || again.stdout != "schulkern bootstrap: version 2 is current; the roles are in place.\n" {
		t.Fatalf("bootstrap: %d %q, again %d %q\n%s%s", first.code, first.output(), again.code, again.output(), first.stderr, again.stderr)
	}
	var owner string
	if err := pool.QueryRow(context.Background(), `SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database()`).Scan(&owner); err != nil || owner != app.AppRole {
		t.Fatalf("database owner %q, %v", owner, err)
	}

	// Without the field keys a production Secret does not start.
	prod := productionEnv(t, appDSN)
	prod["SCHULKERN_FIELD_KEYS"] = ""
	refused := schulkern(t, bin, prod, "serve")
	if refused.code != 1 || !strings.Contains(refused.stderr, "SCHULKERN_FIELD_KEYS is required in production") {
		t.Fatalf("serve without the field keys: %d\n%s", refused.code, refused.output())
	}

	// The one-off init Job, as the app role.
	initRun := schulkern(t, bin, map[string]string{"SCHULKERN_DB_URL": appDSN}, "init", "--school-name", "Spiel-Schule", "--admin-email", admin)
	if initRun.code != 0 || !strings.Contains(initRun.stdout, "the installation is initialised") {
		t.Fatalf("init: %d\n%s", initRun.code, initRun.output())
	}

	// The installation starts as the app role and mails the first admin her invitation.
	s := runServer(t, bin, devEnv(t, appDSN, operator))
	var invitation []testfx.MailpitMessage
	testfx.EventuallyWithin(t, 30*time.Second, "the invitation is in Mailpit", func() bool {
		invitation = s.client.MailTo(admin)
		return len(invitation) == 1
	})
	cookies := s.client.Confirm(s.client.MailText(invitation[0].ID))
	if state := s.client.SessionState(cookies); state != "MFA_SETUP_REQUIRED" {
		t.Fatalf("the first admin signs in to %q", state)
	}
	s.client.SetUpSecondFactor(cookies)
	if state := s.client.SessionState(cookies); state != "FULL" {
		t.Fatalf("after the second factor: %q", state)
	}
	// The operator has no app account: the first admin is the only one.
	if n := count(t, pool, `SELECT count(*) FROM users`); n != 1 {
		t.Fatalf("%d accounts after init, want the first admin only", n)
	}
	stopped := s.stop()
	noPersonalData(t, first, again, refused, initRun, stopped)
	for _, r := range []result{initRun, stopped} {
		if strings.Contains(r.output(), mine) {
			t.Fatalf("an output names an address:\n%s", r.output())
		}
	}
}

// putBlob stores a file in a blob directory the way internal/core/blob does, and returns its key.
func putBlob(t *testing.T, dir string, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	key := hex.EncodeToString(sum[:])
	if err := os.MkdirAll(filepath.Join(dir, key[:2]), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, key[:2], key), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return key
}

var backupLine = regexp.MustCompile(`^schulkern backup: ([0-9]{8}T[0-9]{6}): ([0-9]+) tables, ([0-9]+) rows, ([0-9]+) blobs, [0-9]+ bytes; 1 backups kept\.\n$`)

// @UJ-12.S4
func TestRestoreTest_theWeeklyJobRestoresTheNewestBackupAndMailsTheResult(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewPool(t)
	mine := tag(t)
	operator := tagged("betrieb@demo.schulkern.test", mine)
	env := devEnv(t, dsn(t, pool), operator)
	key := putBlob(t, env["SCHULKERN_BLOB_DIR"], []byte("ein Bild einer Rückmeldung"))
	appendLog(t, pool, 5)

	// The backup CronJob.
	b := schulkern(t, bin, env, "backup")
	m := backupLine.FindStringSubmatch(b.stdout)
	if b.code != 0 || m == nil || m[4] != "1" {
		t.Fatalf("backup: %d\n%s", b.code, b.output())
	}
	name := m[1]
	if _, err := os.Stat(filepath.Join(env["SCHULKERN_BACKUP_DIR"], "blobs", key[:2], key)); err != nil {
		t.Fatalf("the blob is not in the backup: %v", err)
	}

	// The weekly restore test, with the superuser's DSN for its scratch database.
	jobEnv := map[string]string{"SCHULKERN_DB_URL": env["SCHULKERN_DB_URL"], "SCHULKERN_BACKUP_DIR": env["SCHULKERN_BACKUP_DIR"], "SCHULKERN_BOOTSTRAP_DB_URL": dsn(t, pool), "PATH": env["PATH"]}
	r := schulkern(t, bin, jobEnv, "restore-test")
	if r.code != 0 || !strings.Contains(r.stdout, "schulkern restore-test: "+name+" restored in ") ||
		!strings.Contains(r.stdout, m[2]+" tables, "+m[3]+" rows (counts match), 1 blobs (hashes match); access log: 5 entries, chain VALID.") {
		t.Fatalf("restore-test: %d\n%s", r.code, r.output())
	}
	if n := count(t, pool, `SELECT count(*) FROM pg_database WHERE datname = current_database() || '_restore_test'`); n != 0 {
		t.Fatal("the scratch database was not dropped")
	}
	if n := count(t, pool, `SELECT count(*) FROM backup_runs WHERE kind = 'RESTORE_TEST' AND ok AND name = $1 AND finished_at - started_at < interval '30 minutes'`, name); n != 1 {
		t.Fatalf("recorded restore tests: %d", n)
	}

	// The backup of a chain that was changed in the database fails the restore test: the copy off-site has the older original.
	if _, err := pool.Exec(context.Background(), `UPDATE audit.entries SET purpose = 'PROFILE' WHERE entry_no = 4`); err != nil {
		t.Fatal(err)
	}
	if bad := schulkern(t, bin, env, "backup", "--tag", "changed"); bad.code != 0 {
		t.Fatalf("backup of a changed log: %d\n%s", bad.code, bad.output())
	}
	changed := schulkern(t, bin, jobEnv, "restore-test")
	if changed.code != 1 || !strings.Contains(changed.stderr, "restore-test failed (audit_chain): access log: chain BROKEN; changed: 4; 4 entries fit") {
		t.Fatalf("restore-test of a changed log: %d\n%s", changed.code, changed.output())
	}
	if raw, err := os.ReadFile(filepath.Join(env["SCHULKERN_BACKUP_DIR"], name, "audit.jsonl")); err != nil || strings.Count(string(raw), `"ACCESS_LOG"`) != 5 {
		t.Fatalf("the earlier backup holds the original: %v\n%s", err, raw)
	}

	// A blob that rots in the backup volume fails the next restore test.
	if err := os.WriteFile(filepath.Join(env["SCHULKERN_BACKUP_DIR"], "blobs", key[:2], key), []byte("verdorben"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := schulkern(t, bin, jobEnv, "restore-test")
	if broken.code != 1 || !strings.Contains(broken.stderr, "restore-test failed (blobs)") {
		t.Fatalf("restore-test with a rotten blob: %d\n%s", broken.code, broken.output())
	}

	// The running installation mails both results to the operator, and no backup-age alert: the
	// backup is fresh.
	s := runServer(t, bin, env)
	var mails []testfx.MailpitMessage
	testfx.EventuallyWithin(t, 30*time.Second, "every result and the alarm are mailed", func() bool {
		mails = s.client.MailTo(operator)
		return len(mails) >= 4
	})
	subjects := map[string]string{}
	for _, mail := range mails {
		subjects[mail.Subject] += s.client.MailText(mail.ID)
	}
	if len(mails) != 4 || !strings.Contains(subjects["Schulkern restore test: failed"], "class: audit_chain") || !strings.Contains(subjects["Schulkern alert: AuditChainBroken"], "log: 4.") || !strings.Contains(subjects["Schulkern restore test: passed"], "restored the backup "+name) ||
		!strings.Contains(subjects["Schulkern restore test: failed"], "class: blobs") {
		t.Fatalf("operator mail: %v", subjects)
	}
	testfx.Eventually(t, "the results are marked as reported", func() bool {
		return count(t, pool, `SELECT count(*) FROM backup_runs WHERE kind = 'RESTORE_TEST' AND reported_at IS NULL`) == 0
	})
	if n := count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = $1`, app.JobBackupAgeAlert); n != 0 {
		t.Fatalf("%d backup-age alerts for a fresh backup", n)
	}
	noPersonalData(t, b, r, changed, broken, s.stop())
}

// appendLog writes n entries into the access log.
func appendLog(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `SELECT audit.append($1, NULL, 'SYSTEM', NULL, 'READ', NULL, '{access_log}', 'ACCESS_LOG', NULL, NULL) FROM generate_series(1, $2::integer)`,
		clock.SystemClock{}.Now(), n); err != nil {
		t.Fatal(err)
	}
}

// The app's role writes and reads the access log only through the five functions the audit owner granted (ADR-08), and the operator checks the
// chain with a command of its own.
//
// @UJ-12.E4
func TestAccessLog_theAppRoleOnlyAppends(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	ctx := context.Background()
	bin := build(t)
	pool := testfx.NewEmpty(t)
	c := pool.Config().ConnConfig.Copy()
	c.User, c.Password = app.AppRole, appPassword
	env := map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": dsn(t, pool), "SCHULKERN_DB_URL": testfx.DSN(c)}
	if r := schulkern(t, bin, env, "check-access-log"); r.code != 1 || !strings.Contains(r.stderr, "cannot be reached") && !strings.Contains(r.stderr, "a new installation runs `schulkern bootstrap`") {
		t.Fatalf("a check before bootstrap: %d\n%s", r.code, r.output())
	}
	for _, args := range [][]string{{"bootstrap"}, {"init", "--school-name", "Spiel-Schule", "--admin-email", "admin@demo.schulkern.test"}} {
		if r := schulkern(t, bin, env, args...); r.code != 0 {
			t.Fatalf("%s: %d\n%s", args[0], r.code, r.output())
		}
	}
	conn, err := pgx.ConnectConfig(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	now := clock.SystemClock{}.Now()
	for name, sql := range map[string]string{
		"append": `SELECT audit.append($1, NULL, 'SYSTEM', NULL, 'READ', NULL, '{access_log}', 'ACCESS_LOG', NULL, NULL)`,
		"prune":  `SELECT audit.prune($1, $1::timestamptz - interval '2 years')`,
	} {
		if _, err := conn.Exec(ctx, sql, now); err != nil {
			t.Errorf("%s as %s: %v", name, app.AppRole, err)
		}
	}
	for name, sql := range map[string]string{
		"read_for_dpo": `SELECT count(*) FROM audit.read_for_dpo('2026-12-01 08:00+01', uuidv7(), NULL, NULL, NULL, NULL, NULL, NULL)`,
		"verify_chain": `SELECT checked FROM audit.verify_chain(NULL, NULL, NULL)`, "export_since": `SELECT count(*) FROM audit.export_since(0)`,
	} {
		var n int64
		if err := conn.QueryRow(ctx, sql).Scan(&n); err != nil || n == 0 {
			t.Errorf("%s as %s: %d, %v", name, app.AppRole, n, err)
		}
	}
	for _, sql := range []string{
		`UPDATE audit.entries SET purpose = 'PROFILE'`, `DELETE FROM audit.entries`, `TRUNCATE audit.entries`, `INSERT INTO audit.entries SELECT * FROM audit.entries`,
		`SELECT count(*) FROM audit.entries`, `UPDATE audit.head SET last_no = 0`, `UPDATE audit.checkpoint SET last_no = 9`, `SELECT last_no FROM audit.head`, `SELECT audit.part('x')`, `SELECT audit.hash_of('x', NULL)`, `SELECT audit.database_time()`,
		`SELECT audit.settle(NULL, 'x', 'y', NULL, NULL, NULL)`,
		`CREATE TABLE audit.x (y integer)`, `ALTER TABLE audit.entries DISABLE TRIGGER ALL`, `SET ROLE schulkern_audit_owner`, `DROP SCHEMA audit CASCADE`,
		`CREATE OR REPLACE FUNCTION audit.part(value text) RETURNS text LANGUAGE sql AS 'SELECT value'`, `GRANT ALL ON audit.entries TO schulkern_app`,
	} {
		_, err := conn.Exec(ctx, sql)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" { // insufficient_privilege: "permission denied" or "must be owner"
			t.Errorf("%s as %s: %v, want permission denied", sql, app.AppRole, err)
		}
	}

	good := schulkern(t, bin, env, "check-access-log")
	if good.code != 0 || !strings.HasPrefix(good.stdout, "schulkern check-access-log: access log: ") || !strings.HasSuffix(good.stdout, " entries, chain VALID.\n") {
		t.Fatalf("the operator's check: %d\n%s", good.code, good.output())
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit.entries WHERE entry_no = 1`); err != nil {
		t.Fatal(err)
	}
	bad := schulkern(t, bin, env, "check-access-log")
	if bad.code != 1 || !strings.Contains(bad.stderr, "chain BROKEN; missing: 1; ") {
		t.Fatalf("a removed entry: %d\n%s", bad.code, bad.output())
	}
	if n := count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = 'ops.security_alert'`); n != 1 {
		t.Errorf("%d alarms, want 1", n)
	}
	// The operator closes the incident as superuser: an entry says who and why, and the check is whole again.
	noSuper := map[string]string{"SCHULKERN_DB_URL": env["SCHULKERN_DB_URL"]}
	settle := []string{"settle-access-log", "--by", "Betrieb", "--reason", "Ein Test hat den Eintrag entfernt"}
	if r := schulkern(t, bin, noSuper, settle...); r.code != 1 || !strings.Contains(r.stderr, "SCHULKERN_BOOTSTRAP_DB_URL (the superuser's DSN) is required") {
		t.Errorf("settling as %s: %d\n%s", app.AppRole, r.code, r.output())
	}
	settled := schulkern(t, bin, env, settle...)
	if settled.code != 0 || !strings.Contains(settled.stdout, "1 breaks closed, entry ") || !strings.HasSuffix(settled.stdout, "chain VALID.\n") {
		t.Fatalf("settling: %d\n%s", settled.code, settled.output())
	}
	if n := count(t, pool, `SELECT count(*) FROM audit.entries WHERE purpose = 'CHAIN_SETTLED' AND actor_role = 'OPERATOR' AND reason = '1: Betrieb: Ein Test hat den Eintrag entfernt'`); n != 1 {
		t.Errorf("%d entries about it, want 1", n)
	}
	if r := schulkern(t, bin, env, settle...); r.code != 1 || !strings.Contains(r.stderr, "the chain is whole") {
		t.Errorf("settling a whole chain: %d\n%s", r.code, r.output())
	}
	if r := schulkern(t, bin, env, "settle-access-log", "--by", "Betrieb"); r.code != 1 || !strings.Contains(r.stderr, app.SettleAccessLogUsage) {
		t.Errorf("settling without a reason: %d\n%s", r.code, r.output())
	}
	if r := schulkern(t, bin, env, "check-access-log", "now"); r.code != 1 || !strings.Contains(r.stderr, app.CheckAccessLogUsage) {
		t.Errorf("an argument: %d\n%s", r.code, r.output())
	}
	noPersonalData(t, good, bad)
}

// @UJ-12.E5
func TestBackupAge_twoFailedNightsAlertTheOperatorOnce(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewPool(t)
	mine := tag(t)
	operator := tagged("betrieb@demo.schulkern.test", mine)
	env := devEnv(t, dsn(t, pool), operator)

	good := schulkern(t, bin, env, "backup")
	if good.code != 0 {
		t.Fatalf("backup: %d\n%s", good.code, good.output())
	}
	m := backupLine.FindStringSubmatch(good.stdout)
	if m == nil {
		t.Fatalf("backup: %q", good.stdout)
	}
	kept := m[1]

	// Two nights the backup volume is not writable (here: the path runs through a file).
	broken := maps(env)
	notADir := filepath.Join(t.TempDir(), "volume")
	if err := os.WriteFile(notADir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	broken["SCHULKERN_BACKUP_DIR"] = filepath.Join(notADir, "backups")
	for night := range 2 {
		r := schulkern(t, bin, broken, "backup")
		if r.code != 1 || !strings.Contains(r.stderr, "backup failed (backup_dir)") || !strings.Contains(r.stderr, "earlier backups are kept") {
			t.Fatalf("night %d: %d\n%s", night+1, r.code, r.output())
		}
	}
	if n := count(t, pool, `SELECT count(*) FROM backup_runs WHERE kind = 'BACKUP' AND NOT ok AND error_class = 'backup_dir'`); n != 2 {
		t.Fatalf("recorded failures: %d", n)
	}
	// The good backup was 27 hours before now: the record says so (the time of the release binary is
	// the real one, so the record moves instead of the clock).
	if _, err := pool.Exec(context.Background(), `UPDATE backup_runs SET started_at = started_at - interval '27 hours', finished_at = finished_at - interval '27 hours' WHERE ok`); err != nil {
		t.Fatal(err)
	}

	s := runServer(t, bin, env)
	var alerts []testfx.MailpitMessage
	testfx.EventuallyWithin(t, 30*time.Second, "the alert is mailed", func() bool {
		alerts = s.client.MailTo(operator)
		return len(alerts) > 0
	})
	text := s.client.MailText(alerts[0].ID)
	if len(alerts) != 1 || alerts[0].Subject != "Schulkern alert: no backup for more than 26 hours" || !strings.Contains(text, "the newest successful backup finished") {
		t.Fatalf("alerts: %+v\n%s", alerts, text)
	}
	s.stop()
	// A restart (the next look of the watchdog) sends no second alert for the same backup.
	s = runServer(t, bin, env)
	if n := count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = $1`, app.JobBackupAgeAlert); n != 1 {
		t.Fatalf("%d alert jobs, want 1", n)
	}
	if got := len(s.client.MailTo(operator)); got != 1 {
		t.Fatalf("%d alerts after the restart, want 1", got)
	}
	// The earlier backup is kept.
	if _, err := os.Stat(filepath.Join(env["SCHULKERN_BACKUP_DIR"], kept, "manifest.json")); err != nil {
		t.Fatalf("the earlier backup is gone: %v", err)
	}
	noPersonalData(t, good, s.stop())
}

func maps(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// proxy forwards TCP connections to PostgreSQL and can cut them all: the database becomes
// unreachable for the installation, as when its pod restarts or the network breaks.
type proxy struct {
	ln              net.Listener
	network, target string
	mu              sync.Mutex
	down            bool
	conns           map[net.Conn]struct{}
	wg              sync.WaitGroup
}

func newProxy(t *testing.T, db *pgx.ConnConfig) *proxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{ln: ln, conns: map[net.Conn]struct{}{}}
	p.network, p.target = pgconn.NetworkAddress(db.Host, db.Port)
	p.wg.Add(1)
	go p.accept()
	t.Cleanup(func() {
		ln.Close()
		p.cut()
		p.wg.Wait()
	})
	return p
}

func (p *proxy) accept() {
	defer p.wg.Done()
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		if p.down {
			p.mu.Unlock()
			c.Close()
			continue
		}
		up, err := net.Dial(p.network, p.target)
		if err != nil {
			p.mu.Unlock()
			c.Close()
			continue
		}
		p.conns[c], p.conns[up] = struct{}{}, struct{}{}
		p.mu.Unlock()
		p.wg.Add(2)
		go p.pipe(c, up)
		go p.pipe(up, c)
	}
}

func (p *proxy) pipe(dst, src net.Conn) {
	defer p.wg.Done()
	_, _ = io.Copy(dst, src)
	dst.Close()
	src.Close()
	p.mu.Lock()
	delete(p.conns, dst)
	delete(p.conns, src)
	p.mu.Unlock()
}

// cut closes every connection and refuses new ones until restore.
func (p *proxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = true
	for c := range p.conns {
		c.Close()
	}
}

func (p *proxy) restore() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = false
}

// @UJ-12.E2
func TestDatabaseOutage_readyzFailsAndTheClientResumesWithoutADoubleCommand(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewPool(t)
	mine := tag(t)
	retag(t, pool, mine)
	c := pool.Config().ConnConfig
	p := newProxy(t, c)
	through := c.Copy()
	through.Host, through.Port = "127.0.0.1", uint16(p.ln.Addr().(*net.TCPAddr).Port)
	s := runServer(t, bin, devEnv(t, testfx.DSN(through), tagged("betrieb@demo.schulkern.test", mine)))

	// UP-01 is connected and listens for her live updates.
	cookies := s.client.FullSession(tagged(seed.Mirjam.Email, mine))
	rpc := s.client.Socket(cookies)
	stream := testfx.Subscribe(t, rpc)
	sendRPC := s.client.Socket(cookies)

	// The database becomes unreachable: /readyz fails, the process stays alive.
	p.cut()
	testfx.Eventually(t, "/readyz fails", func() bool { return s.client.Status("/readyz") == http.StatusServiceUnavailable })
	if code := s.client.Status("/healthz"); code != http.StatusOK {
		t.Fatalf("/healthz during the outage: %d", code)
	}
	// Her note cannot be saved now: the command fails as a whole.
	note := "Die Seite war kurz weg (" + mine + ")"
	if code, _, _ := testfx.SendFeedback(t, sendRPC, note); code == 0 {
		t.Fatal("a command succeeded while the database was unreachable")
	}

	// The database is back: /readyz turns green by itself, the retry is applied once and the
	// open stream delivers its event without a new connection.
	p.restore()
	testfx.EventuallyWithin(t, 30*time.Second, "/readyz is green again", func() bool { return s.client.Status("/readyz") == http.StatusOK })
	testfx.EventuallyWithin(t, 40*time.Second, "the relay leads again", func() bool { return leaders(t, pool) == 1 })
	code, msg, item := testfx.SendFeedback(t, sendRPC, note)
	if code != 0 {
		t.Fatalf("the retry: %d %s", code, msg)
	}
	got := testfx.NextEvents(t, rpc, stream)
	if len(got) != 1 || got[0].EntityId != item.Id {
		t.Fatalf("live events after the outage: %+v", got)
	}
	if n := count(t, pool, `SELECT count(*) FROM feedback_items WHERE note = $1`, note); n != 1 {
		t.Fatalf("%d feedback items for one note, want 1", n)
	}
	noPersonalData(t, s.stop())
}

// leaders counts the sessions that hold the relay's leader lock on the pool's database.
func leaders(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	return count(t, pool, `
		SELECT count(*) FROM pg_locks
		WHERE locktype = 'advisory' AND granted AND objsubid = 1
		  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
		  AND ((classid::bigint << 32) | objid::bigint) = $1`, events.LeaderLock)
}

// appendEvents commits n events from as many writers at once as the installation's features would.
func appendEvents(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
				var id string
				if err := tx.QueryRow(context.Background(), `SELECT uuidv7()::text`).Scan(&id); err != nil {
					return err
				}
				return events.Append(context.Background(), tx, clock.SystemClock{}.Now(), events.New{
					Scopes: []string{events.ScopeSchool}, Type: "schulkern.test.v1.Rehearsal", EntityID: id, RowVersion: int64(i + 1)})
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// stampedOnce waits until every event is stamped and checks that the numbers run 1..n without a
// gap or a double.
func stampedOnce(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	testfx.EventuallyWithin(t, 30*time.Second, "every event is stamped", func() bool {
		return count(t, pool, `SELECT count(*) FROM domain_events WHERE published_seq IS NULL`) == 0
	})
	if got := count(t, pool, `SELECT count(DISTINCT published_seq) FROM domain_events WHERE published_seq BETWEEN 1 AND $1`, n); got != n ||
		count(t, pool, `SELECT count(*) FROM domain_events`) != n || count(t, pool, `SELECT last_seq FROM outbox_cursor`) != n {
		t.Fatalf("published_seq is not 1..%d once each (%d distinct)", n, got)
	}
}

// @UJ-12.E6
func TestSecondInstance_oneMigrationLockOneRelayLeaderNoDoubleJob(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewEmpty(t)
	mine := tag(t)
	admin := tagged("admin@demo.schulkern.test", mine)
	db := dsn(t, pool)
	operator := tagged("betrieb@demo.schulkern.test", mine)

	// Two instances start at once on the empty database: both migrate, under one lock.
	envA, envB := devEnv(t, db, operator), devEnv(t, db, operator)
	envB["SCHULKERN_BLOB_DIR"] = envA["SCHULKERN_BLOB_DIR"]
	a, b := startServe(t, bin, envA), startServe(t, bin, envB)
	a.waitReady()
	b.waitReady()
	migrations := count(t, pool, `SELECT count(*) FROM schema_migrations`)
	if migrations == 0 || count(t, pool, `SELECT count(DISTINCT version) FROM schema_migrations`) != migrations {
		t.Fatalf("schema_migrations: %d rows", migrations)
	}
	testfx.Eventually(t, "one relay leader", func() bool { return leaders(t, pool) == 1 })

	// Events from many writers: stamped once each, in one sequence.
	appendEvents(t, pool, 100)
	stampedOnce(t, pool, 100)

	// Jobs: the invitation init queues and two more sign-in links, one through each instance, are
	// each run once (claimed once: one attempt) and mailed once; the watchdog of this hour is one job.
	initRun := schulkern(t, bin, map[string]string{"SCHULKERN_DB_URL": db}, "init", "--school-name", "Spiel-Schule", "--admin-email", admin)
	if initRun.code != 0 {
		t.Fatalf("init: %d\n%s", initRun.code, initRun.output())
	}
	for _, s := range []*server{a, b} {
		res := s.client.Post("/auth/magic-link", `{"email":"`+admin+`"}`, nil)
		res.Body.Close()
	}
	testfx.EventuallyWithin(t, 30*time.Second, "three links are mailed", func() bool {
		return count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = 'auth.magic_link' AND status = 'DONE'`) == 3
	})
	if n := count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = 'auth.magic_link' AND attempts <> 1`); n != 0 {
		t.Fatalf("%d sign-in link jobs ran more than once", n)
	}
	if got := len(a.client.MailTo(admin)); got != 3 {
		t.Fatalf("%d mails for three links", got)
	}
	if n := count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND run_at <= $2`, app.JobWatchdog, clock.SystemClock{}.Now()); n != 1 {
		t.Fatalf("%d watchdog runs this hour, want 1", n)
	}

	// The leader stops (whichever it is, both are stopped in turn): the other one takes over and
	// stamps what was committed meanwhile.
	a.stop()
	appendEvents(t, pool, 10)
	stampedOnce(t, pool, 110)
	a = runServer(t, bin, envA)
	b.stop()
	appendEvents(t, pool, 10)
	stampedOnce(t, pool, 120)
	if leaders(t, pool) != 1 {
		t.Fatal("no single relay leader after the hand-over")
	}
	noPersonalData(t, initRun, a.stop())
}

// The K6 review's case: a backup as the app role (the schema bootstrap is the superuser's and is
// left out), restored into a new database that bootstrap prepared; bootstrap on the restored
// database sets the owner and the app password of the Secret again.
func TestBackupAndRestore_asTheAppRoleIntoANewDatabase(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	ctx := context.Background()
	bin := build(t)
	mine := tag(t)
	admin := tagged("admin@demo.schulkern.test", mine)
	appDSN := func(pool *pgxpool.Pool, password string) string {
		c := pool.Config().ConnConfig.Copy()
		c.User, c.Password = app.AppRole, password
		return testfx.DSN(c)
	}
	bootstrap := func(pool *pgxpool.Pool, password string) result {
		t.Helper()
		r := schulkern(t, bin, map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": dsn(t, pool), "SCHULKERN_DB_URL": appDSN(pool, password)}, "bootstrap")
		if r.code != 0 {
			t.Fatalf("bootstrap: %d\n%s", r.code, r.output())
		}
		return r
	}
	verifier := func(pool *pgxpool.Pool) string {
		var v string
		if err := pool.QueryRow(ctx, `SELECT coalesce(rolpassword, '') FROM pg_authid WHERE rolname = $1`, app.AppRole).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	from := testfx.NewEmpty(t)
	bootstrap(from, appPassword)
	env := devEnv(t, appDSN(from, appPassword), tagged("betrieb@demo.schulkern.test", mine))
	if r := schulkern(t, bin, env, "init", "--school-name", "Spiel-Schule", "--admin-email", admin); r.code != 0 {
		t.Fatalf("init: %d\n%s", r.code, r.output())
	}
	putBlob(t, env["SCHULKERN_BLOB_DIR"], []byte("ein Logo"))
	appendLog(t, from, 4)
	backup := schulkern(t, bin, env, "backup", "--tag", "pre-upgrade")
	if backup.code != 0 || !strings.Contains(backup.stdout, "-pre-upgrade: ") {
		t.Fatalf("backup as %s: %d\n%s", app.AppRole, backup.code, backup.output())
	}

	// A new database on the same server, prepared by bootstrap, then restored as the app role.
	to := testfx.NewEmpty(t)
	bootstrap(to, appPassword)
	restored := maps(env)
	restored["SCHULKERN_DB_URL"] = appDSN(to, appPassword)
	restored["SCHULKERN_BLOB_DIR"] = t.TempDir()
	// The access log comes back only with the superuser's DSN; without it nothing is changed.
	if r := schulkern(t, bin, restored, "restore", "--by", "Reto Keller"); r.code != 1 || !strings.Contains(r.stderr, "SCHULKERN_BOOTSTRAP_DB_URL (the superuser's DSN) is required, because the backups hold an access log; nothing was changed") {
		t.Fatalf("restore without the superuser: %d\n%s", r.code, r.output())
	}
	restored["SCHULKERN_BOOTSTRAP_DB_URL"] = dsn(t, to)
	r := schulkern(t, bin, restored, "restore", "--by", "Reto Keller")
	if r.code != 0 || !strings.Contains(r.stdout, "(counts match), 1 blobs (hashes match); access log: 4 entries, chain VALID.") {
		t.Fatalf("restore: %d\n%s", r.code, r.output())
	}
	if n := count(t, to, `SELECT count(*) FROM audit.entries WHERE entry_no = 5 AND purpose = 'RESTORED' AND actor_role = 'OPERATOR' AND reason LIKE 'Reto Keller · %-pre-upgrade'`); n != 1 {
		t.Fatalf("%d entries about the restore, want 1", n)
	}
	delete(restored, "SCHULKERN_BOOTSTRAP_DB_URL")
	// The restored chain goes on: the app appends, and the whole is still one chain.
	appendLog(t, to, 1)
	if c := schulkern(t, bin, restored, "check-access-log"); c.code != 0 || !strings.Contains(c.stdout, "access log: 6 entries, chain VALID") {
		t.Fatalf("the chain goes on: %d\n%s", c.code, c.output())
	}
	// Somebody emptied the log before the backup: that is no empty log. The restore refuses until the operator says that she goes on without it.
	if _, err := from.Exec(ctx, `DELETE FROM audit.entries`); err != nil {
		t.Fatal(err)
	}
	if r := schulkern(t, bin, env, "backup", "--tag", "emptied"); r.code != 0 {
		t.Fatalf("backup of an emptied log: %d\n%s", r.code, r.output())
	}
	third := testfx.NewEmpty(t)
	bootstrap(third, appPassword)
	emptied := maps(restored)
	emptied["SCHULKERN_DB_URL"], emptied["SCHULKERN_BLOB_DIR"] = appDSN(third, appPassword), t.TempDir()
	emptied["SCHULKERN_BOOTSTRAP_DB_URL"] = dsn(t, third)
	if r := schulkern(t, bin, emptied, "import-catalog"); r.code != 1 || !strings.Contains(r.stderr, app.ImportCatalogUsage) {
		t.Fatalf("import-catalog without a file: %d\n%s", r.code, r.output())
	}
	if r := schulkern(t, bin, emptied, "restore"); r.code != 1 || !strings.Contains(r.stderr, app.RestoreUsage) {
		t.Fatalf("restore without a name: %d\n%s", r.code, r.output())
	}
	if r := schulkern(t, bin, emptied, "restore", "--by", "Reto Keller"); r.code != 1 || !strings.Contains(r.stderr, "-emptied: the access log was emptied: its last entry was number 4, and none is left") || !strings.Contains(r.stderr, "nothing was changed") {
		t.Fatalf("restore of an emptied log: %d\n%s", r.code, r.output())
	}
	if r := schulkern(t, bin, emptied, "restore", "--by", "Reto Keller", "--without-access-log"); r.code != 0 || !strings.Contains(r.stdout, "; the access log is empty.") {
		t.Fatalf("restore without the log: %d\n%s", r.code, r.output())
	}
	if n := count(t, third, `SELECT count(*) FROM audit.entries WHERE purpose = 'RESTORED' AND entry_no = 5 AND reason LIKE '%-emptied · 1–4'`); n != 1 {
		t.Errorf("%d entries about the restore without the log, want 1", n)
	}
	testEmptied := maps(env)
	testEmptied["SCHULKERN_BOOTSTRAP_DB_URL"] = dsn(t, from)
	if r := schulkern(t, bin, testEmptied, "restore-test"); r.code != 1 || !strings.Contains(r.stderr, "restore-test failed (audit_chain): the access log was emptied") {
		t.Fatalf("restore-test of an emptied log: %d\n%s", r.code, r.output())
	}
	// Somebody dropped the schema: the next backup says so and is refused in the same way; the log of the earlier one comes back into the running installation.
	if _, err := from.Exec(ctx, `INSERT INTO access_log_checks (at, entries, last_no) VALUES ('2026-01-01 03:30+01', 4, 9)`); err != nil {
		t.Fatal(err)
	}
	if _, err := from.Exec(ctx, `DROP SCHEMA audit CASCADE`); err != nil {
		t.Fatal(err)
	}
	if r := schulkern(t, bin, env, "backup", "--tag", "gone"); r.code != 0 {
		t.Fatalf("backup without the schema: %d\n%s", r.code, r.output())
	}
	if n := count(t, from, `SELECT count(*) FROM background_jobs WHERE kind = 'ops.security_alert' AND convert_from(payload, 'UTF8') LIKE 'AuditLogMissing%'`); n != 1 {
		t.Errorf("%d alarms about the missing log, want 1", n)
	}
	fourth := testfx.NewEmpty(t)
	bootstrap(fourth, appPassword)
	gone := maps(restored)
	gone["SCHULKERN_DB_URL"], gone["SCHULKERN_BLOB_DIR"] = appDSN(fourth, appPassword), t.TempDir()
	if r := schulkern(t, bin, gone, "restore", "--by", "Reto Keller"); r.code != 1 || !strings.Contains(r.stderr, "-gone: the access log was gone when it was made") {
		t.Fatalf("restore without the schema: %d\n%s", r.code, r.output())
	}
	back := maps(env)
	back["SCHULKERN_BOOTSTRAP_DB_URL"] = dsn(t, from)
	if r := schulkern(t, bin, back, "restore-test"); r.code != 1 || !strings.Contains(r.stderr, "restore-test failed (audit_chain): the access log was gone") {
		t.Fatalf("restore-test without the schema: %d\n%s", r.code, r.output())
	}
	if r := schulkern(t, bin, back, "restore", "--by", "Reto Keller", "--access-log-only"); r.code != 1 || !strings.Contains(r.stderr, "-gone holds no entry of the access log; name an earlier one with --backup; nothing was changed") {
		t.Fatalf("only the log of a backup without one: %d\n%s", r.code, r.output())
	}
	earlier := strings.Fields(strings.TrimPrefix(backup.stdout, "schulkern backup: "))[0]
	earlier = strings.TrimSuffix(earlier, ":")
	if r := schulkern(t, bin, env, "restore", "--by", "Reto Keller", "--access-log-only", "--backup", earlier); r.code != 1 || !strings.Contains(r.stderr, "(the superuser's DSN) is required, because the backups hold an access log; nothing was changed") {
		t.Fatalf("only the log as the app's role: %d\n%s", r.code, r.output())
	}
	if r := schulkern(t, bin, back, "restore", "--by", "Reto Keller", "--access-log-only", "--backup", earlier); r.code != 0 || !strings.Contains(r.stdout, "the access log of "+earlier+" is back; access log: 4 entries, chain VALID.") {
		t.Fatalf("only the log: %d\n%s", r.code, r.output())
	}
	if r := schulkern(t, bin, back, "restore", "--by", "Reto Keller", "--access-log-only", "--backup", earlier); r.code != 1 || !strings.Contains(r.stderr, "the log is not empty") {
		t.Fatalf("over a log that is there: %d\n%s", r.code, r.output())
	}
	// The log goes on after the highest number that a check knew: entries 5 to 9 are lost and stay a gap, and everybody is told who did it. Doing it again is one more.
	if _, err := from.Exec(ctx, `DROP SCHEMA audit CASCADE`); err != nil {
		t.Fatal(err)
	}
	if r := schulkern(t, bin, back, "restore", "--by", "Reto Keller", "--access-log-only", "--backup", earlier); r.code != 0 {
		t.Fatalf("the log once more: %d\n%s", r.code, r.output())
	}
	for _, note := range []string{"Reto Keller · " + earlier + " · 5–9", "Reto Keller · " + earlier + " · 5–10"} {
		if n := count(t, from, `SELECT count(*) FROM background_jobs WHERE kind = 'ops.security_alert' AND convert_from(payload, 'UTF8') LIKE 'AuditLogRestored%' || $1`, note); n != 1 {
			t.Errorf("%d alarms %q, want 1", n, note)
		}
	}
	if r := schulkern(t, bin, env, "check-access-log"); r.code != 0 || !strings.Contains(r.stdout, "access log: 4 entries, chain VALID.") {
		t.Fatalf("the check after it, as the app's role: %d\n%s", r.code, r.output())
	}

	// Before the database is dropped the operator asks whether the backup can be restored: every condition but the new database is checked, and nothing changes.
	restored["SCHULKERN_BOOTSTRAP_DB_URL"] = dsn(t, to)
	if r := schulkern(t, bin, restored, "restore", "--by", "Reto Keller", "--check"); r.code != 1 || !strings.Contains(r.stderr, "the access log was gone") {
		t.Fatalf("asking for a backup without its log: %d\n%s", r.code, r.output())
	}
	if r := schulkern(t, bin, restored, "restore", "--by", "Reto Keller", "--backup", earlier, "--check"); r.code != 0 || !strings.Contains(r.stdout, earlier+" can be restored; nothing was changed.") {
		t.Fatalf("asking: %d\n%s", r.code, r.output())
	}
	delete(restored, "SCHULKERN_BOOTSTRAP_DB_URL")
	if n := count(t, to, `SELECT count(*) FROM audit.entries WHERE purpose = 'RESTORED'`); n != 1 {
		t.Errorf("asking wrote an entry: %d", n)
	}
	// A second restore into the now used database refuses and changes nothing.
	if again := schulkern(t, bin, restored, "restore", "--by", "Reto Keller"); again.code != 1 || !strings.Contains(again.stderr, "the database is not new") {
		t.Fatalf("restore into a used database: %d\n%s", again.code, again.output())
	}
	// Bootstrap again (before the start): the owner stays the app's, and the password of the Secret is set anew (a new salt). That a changed
	// one applies is TestBootstrapRoles_aChangedPasswordApplies: here it would lock out the tests that run beside this one.
	before := verifier(to)
	if out := bootstrap(to, appPassword); !strings.Contains(out.stdout, "version 2 is current; the roles are in place.") {
		t.Fatalf("bootstrap on the restored database: %q", out.stdout)
	}
	if after := verifier(to); after == before || after == "" {
		t.Fatal("the app password was not set again")
	}
	var owner string
	if err := to.QueryRow(ctx, `SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database()`).Scan(&owner); err != nil || owner != app.AppRole {
		t.Fatalf("owner of the restored database: %q, %v", owner, err)
	}

	s := runServer(t, bin, restored)
	if n := count(t, to, `SELECT count(*) FROM users WHERE email = $1`, admin); n != 1 {
		t.Fatalf("the first admin after the restore: %d", n)
	}
	noPersonalData(t, backup, r, s.stop())
}
