package bus_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// REQ-CUST-OPS-002: who reports a child absent reads which line she would have taken, and that the bus has to be told; a day without a ride
// says nothing.
func TestEffects_ofAnAbsence(t *testing.T) {
	d := newDepot(t)
	r := d.save(d.north())
	mael := d.student("Mael", "Wyss")
	d.mustSet(mael, day(2026, 11, 17), 0, ride(2, out, now(r).Stops[0]))
	ask := func(day int, h presence.Halves, l i18n.Locale) []presence.Effect {
		t.Helper()
		got, err := bus.Effects().AbsenceEffects(context.Background(), d.pool, d.clock.Now(), presence.AbsencePlan{StudentID: mael, Locale: l,
			Days: []presence.DayChange{{Day: time.Date(2026, 11, day, 0, 0, 0, 0, time.UTC), After: h}}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := ask(24, presence.Whole, i18n.DeCH); len(got) != 1 || got[0].Title != "Schulbus" || got[0].Text != "Fahrten an diesen Tagen: Route Nord." || got[0].Warning != "Der Bus erfährt noch nichts von selbst. Bitte sag ihm ab." {
		t.Errorf("Tuesday: %v", got)
	}
	for what, got := range map[string][]presence.Effect{
		"the afternoon, but she rides in the morning": ask(24, presence.Halves{Afternoon: true}, i18n.En),
		"Wednesday": ask(25, presence.Whole, i18n.En),
	} {
		if len(got) != 0 {
			t.Errorf("%s: %v", what, got)
		}
	}
	d.exec(`DROP TABLE bus_riders, bus_subscriptions CASCADE`)
	if _, err := bus.Effects().AbsenceEffects(context.Background(), d.pool, d.clock.Now(), presence.AbsencePlan{StudentID: mael}); err == nil {
		t.Error("a failed query says nothing")
	}
}
