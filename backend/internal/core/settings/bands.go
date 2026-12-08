package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

// Band is a workload band of weekly hours (WS) in tenths: 155 is 15.5 WS (slice 2A.1, DATA-MODEL §4
// workload). A fixed value has From = To.
type Band struct {
	From, To int
}

// BandCount is the number of bands a school has (board SettingsSchool, UJ-17.S23).
const BandCount = 3

// maxBand is the highest value numeric(3,1) holds: 99.9 WS.
const maxBand = 999

// DefaultBands are the bands of a new school: 16–18, 22–24 and 28 WS.
var DefaultBands = []Band{{160, 180}, {220, 240}, {280, 280}}

// CleanBands checks the three bands: each from above 0 and not above its to, at most 99.9 WS. The
// error names the first band to correct ("workload_bands:2"), or "workload_bands" for a list that is
// not three long.
func CleanBands(bands []Band) ([]Band, error) {
	if len(bands) != BandCount {
		return nil, invalid("workload_bands")
	}
	for i, b := range bands {
		if b.From <= 0 || b.To < b.From || b.To > maxBand {
			return nil, invalid("workload_bands:" + strconv.Itoa(i+1))
		}
	}
	return bands, nil
}

// readBands reads the bands as stored (WS with one decimal) in tenths.
func readBands(ctx context.Context, db DB) ([]Band, error) {
	var values []float64
	if err := db.QueryRow(ctx, `SELECT workload_bands::float8[] FROM school_settings`).Scan(&values); err != nil {
		return nil, fmt.Errorf("settings: reading the workload bands: %w", err)
	}
	out := make([]Band, 0, len(values)/2)
	for i := 0; i+1 < len(values); i += 2 {
		out = append(out, Band{From: int(math.Round(values[i] * 10)), To: int(math.Round(values[i+1] * 10))})
	}
	return out, nil
}

// SaveBands writes the bands; CleanBands has checked them.
func SaveBands(ctx context.Context, tx DB, bands []Band) error {
	if _, err := CleanBands(bands); err != nil {
		return err
	}
	values := make([]string, 0, 2*len(bands))
	for _, b := range bands {
		values = append(values, tenths(b.From), tenths(b.To))
	}
	if _, err := tx.Exec(ctx, `UPDATE school_settings SET workload_bands = $1::numeric(3,1)[]`, values); err != nil {
		return fmt.Errorf("settings: writing the workload bands: %w", err)
	}
	return nil
}

// tenths is a value in tenths as a decimal ("15.5").
func tenths(n int) string { return strconv.Itoa(n/10) + "." + strconv.Itoa(n%10) }

// BandsJSON is the bands as the audit trail stores them before and after a change: [["16.0","18.0"],…].
func BandsJSON(bands []Band) string {
	pairs := make([][2]string, 0, len(bands))
	for _, b := range bands {
		pairs = append(pairs, [2]string{tenths(b.From), tenths(b.To)})
	}
	out, _ := json.Marshal(pairs) // strings always marshal
	return string(out)
}
