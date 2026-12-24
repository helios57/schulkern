package meals_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/domain/meals"
)

// Who is there at midday because she eats (slice 7B.3, REQ-CUST-SAFE-013): on the weekdays of her subscription, while her site serves lunch.
func TestLunching(t *testing.T) {
	l := newLunch(t)
	l.sites()
	l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	eats := func(d int, students ...string) bool {
		t.Helper()
		got, err := meals.Lunching(context.Background(), l.pool, time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC), students)
		if err != nil {
			t.Fatal(err)
		}
		return got[l.leo]
	}
	if !eats(3, l.leo) || eats(3, l.student("Emma", "Vogel")) || eats(4, l.leo) || !eats(5, l.leo) || eats(7, l.leo) {
		t.Errorf("he eats on Tuesday %t, Wednesday %t, Thursday %t, Saturday %t", eats(3, l.leo), eats(4, l.leo), eats(5, l.leo), eats(7, l.leo))
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := meals.Lunching(gone, l.pool, time.Time{}, nil); err == nil {
		t.Error("who eats without a database")
	}
}
