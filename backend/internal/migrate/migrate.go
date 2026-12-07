// Package migrate is the migration runner: forward-only SQL files from an
// fs.FS, applied in order under an advisory lock, each with a stored checksum
// (REQ-TECH-DB-009, AGENTS.md §10). No library.
//
// A file runs in one transaction together with its schema_migrations row. A
// file whose first line is the marker "-- schulkern:no-transaction" runs
// outside a transaction and must hold exactly one statement (CREATE INDEX
// CONCURRENTLY).
package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
	SQL      string
	Checksum string // sha256 of the file, hex
	NoTx     bool
}

// Load reads and validates every *.sql file of files, ordered by version.
func Load(files fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("migrate: reading migrations: %w", err)
	}
	var out []Migration
	seen := map[int]string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migrate: %q is not named NNNN_<area>_<name>.sql", e.Name())
		}
		version, _ := strconv.Atoi(m[1])
		if other, dup := seen[version]; dup {
			return nil, fmt.Errorf("migrate: version %04d is used by %q and %q", version, other, e.Name())
		}
		seen[version] = e.Name()
		raw, err := fs.ReadFile(files, e.Name())
		if err != nil {
			return nil, fmt.Errorf("migrate: reading %s: %w", e.Name(), err)
		}
		// Checksums are taken over LF text so a checkout with CRLF cannot change them.
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		sum := sha256.Sum256([]byte(text))
		mig := Migration{
			Version:  version,
			Name:     strings.TrimSuffix(e.Name(), ".sql"),
			SQL:      text,
			Checksum: hex.EncodeToString(sum[:]),
			NoTx:     strings.HasPrefix(text, NoTransactionMarker),
		}
		if mig.NoTx && !singleStatement(text) {
			return nil, fmt.Errorf("migrate: %s has the no-transaction marker and must hold exactly one statement", e.Name())
		}
		out = append(out, mig)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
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

var sqlComment = regexp.MustCompile(`(?m)--.*$`)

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
	for _, m := range migs {
		if sum, done := applied[m.Version]; done {
			if sum != m.Checksum {
				return count, fmt.Errorf("%w: %s", ErrChanged, m.Name)
			}
			continue
		}
		if err := applyOne(ctx, conn, m, now); err != nil {
			return count, fmt.Errorf("migrate: %s: %w", m.Name, err)
		}
		count++
	}
	return count, nil
}

// Pending returns how many files are not applied yet (0 = the schema is
// current). It fails with ErrChanged like Apply.
func Pending(ctx context.Context, q Querier, files fs.FS) (int, error) {
	migs, err := Load(files)
	if err != nil {
		return 0, err
	}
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

func applyOne(ctx context.Context, conn *pgx.Conn, m Migration, now time.Time) error {
	if m.NoTx {
		if _, err := conn.Exec(ctx, m.SQL); err != nil {
			return err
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
	if _, err := tx.Exec(ctx, m.SQL); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, recordSQL, m.Version, m.Name, m.Checksum, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
