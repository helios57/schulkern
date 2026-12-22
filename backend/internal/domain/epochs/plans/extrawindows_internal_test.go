package plans

import (
	"fmt"
	"slices"
	"testing"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The extra windows of the week (REQ-CUST-ACAD-064): the rule on its own.
func TestExtraWindows(t *testing.T) {
	t.Parallel()
	w := func(weekday, position int32, start, end string, fixed bool) *epochsv1.GridWindow {
		return &epochsv1.GridWindow{Weekday: weekday, Position: position, StartsAt: start, EndsAt: end, Fixed: fixed}
	}
	grid := func() []*epochsv1.GridWindow {
		return []*epochsv1.GridWindow{w(1, 1, "08:00", "09:00", false), w(1, 2, "10:00", "11:00", false), w(1, 3, "13:00", "14:00", false),
			w(2, 1, "08:00", "09:00", false), w(2, 2, "10:00", "11:00", true), w(2, 3, "13:00", "14:00", false)}
	}
	for name, c := range map[string]struct {
		times []gridTime
		extra string // weekday start-end@row, …
		rows  string // the rows of the six windows
	}{
		"nothing":                 {nil, "[]", "[1 2 3 1 2 3]"},
		"inside a window":         {[]gridTime{{1, "10:30", "12:00", false}}, "[]", "[1 2 3 1 2 3]"},
		"touching ends":           {[]gridTime{{1, "11:00", "13:00", false}}, "[1 11:00-13:00@3]", "[1 2 4 1 2 4]"},
		"before and after":        {[]gridTime{{1, "16:00", "17:00", false}, {1, "07:00", "08:00", false}}, "[1 07:00-08:00@1 1 16:00-17:00@5]", "[2 3 4 2 3 4]"},
		"overlapping share one":   {[]gridTime{{1, "11:30", "12:15", false}, {1, "12:00", "12:45", false}, {1, "11:15", "11:40", false}}, "[1 11:15-12:45@3]", "[1 2 4 1 2 4]"},
		"contained in another":    {[]gridTime{{1, "11:15", "12:45", false}, {1, "11:30", "12:00", false}}, "[1 11:15-12:45@3]", "[1 2 4 1 2 4]"},
		"two in one gap":          {[]gridTime{{1, "12:00", "12:30", false}, {1, "11:15", "12:00", false}}, "[1 11:15-12:00@3 1 12:00-12:30@4]", "[1 2 5 1 2 5]"},
		"weekdays share the line": {[]gridTime{{1, "11:15", "12:00", false}, {2, "11:30", "12:30", false}}, "[1 11:15-12:00@3 2 11:30-12:30@3]", "[1 2 4 1 2 4]"},
		"over a fixed block":      {[]gridTime{{2, "10:15", "10:45", false}}, "[2 10:15-10:45@3]", "[1 2 4 1 2 4]"},
		"coaching beside a block": {[]gridTime{{2, "10:15", "10:45", true}}, "[]", "[1 2 3 1 2 3]"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			windows, times := grid(), slices.Clone(c.times)
			extra := []string{}
			for _, x := range extraWindows(windows, times) {
				if x.Position != 0 || x.Fixed {
					t.Errorf("no extra window: %v", x)
				}
				extra = append(extra, fmt.Sprintf("%d %s-%s@%d", x.Weekday, x.StartsAt, x.EndsAt, x.Row))
			}
			rows := []int32{}
			for _, x := range windows {
				rows = append(rows, x.Row)
			}
			if got := fmt.Sprint(extra); got != c.extra {
				t.Errorf("extra windows %s, want %s", got, c.extra)
			}
			if got := fmt.Sprint(rows); got != c.rows {
				t.Errorf("rows %s, want %s", got, c.rows)
			}
			if !slices.Equal(times, c.times) {
				t.Error("the times given are changed")
			}
		})
	}
}
