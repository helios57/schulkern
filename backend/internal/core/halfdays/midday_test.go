package halfdays_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
)

// The rule of the midday, every case of a day, on a Monday and on a Friday (REQ-CUST-ACAD-003).
func TestMiddays_theRule(t *testing.T) {
	for _, c := range []struct {
		name               string
		morning, afternoon bool
		added              bool
		there, kept        bool
	}{
		{"both", true, true, false, true, false},
		{"both, and added all the same", true, true, true, true, false},
		{"morning", true, false, false, false, false},
		{"morning, added", true, false, true, true, true},
		{"afternoon", false, true, false, false, false},
		{"afternoon, added", false, true, true, true, true},
		{"free", false, false, false, false, false},
		{"free, added", false, false, true, false, false},
	} {
		for _, day := range []int{1, 5} {
			var week halfdays.Mask
			if c.morning {
				week |= halfdays.HalfDay{Weekday: day}.Mask()
			}
			if c.afternoon {
				week |= halfdays.HalfDay{Weekday: day, Afternoon: true}.Mask()
			}
			var added halfdays.Middays
			if c.added {
				added = 1 << (day - 1)
			}
			if got := week.Middays(added).Has(day); got != c.there {
				t.Errorf("%s, weekday %d: there at midday %v", c.name, day, got)
			}
			if got := week.Keep(added).Has(day); got != c.kept {
				t.Errorf("%s, weekday %d: kept %v", c.name, day, got)
			}
			if other := 6 - day; week.Middays(added).Has(other) {
				t.Errorf("%s, weekday %d: weekday %d as well", c.name, day, other)
			}
		}
	}
	if halfdays.All.Middays(0).String() != "11111" || halfdays.All.Middays(0).Has(0) || halfdays.All.Middays(0).Has(6) {
		t.Error("the full week has five middays, Monday to Friday")
	}
}

func TestParseMiddays(t *testing.T) {
	for _, s := range []string{"00000", "10010", "11111"} {
		if m, err := halfdays.ParseMiddays(s); err != nil || m.String() != s {
			t.Errorf("%s: %s, %v", s, m, err)
		}
	}
	for _, s := range []string{"", "1111", "111111", "1100x"} {
		if _, err := halfdays.ParseMiddays(s); err == nil {
			t.Errorf("%q is no set of middays", s)
		}
	}
}
