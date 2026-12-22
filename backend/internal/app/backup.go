package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// Backups (REQ-TECH-OPS-004, OPERATIONS-AND-DEPLOYMENT §5): `schulkern backup`, `restore` and
// `restore-test` run in the pinned PostgreSQL image, whose pg_dump and pg_restore they call; an
// init container of the release image puts the binary there first (`schulkern copy-self`).
//
// One backup is a directory of SCHULKERN_BACKUP_DIR named by its instant (Europe/Zurich) and an
// optional tag ("20261208T070000-pre-upgrade"):
//
//	db.dump         pg_dump -Fc of the school's database without the schemas audit and bootstrap
//	audit.jsonl     the access log of the health data (audit.export_since) of the same snapshot; none without the schema
//	manifest.json   row count of every table (taken in the dump's own snapshot), the blobs, hashes
//
// The blobs (content-addressed files, internal/core/blob) live once in <backup dir>/blobs/ and are
// shared by every backup that lists them. Nothing in the output names a person.

// Usages of the backup commands.
const (
	BackupUsage      = "usage: schulkern backup [--tag <a-z0-9->]"
	RestoreUsage     = "usage: schulkern restore --by <who> [--backup <name>] [--check] [--without-access-log | --access-log-only]"
	RestoreTestUsage = "usage: schulkern restore-test"
	CopySelfUsage    = "usage: schulkern copy-self <path>"

	CheckAccessLogUsage  = "usage: schulkern check-access-log"
	SettleAccessLogUsage = "usage: schulkern settle-access-log --by <who> --reason <why>"
)

// Retention of the backups without a tag: the newest KeepHourly, plus the newest of each of the
// newest KeepDaily days. A tagged backup (pre-upgrade) is kept until an operator removes it.
const (
	KeepHourly = 48
	KeepDaily  = 35
	// keepRuns is how long the record of a run stays in backup_runs.
	keepRuns = 90 * 24 * time.Hour
)

const (
	dumpFile     = "db.dump"
	auditFile    = "audit.jsonl"
	manifestFile = "manifest.json"
	blobsDir     = "blobs"
	nameLayout   = "20060102T150405"
)

