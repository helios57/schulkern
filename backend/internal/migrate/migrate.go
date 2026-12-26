// Package migrate is the migration runner: forward-only SQL files from an
// fs.FS, applied in order under an advisory lock, each with a stored checksum
// (REQ-TECH-DB-009, AGENTS.md §10). No library.
//
// A file runs in one transaction together with its schema_migrations row. A
// file whose first line is the marker "-- schulkern:no-transaction" runs
// outside a transaction and must hold exactly one statement with IF NOT
// EXISTS (CREATE INDEX CONCURRENTLY IF NOT EXISTS …).
//
// Recovery of a no-transaction file: its statement and its schema_migrations
// row are two steps. If the process dies between them, the next start runs
// the statement again, which IF NOT EXISTS turns into a no-op, and records the
// row. If the statement itself was interrupted, PostgreSQL leaves an invalid
// index behind that IF NOT EXISTS would accept; the runner therefore refuses
// to record a file while the database holds an invalid index and names it:
// drop that index (DROP INDEX CONCURRENTLY <name>) and start again.
package migrate

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// NoTransactionMarker is the first line of a file that must not run in a transaction.
const NoTransactionMarker = "-- schulkern:no-transaction"

// lockKey is the advisory lock that serialises runners (two instances starting at once).
const lockKey int64 = 0x5343484b4d4947 // "SCHKMIG"

var fileName = regexp.MustCompile(`^(\d{4})_([a-z0-9]+)_([a-z0-9_]+)\.sql$`)

// Migration is one parsed file.
type Migration struct {
	Version  int
	Name     string // file name without ".sql"
	Checksum string // sha256 of the file, hex
}

// The release build packs the migrations (backend/migrations/pack.sh): Packed holds the text of all, one after the other in the order of their names, and
// List has a line "<sha256> <bytes> <name>" for each. With them a start reads no migration that has already run: they grow with every slice, and every page
// of the binary that was read counts as memory of the server (REQ-TECH-SYS-001).
const (
	List   = "list.sql.txt"
	Packed = "all.sql.gz"
)

