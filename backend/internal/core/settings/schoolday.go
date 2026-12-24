package settings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// SchoolDay is the day with its parts, its beginning and end, and the minutes before and after each border in which the lists also show the people of
// the neighbouring part (*Übergang*; REQ-CUST-GOV-054, slice 7B.3).
type SchoolDay struct {
	Parts
	Begins, Ends string
	Overlap      int
}

// MaxOverlap is the longest *Übergang*.
const MaxOverlap = 60

// DayParts are the parts in the order of the day.
var DayParts = []Part{Morning, Midday, Afternoon}

// borders are where the morning ends and where the afternoon begins: both noon in a school without a midday.
func (p Parts) borders() (string, string) {
	if p.HasMidday() {
		return p.From, p.Until
	}
	return p.Noon, p.Noon
}

// Window is a part of the school day from its beginning to its end; the two are alike for a part that the day does not have, also 0.
func (d SchoolDay) Window(p Part) (from, until string) {
	a, b := d.borders()
	switch p {
	case Morning:
		return d.Begins, max(a, d.Begins)
	case Midday:
		return a, b
	case Afternoon:
		return min(b, d.Ends), d.Ends
	}
	return "", ""
}

// CleanDay checks the parts and the day around them: it begins before the morning ends and ends after the afternoon has begun.
func CleanDay(d SchoolDay) (SchoolDay, error) {
	parts, err := CleanParts(d.Parts)
	if err != nil {
		return SchoolDay{}, err
	}
	begins, err1 := time.Parse("15:04", d.Begins)
	ends, err2 := time.Parse("15:04", d.Ends)
	if err1 != nil || err2 != nil {
		return SchoolDay{}, invalid("school_day")
	}
	out := SchoolDay{Parts: parts, Begins: begins.Format("15:04"), Ends: ends.Format("15:04"), Overlap: d.Overlap}
	if a, b := parts.borders(); out.Begins >= a || out.Ends <= b {
		return SchoolDay{}, invalid("school_day")
	}
	if d.Overlap < 0 || d.Overlap > MaxOverlap {
		return SchoolDay{}, invalid("overlap")
	}
	return out, nil
}

// ReadDay returns the school day.
func ReadDay(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) (SchoolDay, error) {
	parts, err := ReadParts(ctx, db)
	d := SchoolDay{Parts: parts, Begins: "07:30", Ends: "16:00", Overlap: 30}
	if err != nil {
		return SchoolDay{}, err
	}
	err = db.QueryRow(ctx, `SELECT to_char(day_from, 'HH24:MI'), to_char(day_until, 'HH24:MI'), overlap_minutes::int FROM school_settings`).Scan(&d.Begins, &d.Ends, &d.Overlap)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SchoolDay{}, fmt.Errorf("settings: reading the school day: %w", err)
	}
	return d, nil
}

// SaveDay writes it (CleanDay first).
func SaveDay(ctx context.Context, tx DB, now time.Time, d SchoolDay) error {
	if err := SaveParts(ctx, tx, now, d.Parts); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE school_settings SET day_from = $1::text::time, day_until = $2::text::time, overlap_minutes = $3`, d.Begins, d.Ends, d.Overlap); err != nil {
		return fmt.Errorf("settings: writing the school day: %w", err)
	}
	return nil
}
