//go:build e2e

package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// healthData writes the health data of the journeys into the clone of a server with the feature health (milestone 6A; UJ-06, preconditions). With
// lost, Leo has an entry sealed with a key version the server's SCHULKERN_FIELD_KEYS does not hold (UJ-06.E7).
func healthData(ctx context.Context, db *pgx.ConnConfig, keys *crypto.Keys, now time.Time, lost bool) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var other *crypto.Keys
	if lost {
		if other, err = crypto.ParseKeys(strings.Replace(crypto.NewKeySpec(), "v1:", "v9:", 1)); err != nil {
			return err
		}
	}
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error { return seed.WriteHealth(ctx, tx, keys, other, now) }); err != nil {
		return fmt.Errorf("the health data: %w", err)
	}
	return nil
}

// changeEntry flips one byte of the hash of an entry, as somebody with the rights of the schema's owner could: the app's role cannot (UJ-12.E4).
func changeEntry(ctx context.Context, db *pgx.ConnConfig, entry int64) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	tag, err := conn.Exec(ctx, `UPDATE audit.entries SET entry_hash = set_byte(entry_hash, 0, get_byte(entry_hash, 0) # 1) WHERE entry_no = $1`, entry)
	if err == nil && tag.RowsAffected() != 1 {
		err = fmt.Errorf("the access log has no entry %d", entry)
	}
	return err
}
