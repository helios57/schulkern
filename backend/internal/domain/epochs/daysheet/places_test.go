package daysheet_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/daysheet"
)

// At which other site a child has a module (slice 7B.3, REQ-CUST-SAFE-013): with a fixed time in a room of the other site, on its weekday, in its epoch.
func TestPlaces(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	noah, tim := s.student("Noah", "Stucki"), s.student("Tim", "Aebi")
	workshop, free := s.offering("Mathematik: Prozentrechnen", 1, 4, 5), s.offering("Mathematik: Prozentrechnen", 0, 0, 0)
	s.enrol(workshop, noah)
	s.enrol(free, tim)
	home := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	other := s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	monday := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	ask := func(day time.Time) string {
		t.Helper()
		got, err := daysheet.Places{}.Elsewhere(context.Background(), s.pool, day, []string{noah, tim})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 {
			return ""
		}
		x := got[0]
		return fmt.Sprintf("%d %t %t %s-%s", len(got), x.StudentID == noah, x.SiteID == other, x.From, x.Until)
	}
	if got := ask(monday); got != "" {
		t.Errorf("at the site of her class (%s): %s", home, got)
	}
	s.exec(`WITH r AS (INSERT INTO rooms (name, site_id) VALUES ('Werkstatt Lernwil', $1::uuid) RETURNING room_id) UPDATE module_offerings SET room_id = (SELECT room_id FROM r)`, other)
	times := s.id(`SELECT to_char(min(starts_at), 'HH24:MI') || '-' || to_char(max(ends_at), 'HH24:MI') FROM time_windows WHERE grid_id = default_time_grid_id() AND weekday = 1 AND position IN (4, 5)`)
	if got := ask(monday); got != "1 true true "+times {
		t.Errorf("in the workshop: %s, want %s", got, times)
	}
	if got := ask(monday.AddDate(0, 0, 1)) + ask(time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)); got != "" {
		t.Errorf("on another day or in another epoch: %s", got)
	}
	s.exec(`DELETE FROM enrolments WHERE offering_id = $1::uuid`, workshop)
	if got := ask(monday); got != "" {
		t.Errorf("no longer enrolled: %s", got)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (daysheet.Places{}).Elsewhere(gone, s.pool, monday, []string{noah}); err == nil {
		t.Error("the places without a database")
	}
}