var (
	tagPattern  = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	namePattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}(-[a-z0-9-]{1,32})?$`)
	blobPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Manifest describes one backup.
type Manifest struct {
	Name       string           `json:"name"`
	CreatedAt  time.Time        `json:"created_at"`
	Build      string           `json:"build"`
	Tables     map[string]int64 `json:"tables"`
	Blobs      []string         `json:"blobs"`
	DumpSHA256 string           `json:"dump_sha256"`
	DumpBytes  int64            `json:"dump_bytes"`
	// AuditSHA256 is the hash of audit.jsonl, "" for a backup without an access log; AuditEntries is how many entries it holds.
	AuditSHA256  string `json:"audit_sha256,omitempty"`
	AuditEntries int64  `json:"audit_entries,omitempty"`
	// AuditEnd is the end of its chain: above 0 without entries the log was emptied.
	AuditEnd accesslog.End `json:"audit_end,omitzero"`

	// AuditGone says that the database had an access log before and has none now.
	AuditGone bool `json:"audit_gone,omitempty"`

	// FieldKeys name the keys its sealed values need: without them a restore brings back values that nobody can read. Never a key.
	// nil: the backup is older than that and does not say it.
	FieldKeys []crypto.KeyID `json:"field_keys"`

	logResult string // what the restore test found, for the record of its run
}

// lost says how the access log of this backup was lost, "" when it was not: a database that never had one lost nothing.
func (m *Manifest) lost() string {
	switch {
	case m.AuditGone:
		return "the access log was gone when it was made"
	case m.AuditSHA256 != "" && m.AuditEntries == 0 && m.AuditEnd.No > 0:
		return fmt.Sprintf("the access log was emptied: its last entry was number %d, and none is left", m.AuditEnd.No)
	}
	return ""
}

// runFailure is a failed run with the class recorded in backup_runs.
type runFailure struct {
	class string
	err   error
}

func (f *runFailure) Error() string { return f.err.Error() }
func (f *runFailure) Unwrap() error { return f.err }

func fail(class string, format string, args ...any) error {
	return &runFailure{class: class, err: fmt.Errorf(format, args...)}
}

func failureClass(err error) string {
	var f *runFailure
	if errors.As(err, &f) {
		return f.class
	}
	return "error"
}

// CopySelfCommand is `schulkern copy-self <path>`: the init container of a backup or restore-test
// pod copies the binary into a volume the PostgreSQL container mounts.
func CopySelfCommand(args []string, out io.Writer) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New(CopySelfUsage)
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("copy-self: finding the binary: %w", err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		return fmt.Errorf("copy-self: reading the binary: %w", err)
	}
	tmp := args[0] + ".tmp"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return fmt.Errorf("copy-self: %w", err)
	}
	if err := os.Rename(tmp, args[0]); err != nil {
		return fmt.Errorf("copy-self: %w", err)
	}
	_, err = fmt.Fprintf(out, "schulkern copy-self: %d bytes copied.\n", len(data))
	return err
}

// backupEnv is what the backup commands read from the environment.
type backupEnv struct {
	dbURL, backupDir, blobDir string
}

func readBackupEnv(getenv func(string) string, command string, needBlobs bool) (backupEnv, error) {
	e := backupEnv{dbURL: getenv("SCHULKERN_DB_URL"), backupDir: getenv("SCHULKERN_BACKUP_DIR"), blobDir: getenv("SCHULKERN_BLOB_DIR")}
	var problems []string
	if e.dbURL == "" {
		problems = append(problems, "SCHULKERN_DB_URL is required")
	}
	if e.backupDir == "" {
		problems = append(problems, "SCHULKERN_BACKUP_DIR is required")
	}
	if needBlobs && e.blobDir == "" {
		problems = append(problems, "SCHULKERN_BLOB_DIR is required")
	}
	if len(problems) > 0 {
		return e, errors.New(command + ": " + strings.Join(problems, "; "))
	}
	if _, err := pgx.ParseConfig(e.dbURL); err != nil {
		return e, errors.New(command + ": SCHULKERN_DB_URL is not a valid PostgreSQL connection string")
	}
	return e, nil
}

// BackupCommand is `schulkern backup [--tag <tag>]`: a dump of the database in one snapshot, the
// row counts of that snapshot and the new blobs into SCHULKERN_BACKUP_DIR; then the retention. The
// run is recorded in backup_runs, a failed one too when the database answers, for the watchdog.
func BackupCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("backup", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tag := flags.String("tag", "", "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || (*tag != "" && !tagPattern.MatchString(*tag)) {
		return errors.New(BackupUsage)
	}
	env, err := readBackupEnv(getenv, "backup", true)
	if err != nil {
		return err
	}
	started := c.Now()
	name := started.In(clock.Zurich).Format(nameLayout)
	if *tag != "" {
		name += "-" + *tag
	}
	m, err := backup(ctx, env, name, started)
	finished := c.Now()
	if recErr := recordRun(ctx, env.dbURL, "BACKUP", name, started, finished, m, err); recErr != nil && err == nil {
		err = fail("database", "backup: recording the run: %w", recErr)
	}
	if err != nil {
		return fmt.Errorf("backup failed (%s): %w; earlier backups are kept", failureClass(err), err)
	}
	kept, err := retain(ctx, env, finished)
	if err != nil {
		return fmt.Errorf("backup: %s written, but the retention failed: %w", name, err)
	}
	_, err = fmt.Fprintf(out, "schulkern backup: %s: %d tables, %d rows, %d blobs, %d bytes; %d backups kept.\n",
		name, len(m.Tables), m.rows(), len(m.Blobs), m.DumpBytes, kept)
	return err
}

func (m *Manifest) rows() int64 {
	var n int64
	for _, c := range m.Tables {
		n += c
	}
	return n
}

func backup(ctx context.Context, env backupEnv, name string, now time.Time) (*Manifest, error) {
	if err := os.MkdirAll(env.backupDir, 0o700); err != nil {
		return nil, fail("backup_dir", "the backup directory cannot be created")
	}
	if _, err := os.Stat(filepath.Join(env.backupDir, name)); err == nil {
		return nil, fail("backup_dir", "a backup named %s exists already", name)
	}
	tmp, err := os.MkdirTemp(env.backupDir, ".tmp-"+name+"-")
	if err != nil {
		return nil, fail("backup_dir", "the backup directory is not writable")
	}
	defer os.RemoveAll(tmp) // after the rename below there is nothing left to remove

	cfg, _ := pgx.ParseConfig(env.dbURL)
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fail("database", "the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))

	// One snapshot for the dump and the counts: pg_dump imports the snapshot this transaction exports.
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fail("database", "starting the snapshot: %w", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var snapshot string
	if err := tx.QueryRow(ctx, `SELECT pg_export_snapshot()`).Scan(&snapshot); err != nil {
		return nil, fail("database", "exporting the snapshot: %w", err)
	}
	tables, err := countRows(ctx, tx)
	if err != nil {
		return nil, fail("database", "counting rows: %w", err)
	}
	dump := filepath.Join(tmp, dumpFile)
	if err := pgTool(ctx, "pg_dump", env.dbURL, "--format=custom", "--snapshot="+snapshot,
		"--exclude-schema=audit", "--exclude-schema=bootstrap", "--file="+dump); err != nil {
		return nil, fail("pg_dump", "%w", err)
	}
	auditSum, entries, end, err := exportAudit(ctx, tx, filepath.Join(tmp, auditFile))
	if err != nil {
		return nil, err
	}
	var gone bool
	if auditSum == "" {
		// A log that was checked before and is not there any more is an alarm, no installation without one.
		if err := tx.QueryRow(ctx, `SELECT CASE WHEN to_regclass('public.access_log_checks') IS NULL THEN false ELSE EXISTS (SELECT 1 FROM access_log_checks) END`).Scan(&gone); err != nil {
			return nil, fail("database", "looking for the checks of the access log: %w", err)
		}
	}
	needed, err := neededKeys(ctx, tx)
	if err != nil {
		return nil, fail("database", "looking for the field keys in use: %w", err)
	}
	_ = tx.Rollback(ctx)

	sum, size, err := hashFile(dump)
	if err != nil {
		return nil, fail("backup_dir", "reading the dump: %w", err)
	}
	blobs, err := copyBlobs(env.blobDir, filepath.Join(env.backupDir, blobsDir))
	if err != nil {
		return nil, err
	}
	m := &Manifest{Name: name, CreatedAt: now, Build: Build(), Tables: tables, Blobs: blobs, DumpSHA256: sum, DumpBytes: size, AuditSHA256: auditSum, AuditEntries: entries, AuditEnd: end, AuditGone: gone, FieldKeys: needed}
	raw, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, manifestFile), raw, 0o600); err != nil {
		return nil, fail("backup_dir", "writing the manifest: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(env.backupDir, name)); err != nil {
		return nil, fail("backup_dir", "completing the backup: %w", err)
	}
	return m, nil
}

// exportAudit writes the access log of the snapshot; "" when the database has no schema audit yet.
func exportAudit(ctx context.Context, tx pgx.Tx, path string) (sum string, entries int64, end accesslog.End, err error) {
	if ok, err := accesslog.Installed(ctx, tx); err != nil {
		return "", 0, end, fail("audit_export", "%w", err)
	} else if !ok {
		return "", 0, end, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, end, fail("backup_dir", "writing the access log: %w", err)
	}
	entries, end, err = accesslog.WriteExport(ctx, tx, f)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", 0, end, fail("audit_export", "%w", err)
	}
	sum, _, err = hashFile(path)
	if err != nil {
		return "", 0, end, fail("backup_dir", "reading the access log: %w", err)
	}
	return sum, entries, end, nil
}

// onDatabase is the superuser's URL for another database of the same server.
func onDatabase(super, database string) (string, error) {
	u, err := url.Parse(super)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", errors.New("SCHULKERN_BOOTSTRAP_DB_URL must be a postgres:// URL")
	}
	u.Path = "/" + database
	return u.String(), nil
}

// newestLogged is the highest number of an entry and of incidents that any backup in the directory knows of. One that cannot be read must not stop a restore.
func newestLogged(dir string) (end accesslog.End) {
	names, _ := backups(dir)
	for _, name := range names {
		if m, err := readManifest(dir, name); err == nil {
			end.No, end.Incidents = max(end.No, m.AuditEnd.No), max(end.Incidents, m.AuditEnd.Incidents)
		}
	}
	return end
}

// logRestore is who brings the access log back, and what the newest backups know of it.
type logRestore struct {
	by    string
	newer accesslog.End
}

// restoreAudit puts the access log of a backup into a restored database, or into the running installation whose schema audit is gone, as superuser: the app's role
// can only append. The numbers, instants and hashes are those of the backup, so the chain is the same one, and what its check found is returned; a log that
// holds anything is never touched. With who, the restore is noted as the incident it is (accesslog.Restored); the restore test
// notes nothing.
func restoreAudit(ctx context.Context, superDSN, dir string, m *Manifest, now time.Time, who *logRestore) (c accesslog.Check, err error) {
	path := filepath.Join(dir, m.Name, auditFile)
	if sum, _, err := hashFile(path); m.AuditEntries > 0 && (err != nil || sum != m.AuditSHA256) {
		return c, fail("audit_export", "the access log of %s is missing or does not match its hash", m.Name)
	}
	conn, err := pgx.Connect(ctx, superDSN)
	if err != nil {
		return c, fail("database", "the restored database cannot be reached with SCHULKERN_BOOTSTRAP_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		// The scratch database of the restore test was never bootstrapped.
		if ok, err := accesslog.Installed(ctx, tx); err != nil {
			return err
		} else if !ok {
			if err := accesslog.Install(ctx, tx); err != nil {
				return err
			}
		}
		if m.AuditEntries > 0 {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			if n, err := accesslog.Import(ctx, tx, f); err != nil {
				return err
			} else if n != m.AuditEntries {
				return fmt.Errorf("%d entries of the access log instead of %d", n, m.AuditEntries)
			}
		}
		if c, err = accesslog.Verify(ctx, tx); err != nil || who == nil {
			return err
		}
		return accesslog.Restored(ctx, tx, now, who.by, m.Name, who.newer)
	})
	if err != nil {
		return c, fail("audit_import", "%w", err)
	}
	return c, nil
}

// chainText says what a check of the chain found, for the operator.
func chainText(c accesslog.Check) string {
	if c.Valid() {
		return fmt.Sprintf("access log: %d entries, chain VALID", c.Entries)
	}
	list := func(what string, numbers []int64) string {
		if len(numbers) == 0 {
			return ""
		}
		const most = 10
		var shown []string
		for i, n := range numbers {
			if i == most {
				shown = append(shown, fmt.Sprintf("and %d more", len(numbers)-most))
				break
			}
			shown = append(shown, strconv.FormatInt(n, 10))
		}
		return "; " + what + ": " + strings.Join(shown, ", ")
	}
	return fmt.Sprintf("access log: chain BROKEN%s%s; %d entries fit", list("changed", c.Changed), list("missing", c.Missing), c.Entries)
}

// SettleAccessLogCommand is `schulkern settle-access-log`: the operator closes an incident of the access log after it was cleared up (OPERATIONS-AND-DEPLOYMENT
// §5.6). It runs as superuser, because the app must never be able to do it. What does not fit now is remembered as it is, an entry of the log says who settled it
// and why, and the check and the retention go on.
func SettleAccessLogCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("settle-access-log", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	by, reason := flags.String("by", "", ""), flags.String("reason", "", "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || strings.TrimSpace(*by) == "" || strings.TrimSpace(*reason) == "" {
		return errors.New(SettleAccessLogUsage)
	}
	cfg, err := pgx.ParseConfig(getenv("SCHULKERN_BOOTSTRAP_DB_URL"))
	if getenv("SCHULKERN_BOOTSTRAP_DB_URL") == "" || err != nil {
		return errors.New("settle-access-log: SCHULKERN_BOOTSTRAP_DB_URL (the superuser's DSN) is required")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("settle-access-log: the database cannot be reached with SCHULKERN_BOOTSTRAP_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var entry int64
	var settled []int64
	var after accesslog.Stored
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) (err error) {
		if entry, settled, err = accesslog.Settle(ctx, tx, c.Now(), strings.TrimSpace(*by), strings.TrimSpace(*reason)); err != nil {
			return err
		}
		if after, err = accesslog.RunCheck(ctx, tx, c.Now()); err == nil && !after.Valid() {
			err = errors.New(chainText(after.Check))
		}
		return err
	}); err != nil {
		return fmt.Errorf("settle-access-log: %w; nothing was changed", err)
	}
	_, err = fmt.Fprintf(out, "schulkern settle-access-log: %d breaks closed, entry %d says so, and the data protection officer is told; %s.\n", len(settled), entry, chainText(after.Check))
	return err
}

// CheckAccessLogCommand is `schulkern check-access-log`: the operator checks the hash chain of the access log now (UJ-06.E2). The result is kept
// for the DPO's page, a break raises the alarm like the daily check, and the command fails.
func CheckAccessLogCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	if len(args) > 0 {
		return errors.New(CheckAccessLogUsage)
	}
	cfg, err := pgx.ParseConfig(getenv("SCHULKERN_DB_URL"))
	if getenv("SCHULKERN_DB_URL") == "" || err != nil {
		return errors.New("check-access-log: SCHULKERN_DB_URL is required")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("check-access-log: the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if ok, err := accesslog.Installed(ctx, conn); err != nil {
		return fmt.Errorf("check-access-log: %w", err)
	} else if !ok {
		return errors.New("check-access-log: the schema audit is missing: a new installation runs `schulkern bootstrap`, one that had it follows OPERATIONS-AND-DEPLOYMENT §5.6")
	}
	var found accesslog.Stored
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) (err error) {
		found, err = accesslog.RunCheck(ctx, tx, c.Now())
		return err
	}); err != nil {
		return fmt.Errorf("check-access-log: %w", err)
	}
	if !found.Valid() {
		return errors.New("check-access-log: " + chainText(found.Check))
	}
	_, err = fmt.Fprintf(out, "schulkern check-access-log: %s.\n", chainText(found.Check))
	return err
}

// countRows counts the rows of every table of the schema public.
func countRows(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}) (map[string]int64, error) {
	rows, err := q.Query(ctx, `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') ORDER BY c.relname`)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(names))
	for _, name := range names {
		var n int64
		if err := q.QueryRow(ctx, `SELECT count(*) FROM public.`+pgx.Identifier{name}.Sanitize()).Scan(&n); err != nil {
			return nil, err
		}
		counts[name] = n
	}
	return counts, nil
}

