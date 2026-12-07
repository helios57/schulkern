package clock

import (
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
