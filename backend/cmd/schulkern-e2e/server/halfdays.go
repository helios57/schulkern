//go:build e2e

package server

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// halfDays writes the half-day timetables of the journeys into the clone of a server with the feature schedules (milestone 5B; UJ-02,
// preconditions).
func halfDays(ctx context.Context, db *pgx.ConnConfig, now time.Time) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error { return seed.WriteHalfDays(ctx, tx, now) }); err != nil {
		return fmt.Errorf("the half-days: %w", err)
	}
	return nil
}
