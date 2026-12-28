//go:build e2e

package server

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// releaseYear releases the school year in preparation without its children: what a journey needs that lives in the next school year, until the
// school admin releases it herself (slice 11A.2d takes this route away again).
func releaseYear(ctx context.Context, db *pgx.ConnConfig) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	tag, err := conn.Exec(ctx, `UPDATE academic_years SET released_at = lower(period)::timestamp AT TIME ZONE 'Europe/Zurich' WHERE NOT year_released(academic_year_id)`)
	if err == nil && tag.RowsAffected() != 1 {
		err = errors.New("no school year is in preparation")
	}
	return err
}
