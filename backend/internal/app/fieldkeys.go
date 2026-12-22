package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/crypto"
)

// recordKeys notes which field keys the server starts with (number and check value, never a key): the job that rotates them must not get ahead of the server.
func recordKeys(ctx context.Context, db interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}, now time.Time, keys *crypto.Keys) error {
	if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Two servers that start at the same moment write one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('field_keys_in_use'))`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM field_keys_in_use`); err != nil {
			return err
		}
		for i, k := range keys.IDs() {
			if _, err := tx.Exec(ctx, `INSERT INTO field_keys_in_use (version, check_value, position, started_at) VALUES ($1, $2, $3, $4)`, k.Version, k.Check, i+1, now); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("app: noting the field keys in use: %w", err)
	}
	return nil
}

// runningKeys are the field keys the server started with last, the one that seals first; none for a server that never started with this release.
func runningKeys(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) ([]crypto.KeyID, error) {
	var there bool
	if err := db.QueryRow(ctx, `SELECT to_regclass('public.field_keys_in_use') IS NOT NULL`).Scan(&there); err != nil || !there {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT version, check_value FROM field_keys_in_use ORDER BY position`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[crypto.KeyID])
}

// sameKeys says why the running server does not work with exactly the job's keys, "" when it does.
func sameKeys(job, server []crypto.KeyID) string {
	if len(server) == 0 {
		return "no server of this release has started with field keys yet"
	}
	for _, k := range job {
		i := slices.IndexFunc(server, func(x crypto.KeyID) bool { return x.Version == k.Version })
		if i < 0 {
			return fmt.Sprintf("the running server does not know v%d: it started with %s", k.Version, keyList(server))
		}
		if server[i].Check != k.Check {
			return fmt.Sprintf("the running server has another key as v%d", k.Version)
		}
	}
	if job[0].Version != server[0].Version {
		return fmt.Sprintf("the running server still seals with v%d", server[0].Version)
	}
	return ""
}

func keyList(ids []crypto.KeyID) string {
	var out []string
	for _, k := range ids {
		out = append(out, fmt.Sprintf("v%d", k.Version))
	}
	return strings.Join(out, ", ")
}
