//go:build e2e

package server

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// loginsData writes the services and logins of the journeys into the clone of a server with the feature logins (UJ-17.S130 to S139, preconditions),
// into that of a demo what `demo-reset` writes.
func loginsData(ctx context.Context, db *pgx.ConnConfig, keys *crypto.Keys, now time.Time, demo bool) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if demo {
		return seed.WriteDemoLogins(ctx, conn, keys, now)
	}
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error { return logins.WriteExample(ctx, tx, keys, now) }); err != nil {
		return fmt.Errorf("the logins: %w", err)
	}
	return nil
}