// pgTool runs pg_dump or pg_restore against dsn. The password travels in PGPASSWORD, never on the
// command line; nothing else of the caller's environment is passed on.
func pgTool(ctx context.Context, tool, dsn string, args ...string) error {
	path, err := exec.LookPath(tool)
	if err != nil {
		return fmt.Errorf("%s is not installed here (backups run in the PostgreSQL image)", tool)
	}
	env, conninfo, err := pgEnv(dsn)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, path, append(args, "--dbname="+conninfo)...)
	cmd.Env = append(env, "PATH="+os.Getenv("PATH"), "PGAPPNAME=schulkern-"+tool, "PGTZ=Europe/Zurich")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// pg_dump and pg_restore name objects and connection problems, never data or a password.
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 2000 {
			msg = msg[len(msg)-2000:]
		}
		return fmt.Errorf("%s failed (%v): %s", tool, err, msg)
	}
	return nil
}

// pgEnv turns a DSN into a connection string without its password and PGPASSWORD.
func pgEnv(dsn string) (env []string, conninfo string, err error) {
	if _, err := pgx.ParseConfig(dsn); err != nil {
		return nil, "", errors.New("not a valid PostgreSQL connection string")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		// A key=value string is passed as it is (an own VM's Unix socket has no password).
		return nil, dsn, nil
	}
	if u.User != nil {
		if pw, ok := u.User.Password(); ok {
			env = append(env, "PGPASSWORD="+pw)
			u.User = url.User(u.User.Username())
		}
	}
	return env, u.String(), nil
}

