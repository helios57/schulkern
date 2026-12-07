package clock

import (
	"sync"
	"testing"
	"time"
)

func TestSystemClock_isZurichWallClock(t *testing.T) {
	before := time.Now()
	got := SystemClock{}.Now()
	after := time.Now()

	if got.Location() != Zurich {
		t.Fatalf("location = %v, want Europe/Zurich", got.Location())
	}
	if got.Before(before) || got.After(after) {
		t.Fatalf("Now() = %v, want between %v and %v", got, before, after)
	}
}

// Both DST days of 2027 (REQ-TECH-SYS-007): the wall clock jumps, the instant does not.
func TestFakeClock_daylightSavingDays(t *testing.T) {
	cases := []struct {
		name       string
		start      time.Time
		wantBefore string
		wantAfter  string
	}{
		{"spring forward", time.Date(2027, 3, 28, 1, 30, 0, 0, Zurich), "01:30 +0100", "03:30 +0200"},
		{"fall back", time.Date(2027, 10, 31, 2, 30, 0, 0, time.FixedZone("CEST", 2*3600)), "02:30 +0200", "02:30 +0100"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewFakeClock(tc.start)
			if got := c.Now().Format("15:04 -0700"); got != tc.wantBefore {
				t.Fatalf("before: %s, want %s", got, tc.wantBefore)
			}
			after := c.Advance(time.Hour)
			if got := after.Format("15:04 -0700"); got != tc.wantAfter {
				t.Fatalf("after one hour: %s, want %s", got, tc.wantAfter)
			}
			if d := after.Sub(tc.start); d != time.Hour {
				t.Fatalf("elapsed = %v, want 1h", d)
			}
		})
	}
}

func TestFakeClock_setConvertsToZurich(t *testing.T) {
	c := NewFakeClock(time.Date(2026, 8, 17, 6, 0, 0, 0, time.UTC))
	if got := c.Now().Format("2006-01-02 15:04 MST"); got != "2026-08-17 08:00 CEST" {
		t.Fatalf("Now() = %s", got)
	}
	c.Set(time.Date(2026, 12, 24, 23, 30, 0, 0, time.UTC))
	if got := c.Now().Format("2006-01-02 15:04 MST"); got != "2026-12-25 00:30 CET" {
		t.Fatalf("after Set: %s", got)
	}
	c.Advance(-time.Hour)
	if got := c.Now().Format("2006-01-02 15:04"); got != "2026-12-24 23:30" {
		t.Fatalf("after Advance(-1h): %s", got)
	}
}

// Readers and writers on different goroutines: the race detector (CI and
// ci/gates.sh run with -race) fails this test if the mutex is removed.
func TestFakeClock_concurrentUse(t *testing.T) {
	start := time.Date(2026, 8, 17, 8, 0, 0, 0, Zurich)
	c := NewFakeClock(start)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 1000 {
				c.Advance(time.Second)
				_ = c.Now()
			}
		})
	}
	wg.Wait()
	if got := c.Now().Sub(start); got != 8000*time.Second {
		t.Fatalf("advanced by %v, want 8000s", got)
	}
}
