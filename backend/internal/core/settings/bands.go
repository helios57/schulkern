package settings

import (
	"encoding/json"
	"strconv"
)

// Band is a workload band of weekly hours (WS) in tenths: 155 is 15.5 WS (slice 2A.1, DATA-MODEL §4
// workload). A fixed value has From = To.
type Band struct {
	From, To int
}

// DefaultBands are the bands of a level without its own: 16–18, 22–24 and 28 WS.
var DefaultBands = []Band{{160, 180}, {220, 240}, {280, 280}}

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
