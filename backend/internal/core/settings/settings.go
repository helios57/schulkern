// Package settings reads and writes the school's settings (school_settings, one
// row). Slice K2 holds the name and the default theme; the theme studio, the
// time windows, rooms and subjects follow in their slices.
package settings

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DB is what the package needs from a pool, a connection or a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// School is what every page and every email shows of the school.
type School struct {
	Name      string
	ShortName string
}

// Uninitialised is shown until the installation has its row (before `schulkern init`).
var Uninitialised = School{Name: "Schulkern", ShortName: "Schulkern"}

// ReadSchool returns the school, or Uninitialised when the row does not exist yet.
func ReadSchool(ctx context.Context, db DB) (School, error) {
	var s School
	err := db.QueryRow(ctx, `SELECT name, short_name FROM school_settings`).Scan(&s.Name, &s.ShortName)
	if errors.Is(err, pgx.ErrNoRows) {
		return Uninitialised, nil
	}
	if err != nil {
		return School{}, fmt.Errorf("settings: reading the school: %w", err)
	}
	return s, nil
}

// SetSchool creates the row or renames the school. now is the instant of the injected clock.
func SetSchool(ctx context.Context, db DB, now time.Time, s School) error {
	s.Name, s.ShortName = strings.TrimSpace(s.Name), strings.TrimSpace(s.ShortName)
	if s.Name == "" || s.ShortName == "" {
		return errors.New("settings: a school needs a name and a short name")
	}
	_, err := db.Exec(ctx, `
		INSERT INTO school_settings (name, short_name, updated_at) VALUES ($1, $2, $3)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, short_name = EXCLUDED.short_name, updated_at = EXCLUDED.updated_at`,
		s.Name, s.ShortName, now)
	if err != nil {
		return fmt.Errorf("settings: writing the school: %w", err)
	}
	return nil
}

// ErrInitialised means the installation has its school already: `schulkern init` runs once.
var ErrInitialised = errors.New("settings: the installation is already initialised")

// Initialise creates the school's row and refuses with ErrInitialised when it exists. Two runs at
// once cannot both succeed: the second waits for the first's row and then finds it. now is the
// instant of the injected clock.
func Initialise(ctx context.Context, db DB, now time.Time, s School) error {
	s.Name, s.ShortName = strings.TrimSpace(s.Name), strings.TrimSpace(s.ShortName)
	if s.Name == "" || s.ShortName == "" {
		return errors.New("settings: a school needs a name and a short name")
	}
	tag, err := db.Exec(ctx, `
		INSERT INTO school_settings (name, short_name, updated_at) VALUES ($1, $2, $3)
		ON CONFLICT (id) DO NOTHING`, s.Name, s.ShortName, now)
	if err != nil {
		return fmt.Errorf("settings: writing the school: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInitialised
	}
	return nil
}

// DefaultThemeCSS is what GET /theme.css serves while the school has not chosen
// a theme: the five theme values of the preset "Aare" (design/README §3), the
// same as the defaults of tokens.css. It is unlayered, so it wins over the
// layered defaults whatever the order of the two links (FRONTEND-AND-UX §3).
const DefaultThemeCSS = `:root{--sk-h:220;--sk-c:.11;--sk-ah:70;--sk-r:10px;--sk-font:"Inter",system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}` + "\n"

// ThemeCSS returns the stylesheet of the school theme. Until the theme studio
// (Phase 3) stores a theme it is the default.
func ThemeCSS(ctx context.Context, db DB) (string, error) {
	var theme []byte
	err := db.QueryRow(ctx, `SELECT theme FROM school_settings`).Scan(&theme)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("settings: reading the theme: %w", err)
	}
	return DefaultThemeCSS, nil
}
