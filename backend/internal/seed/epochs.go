package seed

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// EpochClosesAt is the time of day every seeded enrolment window closes.
const EpochClosesAt = "18:00"

// Epochs are the five epochs of the school year from–to (to exclusive), seed v4 (slice 2A.1; UJ-02,
// UJ-17.S29, board Epochs). They follow the holidays, so the demo stays plausible in any year: an
// epoch starts on the first day of the year or the Monday after a break and ends on the Friday before
// the next break or on the last day; the closing week is its last Monday to Friday; the enrolment
// window runs for two school weeks and closes at 18:00 on the Friday 17 days before the start. For
// 2026/27 that is Epoch 2 26.10.–18.12.2026, window 28.09.–09.10.2026, closing week 14.–18.12.2026.
// The seed of each draw is the window's last day as yyyymmdd (20261009 for Epoch 2, UJ-02).
func Epochs(from, to time.Time) []catalog.Epoch {
	hs := Holidays(from, to)
	breaks := []time.Time{hs[0].First, hs[1].First, hs[2].First, hs[4].First}
	resumes := []time.Time{hs[0].Last, hs[1].Last, hs[2].Last, hs[4].Last}
	starts := []time.Time{from}
	ends := []time.Time{}
	for i := range breaks {
		ends = append(ends, breaks[i].AddDate(0, 0, -3))
		starts = append(starts, mondayFrom(resumes[i].AddDate(0, 0, 1)))
	}
	ends = append(ends, to.AddDate(0, 0, -1))
	out := make([]catalog.Epoch, 0, len(starts))
	for i := range starts {
		closes := starts[i].AddDate(0, 0, -17)
		d := catalog.Dates{
			First: starts[i], Last: ends[i],
			EnrolFirst: closes.AddDate(0, 0, -11), EnrolLast: closes, ClosesAt: EpochClosesAt,
			ClosingFirst: ends[i].AddDate(0, 0, -4), ClosingLast: ends[i],
		}
		seed, _ := strconv.ParseInt(closes.Format("20060102"), 10, 64)
		out = append(out, catalog.Epoch{Number: i + 1, Dates: d, DrawSeed: seed})
	}
	return out
}

// writeEpochs creates the epochs of the school year of now through the catalog.
func writeEpochs(ctx context.Context, tx pgx.Tx, now time.Time) error {
	from, to, _ := SchoolYear(now)
	var yearID string
	if err := tx.QueryRow(ctx, `SELECT academic_year_id::text FROM academic_years WHERE period @> $1::date`,
		from.Format(time.DateOnly)).Scan(&yearID); err != nil {
		return fmt.Errorf("epochs: the school year: %w", err)
	}
	for _, e := range Epochs(from, to) {
		if _, err := catalog.Insert(ctx, tx, yearID, e.Dates, e.DrawSeed, catalog.Override{}); err != nil {
			return fmt.Errorf("epoch %d: %w", e.Number, err)
		}
	}
	return nil
}