func hashFile(path string) (sum string, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	size, err = io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), size, nil
}

// blobKeys lists the blobs of a store directory (<2 hex>/<64 hex>); other files are ignored.
func blobKeys(dir string) ([]string, error) {
	var keys []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && path == dir {
				return fs.SkipAll
			}
			return err
		}
		if d.Type().IsRegular() && blobPattern.MatchString(d.Name()) && filepath.Base(filepath.Dir(path)) == d.Name()[:2] {
			keys = append(keys, d.Name())
		}
		return nil
	})
	slices.Sort(keys)
	return keys, err
}

func blobPath(dir, key string) string { return filepath.Join(dir, key[:2], key) }

// copyBlobs copies every blob of from that to lacks, checking its hash, and returns all keys of from.
func copyBlobs(from, to string) ([]string, error) {
	keys, err := blobKeys(from)
	if err != nil {
		return nil, fail("blobs", "listing the blobs: %w", err)
	}
	for _, key := range keys {
		if _, err := os.Stat(blobPath(to, key)); err == nil {
			continue
		}
		data, err := os.ReadFile(blobPath(from, key))
		if err != nil {
			return nil, fail("blobs", "reading a blob: %w", err)
		}
		if s := sha256.Sum256(data); hex.EncodeToString(s[:]) != key {
			return nil, fail("blobs", "the blob %s does not match its name", key)
		}
		if err := os.MkdirAll(filepath.Dir(blobPath(to, key)), 0o700); err != nil {
			return nil, fail("blobs", "%w", err)
		}
		tmp := blobPath(to, key) + ".tmp"
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return nil, fail("blobs", "writing a blob: %w", err)
		}
		if err := os.Rename(tmp, blobPath(to, key)); err != nil {
			return nil, fail("blobs", "%w", err)
		}
	}
	return keys, nil
}

