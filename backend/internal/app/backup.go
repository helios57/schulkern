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
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// Backups (REQ-TECH-OPS-004, OPERATIONS-AND-DEPLOYMENT §5): `schulkern backup`, `restore` and
// `restore-test` run in the pinned PostgreSQL image, whose pg_dump and pg_restore they call; an
// init container of the release image puts the binary there first (`schulkern copy-self`).
//
// One backup is a directory of SCHULKERN_BACKUP_DIR named by its instant (Europe/Zurich) and an
// optional tag ("20261208T070000-pre-upgrade"):
//
//	db.dump         pg_dump -Fc of the school's database without the schemas audit and bootstrap
//	manifest.json   row count of every table (taken in the dump's own snapshot), the blobs, hashes
//
// The blobs (content-addressed files, internal/core/blob) live once in <backup dir>/blobs/ and are
// shared by every backup that lists them. Nothing in the output names a person.

// Usages of the backup commands.
const (
	BackupUsage      = "usage: schulkern backup [--tag <a-z0-9->]"
	RestoreUsage     = "usage: schulkern restore [--backup <name>]"
	RestoreTestUsage = "usage: schulkern restore-test"
	CopySelfUsage    = "usage: schulkern copy-self <path>"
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
	kept, err := prune(env.backupDir)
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
	_ = tx.Rollback(ctx)
	// The audit schema arrives with the health tier (Phase 4); its export (audit.export_since) is
	// added then.

	sum, size, err := hashFile(dump)
	if err != nil {
		return nil, fail("backup_dir", "reading the dump: %w", err)
	}
	blobs, err := copyBlobs(env.blobDir, filepath.Join(env.backupDir, blobsDir))
	if err != nil {
		return nil, err
	}
	m := &Manifest{Name: name, CreatedAt: now, Build: Build(), Tables: tables, Blobs: blobs, DumpSHA256: sum, DumpBytes: size}
	raw, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, manifestFile), raw, 0o600); err != nil {
		return nil, fail("backup_dir", "writing the manifest: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(env.backupDir, name)); err != nil {
		return nil, fail("backup_dir", "completing the backup: %w", err)
	}
	return m, nil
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

// prune applies the retention and removes the blobs no kept backup lists. It returns how many
// backups are kept.
func prune(dir string) (int, error) {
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
	keep := map[string]bool{}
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
		INSERT INTO backup_runs (kind, name, started_at, finished_at, ok, error_class, tables, row_count, blobs, bytes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		kind, name, started, finished, runErr == nil, class, tables, rows, blobs, size); err != nil {
		return err
	}
	if kind == "RESTORE_TEST" {
		// The running installation mails the result to the operator (watchdog.go).
		if err := jobs.Enqueue(ctx, conn, finished, jobs.New{Feature: jobs.FeatureCore, Kind: JobRestoreTestReport,
			IdempotencyKey: JobRestoreTestReport + ":" + finished.UTC().Format(time.RFC3339Nano)}); err != nil {
			return err
		}
	}
	_, err = conn.Exec(ctx, `DELETE FROM backup_runs WHERE finished_at < $1`, finished.Add(-keepRuns))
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

// RestoreCommand is `schulkern restore [--backup <name>]`: the newest (or the named) backup into
// the database of SCHULKERN_DB_URL, which must be new (bootstrapped, never migrated), and its blobs
// into SCHULKERN_BLOB_DIR; the row counts and blob hashes are checked against the manifest.
func RestoreCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("restore", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	which := flags.String("backup", "", "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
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
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("restore: the database cannot be reached with SCHULKERN_DB_URL")
	}
	var used bool
	err = conn.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&used)
	conn.Close(context.WithoutCancel(ctx))
	if err != nil {
		return fmt.Errorf("restore: reading the database: %w", err)
	}
	if used {
		return errors.New("restore: the database is not new (it has the table schema_migrations); restore only into a new, bootstrapped database; nothing was changed")
	}
	if err := checkBlobs(filepath.Join(env.backupDir, blobsDir), m.Blobs); err != nil {
		return fmt.Errorf("restore: %w; nothing was changed", err)
	}
	if err := restoreInto(ctx, env.dbURL, env.backupDir, m); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	if _, err := copyBlobsListed(filepath.Join(env.backupDir, blobsDir), env.blobDir, m.Blobs); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	if err := checkBlobs(env.blobDir, m.Blobs); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	_, err = fmt.Fprintf(out, "schulkern restore: %s restored in %s: %d tables, %d rows (counts match), %d blobs (hashes match).\n",
		name, c.Now().Sub(started).Round(time.Second), len(m.Tables), m.rows(), len(m.Blobs))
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
// row counts and blob hashes checked, the result recorded; the running installation mails it to the
// operator. The audit chain is checked once the audit schema exists (Phase 4).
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
	name, m, err := restoreTest(ctx, env, super, superCfg)
	finished := c.Now()
	if recErr := recordRun(ctx, env.dbURL, "RESTORE_TEST", name, started, finished, m, err); recErr != nil && err == nil {
		err = fail("database", "recording the result: %w", recErr)
	}
	if err != nil {
		return fmt.Errorf("restore-test failed (%s): %w", failureClass(err), err)
	}
	_, err = fmt.Fprintf(out, "schulkern restore-test: %s restored in %s into a scratch database: %d tables, %d rows (counts match), %d blobs (hashes match); audit chain: no audit schema yet.\n",
		name, finished.Sub(started).Round(time.Second), len(m.Tables), m.rows(), len(m.Blobs))
	return err
}

func restoreTest(ctx context.Context, env backupEnv, super string, superCfg *pgx.ConnConfig) (string, *Manifest, error) {
	name, err := pickBackup(env.backupDir, "")
	if err != nil {
		return "", nil, err
	}
	m, err := readManifest(env.backupDir, name)
	if err != nil {
		return name, nil, fail("backup_dir", "%w", err)
	}
	if err := checkBlobs(filepath.Join(env.backupDir, blobsDir), m.Blobs); err != nil {
		return name, nil, err
	}
	appCfg, _ := pgx.ParseConfig(env.dbURL)
	scratch := appCfg.Database + "_restore_test"
	admin, err := pgx.ConnectConfig(ctx, superCfg)
	if err != nil {
		return name, nil, fail("database", "the database cannot be reached with SCHULKERN_BOOTSTRAP_DB_URL")
	}
	defer admin.Close(context.WithoutCancel(ctx))
	ident := pgx.Identifier{scratch}.Sanitize()
	if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS `+ident+` WITH (FORCE)`); err != nil {
		return name, nil, fail("database", "dropping an old scratch database: %w", err)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+ident); err != nil {
		return name, nil, fail("database", "creating the scratch database: %w", err)
	}
	defer func() {
		_, _ = admin.Exec(context.WithoutCancel(ctx), `DROP DATABASE IF EXISTS `+ident+` WITH (FORCE)`)
	}()
	u, err := url.Parse(super)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return name, nil, errors.New("restore-test: SCHULKERN_BOOTSTRAP_DB_URL must be a postgres:// URL")
	}
	u.Path = "/" + scratch
	if err := restoreInto(ctx, u.String(), env.backupDir, m); err != nil {
		return name, nil, err
	}
	return name, m, nil
}
