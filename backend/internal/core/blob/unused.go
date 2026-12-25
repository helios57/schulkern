package blob

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Two records may show the same file, also records of two features, because a file is named by its content. A file goes only when no
// record refers to it any more. By convention a column that names a file ends in "sha256" and is text; RemoveUnused looks at all of
// them, so a feature needs no registration, and the tables of a feature that is off count too (the convention is a test over all
// migrations and every package that stores a file, backend/migrations). And because a wrong guess would lose a file for good, a file
// waits Grace before it goes: whoever drops a reference says so with MarkUnused, and RemoveUnused deletes what waited and is still
// unused.

// Grace is how long a file that nobody names any more stays in the store.
const Grace = 7 * 24 * time.Hour

// The lock between a transaction that writes a file with the row that names it (shared) and the clean-up (exclusive).
const (
	lockWrite  = `SELECT pg_advisory_xact_lock_shared(hashtext('blob:files'))`
	lockRemove = `SELECT pg_advisory_xact_lock(hashtext('blob:files'))`
)

// LockWrite keeps the clean-up away until the transaction ends: take it before the file is stored, and write the row that names the
// file in the same transaction.
func LockWrite(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, lockWrite)
	return err
}

// LockRemove keeps the writers away until the transaction ends: for whoever deletes a file at once (Remove) after she looked that no record
// names it.
func LockRemove(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, lockRemove)
	return err
}

// Beginner starts a transaction: a *pgx.Conn or a *pgxpool.Pool.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// MarkUnused notes that a reference to the files was dropped, in the transaction that drops it. Another record may still name them: only
// RemoveUnused looks.
func MarkUnused(ctx context.Context, tx pgx.Tx, now time.Time, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO unused_files (file_key, since) SELECT DISTINCT k, $2::timestamptz FROM unnest($1::text[]) k ON CONFLICT (file_key) DO UPDATE SET since = EXCLUDED.since`, keys, now)
	return err
}

// RemoveUnused deletes the marked files whose Grace is over and that no record names, and returns how many there were. A file that is
// named again loses its mark.
func (s *Store) RemoveUnused(ctx context.Context, db Beginner, now time.Time) (removed int, err error) {
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockRemove); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT c.table_name::text, c.column_name::text FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
			WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE' AND c.data_type = 'text' AND c.column_name LIKE '%sha256' ORDER BY 1, 2`)
		if err != nil {
			return err
		}
		columns, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Table, Column string }])
		if err != nil {
			return err
		}
		sql := &strings.Builder{}
		sql.WriteString(`false`)
		for _, c := range columns {
			sql.WriteString(` OR EXISTS (SELECT 1 FROM ` + pgx.Identifier{c.Table}.Sanitize() + ` WHERE ` + pgx.Identifier{c.Column}.Sanitize() + ` = file_key)`)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM unused_files WHERE `+sql.String()); err != nil {
			return err
		}
		if rows, err = tx.Query(ctx, `DELETE FROM unused_files WHERE since <= $1 RETURNING file_key`, now.Add(-Grace)); err != nil {
			return err
		}
		unused, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, key := range unused {
			if err := s.Remove(key); err != nil {
				return err
			}
			removed++
		}
		return nil
	})
	if err != nil {
		return removed, fmt.Errorf("blob: removing files: %w", err)
	}
	return removed, nil
}

// BrokenAfter is how old a file under a temporary name is that no upload writes any more.
const BrokenAfter = 24 * time.Hour

// RemoveBroken deletes what an upload left under its temporary name when the server ended in the middle, and returns how many there were.
func (s *Store) RemoveBroken(now time.Time) (removed int, err error) {
	err = fs.WalkDir(s.root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), ".tmp-") {
			return err
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // its upload has just ended
		}
		if err != nil || info.ModTime().After(now.Add(-BrokenAfter)) {
			return err
		}
		if err := s.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		removed++
		return nil
	})
	if err != nil {
		return removed, fmt.Errorf("blob: removing broken uploads: %w", err)
	}
	return removed, nil
}