// Load lists the *.sql files of files, ordered by version, with their checksums. In every build but the release it reads and validates their texts.
func Load(files fs.FS) ([]Migration, error) {
	packed, err := readList(files)
	if err != nil {
		return nil, err
	}
	if packed == nil {
		names, err := fs.Glob(files, "*.sql")
		if err != nil {
			return nil, fmt.Errorf("migrate: reading migrations: %w", err)
		}
		for _, name := range names {
			packed = append(packed, listed{name: name})
		}
	}
	var out []Migration
	seen := map[int]string{}
	for _, f := range packed {
		m := fileName.FindStringSubmatch(f.name)
		if m == nil {
			return nil, fmt.Errorf("migrate: %q is not named NNNN_<area>_<name>.sql", f.name)
		}
		version, _ := strconv.Atoi(m[1])
		if other, dup := seen[version]; dup {
			return nil, fmt.Errorf("migrate: version %04d is used by %q and %q", version, other, f.name)
		}
		seen[version] = f.name
		if f.sum == "" {
			raw, err := fs.ReadFile(files, f.name)
			if err != nil {
				return nil, fmt.Errorf("migrate: reading %s: %w", f.name, err)
			}
			if f.sum, _, _, err = parse(f.name, raw); err != nil {
				return nil, err
			}
		}
		out = append(out, Migration{Version: version, Name: strings.TrimSuffix(f.name, ".sql"), Checksum: f.sum})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// listed is a line of List.
type listed struct {
	sum, name string
	size      int
}

// readList reads List; nil without the file.
func readList(files fs.FS) ([]listed, error) {
	raw, err := fs.ReadFile(files, List)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("migrate: reading %s: %w", List, err)
	}
	var out []listed
	for line := range strings.Lines(string(raw)) {
		f := strings.Fields(line)
		if len(f) != 3 || len(f[0]) != 2*sha256.Size {
			return nil, fmt.Errorf("migrate: %s has a line that is none", List)
		}
		size, err := strconv.Atoi(f[1])
		if err != nil || size < 0 {
			return nil, fmt.Errorf("migrate: %s has a line that is none", List)
		}
		out = append(out, listed{sum: f[0], size: size, name: f[2]})
	}
	return out, nil
}

// texts returns the files as they are, or those of Packed unpacked, by name.
func texts(files fs.FS) (func(name string) ([]byte, error), error) {
	list, err := readList(files)
	if err != nil {
		return nil, err
	}
	if list == nil {
		return func(name string) ([]byte, error) { return fs.ReadFile(files, name) }, nil
	}
	f, err := files.Open(Packed)
	if err != nil {
		return nil, fmt.Errorf("migrate: opening %s: %w", Packed, err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("migrate: unpacking %s: %w", Packed, err)
	}
	all := map[string][]byte{}
	for _, l := range list {
		text := make([]byte, l.size)
		if _, err := io.ReadFull(zr, text); err != nil {
			return nil, fmt.Errorf("migrate: unpacking %s: %w", l.name, err)
		}
		all[l.name] = text
	}
	return func(name string) ([]byte, error) { return all[name], nil }, nil
}

// parse validates the text of a file.
func parse(name string, raw []byte) (sum, text string, noTx bool, err error) {
	// Checksums are taken over LF text so a checkout with CRLF cannot change them.
	text = strings.ReplaceAll(string(raw), "\r\n", "\n")
	hash := sha256.Sum256([]byte(text))
	noTx = strings.HasPrefix(text, NoTransactionMarker)
	if noTx && !singleStatement(text) {
		return "", "", false, fmt.Errorf("migrate: %s has the no-transaction marker and must hold exactly one statement", name)
	}
	if noTx && !ifNotExists.MatchString(sqlComment.ReplaceAllString(text, "")) {
		return "", "", false, fmt.Errorf("migrate: %s has the no-transaction marker and must use IF NOT EXISTS, so that it can run again after a crash", name)
	}
	return hex.EncodeToString(hash[:]), text, noTx, nil
}

// Checksum is one hash over all files, used to key test database templates.
func Checksum(files fs.FS) (string, error) {
	migs, err := Load(files)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, m := range migs {
		fmt.Fprintf(h, "%04d %s\n", m.Version, m.Checksum)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

var (
	sqlComment  = regexp.MustCompile(`(?m)--.*$`)
	ifNotExists = regexp.MustCompile(`(?i)\bIF\s+NOT\s+EXISTS\b`)
)

// singleStatement reports whether the text holds one statement: after removing
// line comments and the final semicolon no semicolon is left.
func singleStatement(text string) bool {
	body := strings.TrimSpace(sqlComment.ReplaceAllString(text, ""))
	body = strings.TrimSuffix(body, ";")
	return body != "" && !strings.Contains(body, ";")
}

// ErrChanged means a file differs from the version that was applied.
var ErrChanged = errors.New("migrate: an applied migration was changed")

// Apply brings the database to the newest file and returns how many files it
// applied. conn must be a dedicated connection: Apply holds a session advisory
// lock on it, so concurrent runners wait and then find nothing to do. now is
// the instant recorded as applied_at.
//
// A database that is ahead of the binary (a rollback to the previous release)
// is accepted: every schema works with the previous binary.
func Apply(ctx context.Context, conn *pgx.Conn, files fs.FS, now time.Time) (int, error) {
	migs, err := Load(files)
	if err != nil {
		return 0, err
	}
	return ApplyLoaded(ctx, conn, files, migs, now)
}

// ApplyLoaded is Apply for files whose list Load has made already.
func ApplyLoaded(ctx context.Context, conn *pgx.Conn, files fs.FS, migs []Migration, now time.Time) (int, error) {
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey); err != nil {
		return 0, fmt.Errorf("migrate: taking the lock: %w", err)
	}
	defer func() {
		// Unlock also when ctx is already cancelled; closing the connection releases the lock anyway.
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", lockKey)
	}()

	applied, err := appliedChecksums(ctx, conn)
	if err != nil {
		return 0, err
	}
	count := 0
	var read func(name string) ([]byte, error) // with the first file that has not run
	for _, m := range migs {
		if sum, done := applied[m.Version]; done {
			if sum != m.Checksum {
				return count, fmt.Errorf("%w: %s", ErrChanged, m.Name)
			}
			continue
		}
		if read == nil {
			if read, err = texts(files); err != nil {
				return count, err
			}
		}
		raw, err := read(m.Name + ".sql")
		if err != nil {
			return count, fmt.Errorf("migrate: reading %s: %w", m.Name, err)
		}
		if err := applyOne(ctx, conn, m, raw, now); err != nil {
			return count, fmt.Errorf("migrate: %s: %w", m.Name, err)
		}
		count++
	}
	return count, nil
}

// Pending returns how many of the loaded files are not applied yet (0 = the
// schema is current). It fails with ErrChanged like Apply. The caller loads
// the files once (Load); this runs on every readiness probe.
func Pending(ctx context.Context, q Querier, migs []Migration) (int, error) {
	applied, err := appliedChecksums(ctx, q)
	if err != nil {
		return 0, err
	}
	pending := 0
	for _, m := range migs {
		sum, done := applied[m.Version]
		switch {
		case !done:
			pending++
		case sum != m.Checksum:
			return 0, fmt.Errorf("%w: %s", ErrChanged, m.Name)
		}
	}
	return pending, nil
}

// Querier is the part of pgx.Conn and pgxpool.Pool the runner reads with.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func appliedChecksums(ctx context.Context, q Querier) (map[int]string, error) {
	// schema_migrations is created by the first migration, so an empty database has no table yet.
	var exists bool
	if err := q.QueryRow(ctx, "SELECT to_regclass('schema_migrations') IS NOT NULL").Scan(&exists); err != nil {
		return nil, fmt.Errorf("migrate: looking for schema_migrations: %w", err)
	}
	out := map[int]string{}
	if !exists {
		return out, nil
	}
	rows, err := q.Query(ctx, "SELECT version, checksum FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("migrate: reading schema_migrations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var version int
		var sum string
		if err := rows.Scan(&version, &sum); err != nil {
			return nil, fmt.Errorf("migrate: reading schema_migrations: %w", err)
		}
		out[version] = sum
	}
	return out, rows.Err()
}

const recordSQL = "INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES ($1, $2, $3, $4)"

func applyOne(ctx context.Context, conn *pgx.Conn, m Migration, raw []byte, now time.Time) error {
	sum, text, noTx, err := parse(m.Name, raw)
	if err != nil {
		return err
	}
	if sum != m.Checksum {
		return fmt.Errorf("its text has the checksum %s, %s says %s", sum, List, m.Checksum)
	}
	if noTx {
		if _, err := conn.Exec(ctx, text); err != nil {
			return err
		}
		// An interrupted CREATE INDEX CONCURRENTLY leaves an invalid index that IF NOT EXISTS accepts.
		var invalid *string
		if err := conn.QueryRow(ctx,
			"SELECT min(indexrelid::regclass::text) FROM pg_index WHERE NOT indisvalid").Scan(&invalid); err != nil {
			return err
		}
		if invalid != nil {
			return fmt.Errorf("the index %s is invalid (an earlier run was interrupted); drop it and start again", *invalid)
		}
		_, err := conn.Exec(ctx, recordSQL, m.Version, m.Name, m.Checksum, now)
		return err
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	// A migration that cannot get its lock quickly fails instead of queueing behind live traffic.
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '2s'"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, text); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, recordSQL, m.Version, m.Name, m.Checksum, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