// checkBlobs reports a listed blob that is missing in dir or whose content does not match its name.
func checkBlobs(dir string, keys []string) error {
	for _, key := range keys {
		data, err := os.ReadFile(blobPath(dir, key))
		if err != nil {
			return fail("blobs", "the blob %s is missing", key)
		}
		if s := sha256.Sum256(data); hex.EncodeToString(s[:]) != key {
			return fail("blobs", "the blob %s does not match its hash", key)
		}
	}
	return nil
}

// backups lists the complete backups (a manifest exists), oldest first.
func backups(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && namePattern.MatchString(e.Name()) {
			if _, err := os.Stat(filepath.Join(dir, e.Name(), manifestFile)); err == nil {
				names = append(names, e.Name())
			}
		}
	}
	slices.Sort(names) // the names start with the instant
	return names, nil
}

func readManifest(dir, name string) (*Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(dir, name, manifestFile))
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("the manifest of %s cannot be read", name)
	}
	return &m, nil
}

// prune applies the retention, keeps the backup named hold too ("" for none) and removes the blobs no kept backup lists. It returns how many
// backups are kept.
func prune(dir, hold string) (int, error) {
	names, err := backups(dir)
	if err != nil {
		return 0, err
	}
	var plain []string
	for _, n := range names {
		if !strings.Contains(n, "-") {
			plain = append(plain, n)
		}
	}
	keep := map[string]bool{hold: true}
	for i := len(plain) - 1; i >= 0 && i >= len(plain)-KeepHourly; i-- {
		keep[plain[i]] = true
	}
	days := map[string]bool{}
	for i := len(plain) - 1; i >= 0; i-- {
		day := plain[i][:8]
		if !days[day] && len(days) < KeepDaily {
			days[day] = true
			keep[plain[i]] = true
		}
	}
	listed := map[string]bool{}
	kept := 0
	for _, n := range names {
		if strings.Contains(n, "-") || keep[n] {
			kept++
			m, err := readManifest(dir, n)
			if err != nil {
				return kept, err
			}
			for _, b := range m.Blobs {
				listed[b] = true
			}
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, n)); err != nil {
			return kept, err
		}
	}
	stored, err := blobKeys(filepath.Join(dir, blobsDir))
	if err != nil {
		return kept, err
	}
	for _, key := range stored {
		if !listed[key] {
			if err := os.Remove(blobPath(filepath.Join(dir, blobsDir), key)); err != nil {
				return kept, err
			}
		}
	}
	return kept, nil
}

