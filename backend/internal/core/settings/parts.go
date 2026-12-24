package settings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Parts are the parts of a school day (REQ-CUST-GOV-054): before From it is morning, from Until on afternoon, "HH:MM". Both "" in a school without a
// midday: then the day has two parts, which meet at Noon.
type Parts struct{ Noon, From, Until string }

// Part is one of them.
type Part int

// The parts in the order of the day.
const (
	Morning Part = iota + 1
	Midday
	Afternoon
)

// HasMidday reports whether the school's day has a midday.
func (p Parts) HasMidday() bool { return p.From != "" }

// At is the part in which a time of day "HH:MM" lies.
func (p Parts) At(clock string) Part {
	from, until := p.From, p.Until
	if !p.HasMidday() {
		from, until = p.Noon, p.Noon
	}
	switch {
	case clock < from:
		return Morning
	case clock < until:
		return Midday
	}
	return Afternoon
}

// CleanMidday checks the midday of a school whose half-days part at noon: both times or none, in order, with noon inside.
func CleanMidday(from, until, noon string) (string, string, error) {
	if from == "" && until == "" {
		return "", "", nil
	}
	a, err1 := time.Parse("15:04", from)
	b, err2 := time.Parse("15:04", until)
	if err1 != nil || err2 != nil || !a.Before(b) {
		return "", "", invalid("midday")
	}
	from, until = a.Format("15:04"), b.Format("15:04")
	if noon < from || noon > until {
		return "", "", invalid("midday_without_noon")
	}
	return from, until, nil
}

// ReadParts returns the parts of the day.
func ReadParts(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) (Parts, error) {
	p := Parts{Noon: DefaultNoon, From: "12:00", Until: "13:30"}
	err := db.QueryRow(ctx, `
		SELECT to_char(noon, 'HH24:MI'), coalesce(to_char(midday_from, 'HH24:MI'), ''), coalesce(to_char(midday_until, 'HH24:MI'), '') FROM school_settings`).
		Scan(&p.Noon, &p.From, &p.Until)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Parts{}, fmt.Errorf("settings: reading the parts of the day: %w", err)
	}
	return p, nil
}

// WithNoon moves noon alone, for a client that does not know the midday: the midday widens until noon lies inside again.
func (p Parts) WithNoon(at string) Parts {
	p.Noon = at
	if p.HasMidday() {
		p.From, p.Until = min(p.From, at), max(p.Until, at)
	}
	return p
}

// CleanParts checks noon and the midday around it.
func CleanParts(p Parts) (Parts, error) {
	noon, err := CleanNoon(p.Noon)
	if err != nil {
		return Parts{}, err
	}
	from, until, err := CleanMidday(p.From, p.Until, noon)
	return Parts{Noon: noon, From: from, Until: until}, err
}

// SaveParts writes them (CleanParts first).
func SaveParts(ctx context.Context, tx DB, now time.Time, p Parts) error {
	if _, err := tx.Exec(ctx, `
		UPDATE school_settings SET noon = $1::text::time, midday_from = NULLIF($2::text, '')::time, midday_until = NULLIF($3::text, '')::time, updated_at = $4`,
		p.Noon, p.From, p.Until, now); err != nil {
		return fmt.Errorf("settings: writing the parts of the day: %w", err)
	}
	return nil
}
