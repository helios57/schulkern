package schedules_test

import (
	"context"
	"testing"
	"time"
)

// Presence with the feature on is the approved timetable, cut to the days asked for; with it off nothing is known, so everyone
// attends every half-day (ADR-24).
func TestPresence(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	leo, ben := s.student("Leo", "Keller"), s.student("Ben", "Aeschlimann")
	req := s.mustAsk(s.as("Mirjam Keller"), leo, leoPlus, date(2026, 11, 2))
	s.mustApprove(req.Id, "")
	from, to := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)

	off, _ := s.start(false)
	if got, err := off.Attended(ctx, s.pool, []string{leo, ben}, from, to); err != nil || len(got) != 0 {
		t.Errorf("the feature is off: %v, %v", got, err)
	}
	on, _ := s.start(true)
	got, err := on.Attended(ctx, s.pool, []string{leo, ben}, from, to)
	if err != nil {
		t.Fatal(err)
	}
	var text string
	for _, p := range got[leo] {
		text += p.From.Format(time.DateOnly) + ".." + p.To.Format(time.DateOnly) + " " + p.Attends.String() + "\n"
	}
	if want := "2026-10-26..2026-11-02 " + leoWeek + "\n2026-11-02..2026-12-19 " + leoPlus + "\n"; text != want {
		t.Errorf("Leo attends:\n%swant\n%s", text, want)
	}
	if len(got[ben]) != 0 {
		t.Errorf("Ben has no timetable: %v", got[ben])
	}
	s.exec(`ALTER TABLE student_weekly_schedules RENAME TO gone`)
	if _, err := on.Attended(ctx, s.pool, []string{leo}, from, to); err == nil {
		t.Error("the timetables cannot be read, and nobody says so")
	}
}
