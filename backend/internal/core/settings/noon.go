package settings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// DefaultNoon is when the morning ends while the school has not said otherwise.
const DefaultNoon = "12:00"

// CleanNoon checks the time at which the morning of the school ends and its afternoon begins: "HH:MM" from nine to four.
func CleanNoon(at string) (string, error) {
	t, err := time.Parse("15:04", at)
	if err != nil || t.Hour() < 9 || t.Hour() > 16 || (t.Hour() == 16 && t.Minute() > 0) {
		return "", invalid("noon")
	}
	return t.Format("15:04"), nil
}

// ReadNoon returns that time, DefaultNoon before `schulkern init`.
func ReadNoon(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) (string, error) {
	at := DefaultNoon
	err := db.QueryRow(ctx, `SELECT to_char(noon, 'HH24:MI') FROM school_settings`).Scan(&at)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("settings: reading noon: %w", err)
	}
	return at, nil
}

// SaveNoon writes it (CleanNoon first).
func SaveNoon(ctx context.Context, tx DB, now time.Time, at string) error {
	if _, err := tx.Exec(ctx, `UPDATE school_settings SET noon = $1::text::time, updated_at = $2`, at, now); err != nil {
		return fmt.Errorf("settings: writing noon: %w", err)
	}
	return nil
}
