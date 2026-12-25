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

func TestPeriod_misses(t *testing.T) {
	am, pm := halfdays.HalfDay{Weekday: 2}.Mask(), halfdays.HalfDay{Weekday: 2, Afternoon: true}.Mask()
	added, err := halfdays.ParseMiddays("01000")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		attends      halfdays.Mask
		added        halfdays.Middays
		starts, ends string
		want         halfdays.Mask
	}{
		{am, 0, "12:15", "12:45", pm}, {am, added, "12:15", "12:45", 0}, {am, added, "11:30", "13:30", 0}, {am, added, "13:15", "14:00", pm},
		{pm, added, "11:45", "12:15", am}, {pm, added, "12:00", "12:15", 0}, {am | pm, 0, "11:30", "14:00", 0}, {0, added, "12:15", "12:45", pm},
	} {
		got := halfdays.Period{Attends: c.attends, Added: c.added}.Misses(2, c.starts, c.ends, "12:15", "12:00", "13:30")
		if got != c.want {
			t.Errorf("%s %s to %s: %s, want %s", c.attends, c.starts, c.ends, got, c.want)
		}
	}
	// Away is who could attend no part of a block; whoever could a part of it is not, and nobody is at the weekend.
	for _, c := range []struct {
		week         halfdays.Period
		day          int
		starts, ends string
		want         bool
	}{
		{halfdays.Period{Attends: am}, 2, "09:00", "10:00", false}, {halfdays.Period{Attends: am}, 2, "13:30", "14:30", true}, {halfdays.Period{Attends: am}, 2, "11:30", "13:30", false},
		{halfdays.Period{Attends: am}, 2, "12:15", "12:45", true}, {halfdays.Period{Attends: am, Added: added}, 2, "12:15", "12:45", false}, {halfdays.Period{Attends: am}, 3, "09:00", "10:00", true},
		{halfdays.Period{}, 6, "09:00", "10:00", false}, {halfdays.EveryHalfDay(), 5, "13:30", "14:30", false},
	} {
		if got := c.week.Away(c.day, c.starts, c.ends, "12:15", "12:00", "13:30"); got != c.want {
			t.Errorf("%s day %d %s to %s: away %v", c.week.Attends, c.day, c.starts, c.ends, got)
		}
	}
	if got := (halfdays.Period{Attends: am, Added: added}).Misses(2, "12:15", "12:45", "12:15", "", ""); got != pm {
		t.Errorf("a school without a midday: %s", got)
	}
}
