package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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
// shared and never cleared.
func tag(t *testing.T) string {
	t.Helper()
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "t" + hex.EncodeToString(b[:])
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
	appDSN := dsnWith(appCfg)
	mine := tag(t)
	admin := tagged("admin@demo.schulkern.test", mine)
	operator := tagged("betrieb@demo.schulkern.test", mine)

	// The bootstrap Job creates the roles; run again (before every upgrade) it changes nothing.
	jobEnv := map[string]string{"SCHULKERN_BOOTSTRAP_DB_URL": dsn(t, pool), "SCHULKERN_DB_URL": appDSN}
	first := schulkern(t, bin, jobEnv, "bootstrap")
	again := schulkern(t, bin, jobEnv, "bootstrap")
	if first.code != 0 || first.stdout != "schulkern bootstrap: version 0 → 1.\n" ||
		again.code != 0 || again.stdout != "schulkern bootstrap: version 1 is current; the roles are in place.\n" {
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

// dsnWith is the URL form of a connection config.
func dsnWith(c *pgx.ConnConfig) string {
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port))), Path: "/" + c.Database}
	if c.Password != "" {
		u.User = url.UserPassword(c.User, c.Password)
	} else {
		u.User = url.User(c.User)
	}
	if c.TLSConfig == nil {
		u.RawQuery = "sslmode=disable"
	}
	return u.String()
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
		!strings.Contains(r.stdout, m[2]+" tables, "+m[3]+" rows (counts match), 1 blobs (hashes match)") {
		t.Fatalf("restore-test: %d\n%s", r.code, r.output())
	}
	if n := count(t, pool, `SELECT count(*) FROM pg_database WHERE datname = current_database() || '_restore_test'`); n != 0 {
		t.Fatal("the scratch database was not dropped")
	}
	if n := count(t, pool, `SELECT count(*) FROM backup_runs WHERE kind = 'RESTORE_TEST' AND ok AND name = $1 AND finished_at - started_at < interval '30 minutes'`, name); n != 1 {
		t.Fatalf("recorded restore tests: %d", n)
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
	testfx.EventuallyWithin(t, 30*time.Second, "both results are mailed", func() bool {
		mails = s.client.MailTo(operator)
		return len(mails) >= 2
	})
	subjects := map[string]string{}
	for _, mail := range mails {
		subjects[mail.Subject] = s.client.MailText(mail.ID)
	}
	if len(mails) != 2 || !strings.Contains(subjects["Schulkern restore test: passed"], "restored the backup "+name) ||
		!strings.Contains(subjects["Schulkern restore test: failed"], "class: blobs") {
		t.Fatalf("operator mail: %v", subjects)
	}
	testfx.Eventually(t, "the results are marked as reported", func() bool {
		return count(t, pool, `SELECT count(*) FROM backup_runs WHERE kind = 'RESTORE_TEST' AND reported_at IS NULL`) == 0
	})
	if n := count(t, pool, `SELECT count(*) FROM background_jobs WHERE kind = $1`, app.JobBackupAgeAlert); n != 0 {
		t.Fatalf("%d backup-age alerts for a fresh backup", n)
	}
	noPersonalData(t, b, r, broken, s.stop())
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
	ln     net.Listener
	target string
	mu     sync.Mutex
	down   bool
	conns  map[net.Conn]struct{}
	wg     sync.WaitGroup
}

func newProxy(t *testing.T, target string) *proxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{ln: ln, target: target, conns: map[net.Conn]struct{}{}}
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
		up, err := net.Dial("tcp", p.target)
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
	p := newProxy(t, net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port))))
	through := c.Copy()
	through.Host, through.Port = "127.0.0.1", uint16(p.ln.Addr().(*net.TCPAddr).Port)
	s := runServer(t, bin, devEnv(t, dsnWith(through), tagged("betrieb@demo.schulkern.test", mine)))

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
// database sets the owner again, and a changed app password in the Secret takes effect.
func TestBackupAndRestore_asTheAppRoleIntoANewDatabase(t *testing.T) {
	// Serial: it sets the server-wide role schulkern_app (roles belong to the PostgreSQL server, not to a clone).
	ctx := context.Background()
	bin := build(t)
	mine := tag(t)
	admin := tagged("admin@demo.schulkern.test", mine)
	appDSN := func(pool *pgxpool.Pool, password string) string {
		c := pool.Config().ConnConfig.Copy()
		c.User, c.Password = app.AppRole, password
		return dsnWith(c)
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
	r := schulkern(t, bin, restored, "restore")
	if r.code != 0 || !strings.Contains(r.stdout, "(counts match), 1 blobs (hashes match)") {
		t.Fatalf("restore: %d\n%s", r.code, r.output())
	}
	// A second restore into the now used database refuses and changes nothing.
	if again := schulkern(t, bin, restored, "restore"); again.code != 1 || !strings.Contains(again.stderr, "the database is not new") {
		t.Fatalf("restore into a used database: %d\n%s", again.code, again.output())
	}
	// Bootstrap again (before the start): the owner stays the app's; a changed password applies.
	before := verifier(to)
	if out := bootstrap(to, appPassword+"-neu"); !strings.Contains(out.stdout, "version 1 is current; the roles are in place.") {
		t.Fatalf("bootstrap on the restored database: %q", out.stdout)
	}
	if after := verifier(to); after == before || after == "" {
		t.Fatal("the changed app password was not applied")
	}
	var owner string
	if err := to.QueryRow(ctx, `SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database()`).Scan(&owner); err != nil || owner != app.AppRole {
		t.Fatalf("owner of the restored database: %q, %v", owner, err)
	}
	bootstrap(to, appPassword) // the other tests of this server use this password

	s := runServer(t, bin, restored)
	if n := count(t, to, `SELECT count(*) FROM users WHERE email = $1`, admin); n != 1 {
		t.Fatalf("the first admin after the restore: %d", n)
	}
	noPersonalData(t, backup, r, s.stop())
}
