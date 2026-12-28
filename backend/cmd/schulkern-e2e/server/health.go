//go:build e2e

package server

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
// lost, Leo has an entry sealed with a key version the server's SCHULKERN_FIELD_KEYS does not hold (UJ-06.E7), with "given-up" one that the operator gave up (UJ-06.E62).
func healthData(ctx context.Context, db *pgx.ConnConfig, keys *crypto.Keys, now time.Time, lost string) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var other *crypto.Keys
	if lost != "" {
		if other, err = crypto.ParseKeys(strings.Replace(crypto.NewKeySpec(), "v1:", "v9:", 1)); err != nil {
			return err
		}
	}
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := seed.WriteHealth(ctx, tx, keys, other, now); err != nil || lost != "given-up" {
			return err
		}
		// The mark of crypto.GiveUp, which `schulkern rotate-keys --lost v9` sets.
		_, err := tx.Exec(ctx, `UPDATE student_health_profiles SET emergency_hint_sealed = '\x0000'::bytea || emergency_hint_sealed,
			parents_note_sealed = '\x0000'::bytea || parents_note_sealed WHERE emergency_hint_sealed IS NOT NULL`)
		return err
	}); err != nil {
		return fmt.Errorf("the health data: %w", err)
	}
	return nil
}

// demoEmergencyList writes what `demo-reset` writes for the emergency list (slice 9B.16).
func demoEmergencyList(ctx context.Context, db *pgx.ConnConfig, keys *crypto.Keys, now time.Time) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	return seed.WriteDemoEmergencyList(ctx, conn, keys, now)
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
