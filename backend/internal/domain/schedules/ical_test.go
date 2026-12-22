package schedules_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// REQ-CUST-COMM-008: the half-days in the calendar, a word for each school day.
func TestCalendarSource_theHalfDays(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	from := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	list := func(day time.Time, n int) string {
		t.Helper()
		got, err := schedules.CalendarSource{}.StudentEvents(context.Background(), s.pool, ical.Asked{From: day}, leo)
		if err != nil {
			t.Fatal(err)
		}
		words := map[i18n.Key]string{i18n.CalendarMorning: "am", i18n.CalendarAfternoon: "pm", i18n.CalendarWholeDay: "day"}
		var out []string
		for _, e := range got[:min(n, len(got))] {
			if !e.AllDay || e.Kind != "lesson" || e.Location != "" || e.Summary != "" || !e.Start.Equal(e.End) {
				t.Errorf("%+v", e)
			}
			out = append(out, e.Start.Format("2.1. ")+words[e.Title])
		}
		return strings.Join(out, ", ")
	}
	// Monday to Thursday, never on a Friday; the autumn holidays run from the 12th to the 23rd.
	if got := list(from(2026, 10, 5), 6); got != "5.10. am, 6.10. day, 7.10. am, 8.10. day, 26.10. am, 27.10. day" {
		t.Error(got)
	}
	// Approved from Monday 2 November on: Friday morning too.
	r := s.mustAsk(s.as("Mirjam Keller"), leo, leoPlus, date(2026, 11, 2))
	if got := list(from(2026, 10, 29), 5); got != "29.10. day, 2.11. am, 3.11. day, 4.11. am, 5.11. day" {
		t.Errorf("while it waits nothing changes: %s", got)
	}
	s.mustApprove(r.Id, "")
	if got := list(from(2026, 10, 29), 6); got != "29.10. day, 2.11. am, 3.11. day, 4.11. am, 5.11. day, 6.11. am" {
		t.Error(got)
	}
	// The last school day is Friday 2 July 2027.
	if got := list(from(2027, 7, 1), 9); got != "1.7. day, 2.7. am" {
		t.Error(got)
	}
	if got := list(from(2027, 7, 3), 9); got != "" {
		t.Errorf("the summer: %s", got)
	}
	if got, err := (schedules.CalendarSource{}).TeacherEvents(context.Background(), s.pool, ical.Asked{From: from(2026, 10, 5)}, s.user("Lukas Meier")); err != nil || len(got) != 0 {
		t.Errorf("a teacher: %v %v", got, err)
	}
}
