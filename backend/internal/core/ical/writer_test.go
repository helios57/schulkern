package ical

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/helios57/schulkern/backend/internal/clock"
)

var update = flag.Bool("update", false, "write the golden file")

func at(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, clock.Zurich)
}

// unfold joins the continuation lines (RFC 5545 §3.1) and returns the content lines.
func unfold(t *testing.T, file []byte) []string {
	t.Helper()
	if !bytes.HasSuffix(file, []byte("\r\n")) || bytes.Contains(bytes.ReplaceAll(file, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatal("every line must end with CR LF and none with a bare LF")
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSuffix(string(file), "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Errorf("a line of %d octets: %q", len(l), l)
		}
		if strings.HasPrefix(l, " ") && len(out) > 0 {
			out[len(out)-1] += l[1:]
			continue
		}
		out = append(out, l)
	}
	return out
}

func sample() []Event {
	return []Event{
		{UID: "a1@schulkern", Summary: "Holzwerkstatt II", Location: "Holzwerkstatt", Start: at(2026, time.October, 27, 13, 30), End: at(2026, time.October, 27, 15, 45)},
		{UID: "a2@schulkern", Summary: "Nora: Geografie, Alpen; Gruppe \\1 · G2", Start: at(2026, time.October, 24, 8, 0), End: at(2026, time.October, 24, 8, 45)},
		{UID: "a3@schulkern", Summary: "Montag", Start: at(2026, time.October, 26, 8, 0), End: at(2026, time.October, 26, 8, 45)},
	}
}

// UJ-15.S18: the file is valid RFC 5545 and pinned by a golden file.
func TestWrite_matchesTheGoldenFile(t *testing.T) {
	got := Write("Schulkern", sample(), time.Date(2026, time.October, 6, 7, 0, 0, 0, time.UTC))
	golden := filepath.Join("testdata", "calendar.golden.ics")
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/core/ical -update to write it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("the file differs from %s (run go test ./internal/core/ical -update after checking it):\n%s", golden, got)
	}
	lines := unfold(t, got)
	for _, must := range []string{"BEGIN:VCALENDAR", "VERSION:2.0", "TZID:Europe/Zurich", "END:VCALENDAR",
		"DTSTART;TZID=Europe/Zurich:20261027T133000", "DTEND;TZID=Europe/Zurich:20261027T154500", "LOCATION:Holzwerkstatt",
		"DTSTAMP:20261006T070000Z", `SUMMARY:Nora: Geografie\, Alpen\; Gruppe \\1 · G2`} {
		if !contains(lines, must) {
			t.Errorf("the file lacks %q", must)
		}
	}
	if contains(lines, "LOCATION:") {
		t.Error("an event without a room has no LOCATION")
	}
}

func contains(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

// A time is the wall clock of Zurich on both sides of the change on 25.10.2026: 13:30 stays 13:30.
func TestWrite_theWallClockHoldsAcrossTheChangeOfTime(t *testing.T) {
	file := string(Write("x", sample(), time.Now()))
	for _, want := range []string{"DTSTART;TZID=Europe/Zurich:20261024T080000", "DTSTART;TZID=Europe/Zurich:20261026T080000"} {
		if !strings.Contains(file, want) {
			t.Errorf("no %q", want)
		}
	}
	// An instant in UTC is written as the wall clock too.
	utc := Event{UID: "u", Summary: "s", Start: time.Date(2026, time.October, 26, 7, 0, 0, 0, time.UTC), End: time.Date(2026, time.October, 26, 8, 0, 0, 0, time.UTC)}
	if f := string(Write("x", []Event{utc}, time.Now())); !strings.Contains(f, "DTSTART;TZID=Europe/Zurich:20261026T080000") {
		t.Errorf("UTC 07:00 is 08:00 in Zurich in winter time:\n%s", f)
	}
}

// The rules of the VTIMEZONE are the ones of the time zone database: the last Sunday of March and of October, at 01:00 UTC.
func TestTimezone_followsTheTimeZoneDatabase(t *testing.T) {
	for _, want := range []string{"RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU", "RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU",
		"TZOFFSETFROM:+0200\r\nTZOFFSETTO:+0100", "TZOFFSETFROM:+0100\r\nTZOFFSETTO:+0200", "DTSTART:19701025T030000", "DTSTART:19700329T020000"} {
		if !strings.Contains(timezone, want) {
			t.Errorf("the VTIMEZONE lacks %q", want)
		}
	}
	lastSunday := func(y int, m time.Month) time.Time {
		d := time.Date(y, m+1, 0, 1, 0, 0, 0, time.UTC) // the last day of the month at 01:00 UTC
		for d.Weekday() != time.Sunday {
			d = d.AddDate(0, 0, -1)
		}
		return d
	}
	offset := func(t time.Time) int { _, o := t.In(clock.Zurich).Zone(); return o }
	for y := 2020; y <= 2040; y++ {
		spring, autumn := lastSunday(y, time.March), lastSunday(y, time.October)
		if offset(spring.Add(-time.Second)) != 3600 || offset(spring) != 7200 {
			t.Errorf("%d: the change to summer time is not on %s at 01:00 UTC", y, spring.Format(time.DateOnly))
		}
		if offset(autumn.Add(-time.Second)) != 7200 || offset(autumn) != 3600 {
			t.Errorf("%d: the change to winter time is not on %s at 01:00 UTC", y, autumn.Format(time.DateOnly))
		}
	}
	// The change of 2026 is Sunday 25.10., the one the journey names.
	if d := lastSunday(2026, time.October); d.Day() != 25 {
		t.Errorf("the last Sunday of October 2026 is the %d.", d.Day())
	}
}

func TestFold_cutsAt75OctetsWithoutSplittingACharacter(t *testing.T) {
	long := strings.Repeat("Äpfel und Birnen, ", 20) + "Ende"
	var b bytes.Buffer
	fold(&b, "SUMMARY:"+escape(long))
	for _, l := range strings.Split(strings.TrimSuffix(b.String(), "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Errorf("a line of %d octets", len(l))
		}
		if !utf8.ValidString(l) {
			t.Errorf("a cut inside a character: %q", l)
		}
	}
	file := unfold(t, []byte(b.String()))
	if len(file) != 1 || file[0] != "SUMMARY:"+escape(long) {
		t.Errorf("unfolding does not give the line back: %q", file)
	}
	if got := escape("a,b;c\\d\ne"); got != `a\,b\;c\\d\ne` {
		t.Errorf("escape: %q", got)
	}
	// A line of exactly 75 octets is not folded; one of 76 is.
	var exact, over bytes.Buffer
	fold(&exact, strings.Repeat("x", 75))
	fold(&over, strings.Repeat("x", 76))
	if strings.Count(exact.String(), "\r\n") != 1 || strings.Count(over.String(), "\r\n") != 2 {
		t.Errorf("exact %q, over %q", exact.String(), over.String())
	}
}