// retain applies the retention to the backups, except to the one that holds the original of a broken entry of the access log while the break is open, and notes
// which ones are gone, so the page of the log never names one of them. It returns how many are kept.
func retain(ctx context.Context, env backupEnv, now time.Time) (int, error) {
	conn, err := pgx.Connect(ctx, env.dbURL)
	if err != nil {
		return 0, errors.New("the database cannot be reached")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	check, _, err := accesslog.LatestCheck(ctx, conn, now)
	if err != nil {
		return 0, err
	}
	n, err := prune(env.backupDir, check.Backup)
	if err != nil {
		return n, err
	}
	kept, err := backups(env.backupDir)
	if err != nil {
		return n, err
	}
	_, err = conn.Exec(ctx, `UPDATE backup_runs SET removed_at = $1 WHERE kind = 'BACKUP' AND ok AND removed_at IS NULL AND name <> ALL ($2)`, now, kept)
	return n, err
}

// recordRun writes the run into backup_runs (and drops records older than keepRuns). A database
// that does not answer is reported to the caller; the watchdog then sees no new backup.
func recordRun(ctx context.Context, dsn, kind, name string, started, finished time.Time, m *Manifest, runErr error) error {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("the database cannot be reached")
	}
	defer conn.Close(ctx)
	var head *int64
	var hash []byte
	var incidents *int
	var found *string
	if m != nil && m.AuditSHA256 != "" {
		head, incidents = &m.AuditEnd.No, &m.AuditEnd.Incidents
		if hash, err = hex.DecodeString(m.AuditEnd.Hash); err != nil {
			return errors.New("the end of the access log is no hash")
		}
	}
	if m != nil && m.logResult != "" {
		found = &m.logResult
	}
	if m != nil && m.AuditGone {
		if _, err := accesslog.KeepMissing(ctx, conn, finished); err != nil {
			return err
		}
	}
	var class *string
	var tables, blobs *int
	var rows, size *int64
	if runErr != nil {
		c := failureClass(runErr)
		class = &c
	}
	if m != nil && runErr == nil {
		t, b, r, s := len(m.Tables), len(m.Blobs), m.rows(), m.DumpBytes
		tables, blobs, rows, size = &t, &b, &r, &s
	}
	if _, err := conn.Exec(ctx, `
		INSERT INTO backup_runs (kind, name, started_at, finished_at, ok, error_class, tables, row_count, blobs, bytes, log_head, log_result, log_hash, log_incidents)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		kind, name, started, finished, runErr == nil, class, tables, rows, blobs, size, head, found, hash, incidents); err != nil {
		return err
	}
	if kind == "RESTORE_TEST" {
		// The running installation mails the result to the operator (watchdog.go).
		if err := jobs.Enqueue(ctx, conn, finished, jobs.New{Feature: jobs.FeatureCore, Kind: JobRestoreTestReport,
			IdempotencyKey: JobRestoreTestReport + ":" + finished.UTC().Format(time.RFC3339Nano)}); err != nil {
			return err
		}
	}
	_, err = conn.Exec(ctx, `DELETE FROM backup_runs WHERE finished_at < $1 AND (kind <> 'BACKUP' OR NOT ok OR removed_at IS NOT NULL)`, finished.Add(-keepRuns))
	return err
}

// pickBackup returns the named backup, or the newest one.
func pickBackup(dir, name string) (string, error) {
	names, err := backups(dir)
	if err != nil {
		return "", fail("backup_dir", "the backup directory cannot be read")
	}
	if name == "" {
		if len(names) == 0 {
			return "", fail("backup_dir", "the backup directory holds no complete backup")
		}
		return names[len(names)-1], nil
	}
	if !slices.Contains(names, name) {
		return "", fail("backup_dir", "there is no complete backup named %s", name)
	}
	return name, nil
}

// restoreInto restores a backup's dump into the database of dsn and compares its row counts with
// the manifest.
func restoreInto(ctx context.Context, dsn, dir string, m *Manifest) error {
	dump := filepath.Join(dir, m.Name, dumpFile)
	if sum, _, err := hashFile(dump); err != nil || sum != m.DumpSHA256 {
		return fail("dump", "the dump of %s is missing or does not match its hash", m.Name)
	}
	if err := pgTool(ctx, "pg_restore", dsn, "--no-owner", "--no-acl", "--exit-on-error", "--single-transaction", dump); err != nil {
		return fail("pg_restore", "%w", err)
	}
	cfg, _ := pgx.ParseConfig(dsn)
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fail("database", "the restored database cannot be reached")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	got, err := countRows(ctx, conn)
	if err != nil {
		return fail("database", "counting rows: %w", err)
	}
	var diff []string
	for table, want := range m.Tables {
		if got[table] != want {
			diff = append(diff, fmt.Sprintf("%s %d of %d", table, got[table], want))
		}
	}
	if len(diff) > 0 || len(got) != len(m.Tables) {
		slices.Sort(diff)
		return fail("counts", "the row counts differ from the backup (%d tables restored of %d): %s", len(got), len(m.Tables), strings.Join(diff, ", "))
	}
	return nil
}

// neededKeys name the keys of the stored values, with the check values the server recorded for them.
func neededKeys(ctx context.Context, tx pgx.Tx) ([]crypto.KeyID, error) {
	versions, err := sealed.Versions(ctx, tx, SealedColumns())
	if err != nil {
		return nil, err
	}
	running, err := runningKeys(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := []crypto.KeyID{}
	for _, v := range versions {
		id := crypto.KeyID{Version: v}
		if i := slices.IndexFunc(running, func(x crypto.KeyID) bool { return x.Version == v }); i >= 0 {
			id = running[i]
		}
		out = append(out, id)
	}
	return out, nil
}

// missingKeys names the keys of the backup that the running server does not have, "" for none or when no server ran on this database yet.
func (m *Manifest) missingKeys(ctx context.Context, conn *pgx.Conn) (string, error) {
	running, err := runningKeys(ctx, conn)
	if err != nil || len(running) == 0 {
		return "", err
	}
	var out []crypto.KeyID
	for _, k := range m.FieldKeys {
		if !slices.ContainsFunc(running, func(x crypto.KeyID) bool { return x.Version == k.Version && (k.Check == "" || x.Check == k.Check) }) {
			out = append(out, k)
		}
	}
	return keyList(out), nil
}

// keyNote says which keys the restored values need.
func (m *Manifest) keyNote() string {
	if m.FieldKeys == nil {
		return "schulkern restore: the backup is from a release that did not write down its field keys, so its keys are unknown: SCHULKERN_FIELD_KEYS must hold every key that was in use when it was made.\n"
	}
	if len(m.FieldKeys) == 0 {
		return ""
	}
	return fmt.Sprintf("schulkern restore: its values are sealed with %s: SCHULKERN_FIELD_KEYS must hold that; when a newer key stands first there, run `schulkern rotate-keys` again once the server runs.\n", keyList(m.FieldKeys))
}

// restorable reports whether the backup may go into the database: a new one (not asked before it is recreated, with check), and with its access log unless the
// operator goes on without it.
func restorable(ctx context.Context, cfg *pgx.ConnConfig, m *Manifest, without, check bool) error {
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("restore: the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var used bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&used); err != nil {
		return fmt.Errorf("restore: reading the database: %w", err)
	}
	if used && !check {
		return errors.New("restore: the database is not new (it has the table schema_migrations); restore only into a new, bootstrapped database; nothing was changed")
	}
	if missing, err := m.missingKeys(ctx, conn); check && (err != nil || missing != "") {
		if err != nil {
			return fmt.Errorf("restore: reading the field keys of the running server: %w", err)
		}
		return fmt.Errorf("restore: %s needs the field key %s, which the running server does not have; put it behind the newest one in SCHULKERN_FIELD_KEYS and start the server first; nothing was changed", m.Name, missing)
	}
	if lost := m.lost(); lost != "" && !without {
		return fmt.Errorf("restore: %s: %s; restore an earlier backup, or this one with --without-access-log and a new, empty log; nothing was changed", m.Name, lost)
	}
	return nil
}

// RestoreCommand is `schulkern restore [--backup <name>]`: the newest (or the named) backup into
// the database of SCHULKERN_DB_URL, which must be new (bootstrapped, never migrated), and its blobs
// into SCHULKERN_BLOB_DIR; the row counts and blob hashes are checked against the manifest. The access log
// of the backup needs SCHULKERN_BOOTSTRAP_DB_URL: the app's role can only append to it.
func RestoreCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("restore", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	which := flags.String("backup", "", "")
	without := flags.Bool("without-access-log", false, "")
	only := flags.Bool("access-log-only", false, "")
	check := flags.Bool("check", false, "")
	by := flags.String("by", "", "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || strings.TrimSpace(*by) == "" || len(*by) > 100 || *without && *only {
		return errors.New(RestoreUsage)
	}
	env, err := readBackupEnv(getenv, "restore", true)
	if err != nil {
		return err
	}
	started := c.Now()
	name, err := pickBackup(env.backupDir, *which)
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	m, err := readManifest(env.backupDir, name)
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	cfg, _ := pgx.ParseConfig(env.dbURL)
	if *only && m.AuditEntries == 0 {
		return fmt.Errorf("restore: %s holds no entry of the access log; name an earlier one with --backup; nothing was changed", name)
	}
	if !*only {
		if err := restorable(ctx, cfg, m, *without, *check); err != nil {
			return err
		}
	}
	// A log that was ever written comes back as superuser, also when this backup is from before its first entry: the app's role can only append.
	who := &logRestore{by: strings.TrimSpace(*by), newer: newestLogged(env.backupDir)}
	var superDSN string
	if who.newer.No > 0 {
		super := getenv("SCHULKERN_BOOTSTRAP_DB_URL")
		if super == "" {
			return errors.New("restore: SCHULKERN_BOOTSTRAP_DB_URL (the superuser's DSN) is required, because the backups hold an access log; nothing was changed")
		}
		if superDSN, err = onDatabase(super, cfg.Database); err != nil {
			return fmt.Errorf("restore: %w; nothing was changed", err)
		}
	}
	if *only && !*check {
		chain, err := restoreAudit(ctx, superDSN, env.backupDir, m, c.Now(), who)
		if err != nil {
			return fmt.Errorf("restore: %w; nothing was changed", err)
		}
		_, err = fmt.Fprintf(out, "schulkern restore: the access log of %s is back; %s.\n", name, chainText(chain))
		return err
	}
	if err := checkBlobs(filepath.Join(env.backupDir, blobsDir), m.Blobs); err != nil {
		return fmt.Errorf("restore: %w; nothing was changed", err)
	}
	if *check {
		_, err = fmt.Fprintf(out, "schulkern restore: %s can be restored; nothing was changed.\n%s", name, m.keyNote())
		return err
	}
	if err := restoreInto(ctx, env.dbURL, env.backupDir, m); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	log := "the access log is empty"
	if superDSN != "" {
		chain, err := restoreAudit(ctx, superDSN, env.backupDir, m, c.Now(), who)
		if err != nil {
			return fmt.Errorf("restore: %w", err)
		}
		if m.AuditEntries > 0 {
			log = chainText(chain)
		}
	}
	if _, err := copyBlobsListed(filepath.Join(env.backupDir, blobsDir), env.blobDir, m.Blobs); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	if err := checkBlobs(env.blobDir, m.Blobs); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	_, err = fmt.Fprintf(out, "schulkern restore: %s restored in %s: %d tables, %d rows (counts match), %d blobs (hashes match); %s.\n%s",
		name, c.Now().Sub(started).Round(time.Second), len(m.Tables), m.rows(), len(m.Blobs), log, m.keyNote())
	return err
}

// copyBlobsListed copies the listed blobs from one store directory into another.
func copyBlobsListed(from, to string, keys []string) (int, error) {
	n := 0
	for _, key := range keys {
		if _, err := os.Stat(blobPath(to, key)); err == nil {
			continue
		}
		data, err := os.ReadFile(blobPath(from, key))
		if err != nil {
			return n, fail("blobs", "reading a blob: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(blobPath(to, key)), 0o700); err != nil {
			return n, fail("blobs", "%w", err)
		}
		if err := os.WriteFile(blobPath(to, key), data, 0o600); err != nil {
			return n, fail("blobs", "writing a blob: %w", err)
		}
		n++
	}
	return n, nil
}

// RestoreTestCommand is `schulkern restore-test`, the weekly CronJob (UJ-12.S4): the newest backup
// into a scratch database of the same server (made and dropped with SCHULKERN_BOOTSTRAP_DB_URL),
// row counts, blob hashes and the chain of the access log checked, the result recorded; the running installation mails it to the
// operator. A broken chain fails the test.
func RestoreTestCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	if len(args) > 0 {
		return errors.New(RestoreTestUsage)
	}
	env, err := readBackupEnv(getenv, "restore-test", false)
	if err != nil {
		return err
	}
	super := getenv("SCHULKERN_BOOTSTRAP_DB_URL")
	superCfg, err := pgx.ParseConfig(super)
	if super == "" || err != nil {
		return errors.New("restore-test: SCHULKERN_BOOTSTRAP_DB_URL (the superuser's DSN, to make the scratch database) is required")
	}
	started := c.Now()
	name, m, log, err := restoreTest(ctx, env, super, superCfg, started)
	finished := c.Now()
	if recErr := recordRun(ctx, env.dbURL, "RESTORE_TEST", name, started, finished, m, err); recErr != nil && err == nil {
		err = fail("database", "recording the result: %w", recErr)
	}
	if err != nil {
		return fmt.Errorf("restore-test failed (%s): %w", failureClass(err), err)
	}
	_, err = fmt.Fprintf(out, "schulkern restore-test: %s restored in %s into a scratch database: %d tables, %d rows (counts match), %d blobs (hashes match); %s.\n",
		name, finished.Sub(started).Round(time.Second), len(m.Tables), m.rows(), len(m.Blobs), log)
	return err
}

func restoreTest(ctx context.Context, env backupEnv, super string, superCfg *pgx.ConnConfig, now time.Time) (name string, m *Manifest, log string, err error) {
	name, err = pickBackup(env.backupDir, "")
	if err != nil {
		return "", nil, "", err
	}
	m, err = readManifest(env.backupDir, name)
	if err != nil {
		return name, nil, "", fail("backup_dir", "%w", err)
	}
	if err := checkBlobs(filepath.Join(env.backupDir, blobsDir), m.Blobs); err != nil {
		return name, nil, "", err
	}
	appCfg, _ := pgx.ParseConfig(env.dbURL)
	scratch := appCfg.Database + "_restore_test"
	admin, err := pgx.ConnectConfig(ctx, superCfg)
	if err != nil {
		return name, nil, "", fail("database", "the database cannot be reached with SCHULKERN_BOOTSTRAP_DB_URL")
	}
	defer admin.Close(context.WithoutCancel(ctx))
	ident := pgx.Identifier{scratch}.Sanitize()
	if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS `+ident+` WITH (FORCE)`); err != nil {
		return name, nil, "", fail("database", "dropping an old scratch database: %w", err)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+ident); err != nil {
		return name, nil, "", fail("database", "creating the scratch database: %w", err)
	}
	defer func() {
		_, _ = admin.Exec(context.WithoutCancel(ctx), `DROP DATABASE IF EXISTS `+ident+` WITH (FORCE)`)
	}()
	dsn, err := onDatabase(super, scratch)
	if err != nil {
		return name, nil, "", err
	}
	if err := restoreInto(ctx, dsn, env.backupDir, m); err != nil {
		return name, nil, "", err
	}
	if lost := m.lost(); lost != "" {
		return name, nil, "", fail("audit_chain", "%s", lost)
	}
	if m.AuditSHA256 == "" {
		m.logResult = "no access log in this backup"
		return name, m, m.logResult, nil
	}
	chain, err := restoreAudit(ctx, dsn, env.backupDir, m, now, nil)
	if err != nil {
		return name, nil, "", err
	}
	if !chain.Valid() {
		return name, nil, "", fail("audit_chain", "%s", chainText(chain))
	}
	m.logResult = chainText(chain)
	return name, m, m.logResult, nil
}
