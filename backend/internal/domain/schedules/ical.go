package schedules

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// CalendarSource puts the half-days a student attends into her calendar (ADR-24, CalendarSource; REQ-CUST-COMM-008): one entry for each school
// day, without a time, because the half-days have none. Weekends, holidays and days outside the school year have none.
type CalendarSource struct{}

// halfDayTitles are the words for a day by what she attends: the morning is 1, the afternoon 2.
var halfDayTitles = map[int]i18n.Key{1: i18n.CalendarMorning, 2: i18n.CalendarAfternoon, 3: i18n.CalendarWholeDay}

// Live: a changed timetable.
func (CalendarSource) Live() []string { return []string{EventChanged} }

// StudentEvents are the attended half-days of the days asked for, at most to the end of the last school year there is.
func (CalendarSource) StudentEvents(ctx context.Context, db ical.DB, q ical.Asked, studentID string) ([]ical.Event, error) {
	days, err := duty.SchoolDays(ctx, db, q.From, q.Until)
	if err != nil || len(days) == 0 {
		return nil, err
	}
	t, err := loadTimetable(ctx, db, studentID)
	if err != nil {
		return nil, err
	}
	var out []ical.Event
	for _, d := range days {
		list := t.from(d)
		if len(list) == 0 {
			continue // she is not at the school on that day
		}
		weekday := int(d.Weekday())
		attends := 0
		for bit, afternoon := range map[int]bool{1: false, 2: true} {
			if half := (halfdays.HalfDay{Weekday: weekday, Afternoon: afternoon}); list[0].mask&half.Mask() != 0 {
				attends |= bit
			}
		}
		if attends != 0 {
			out = append(out, ical.Event{UID: ical.UID("halfday", studentID, d.Format(time.DateOnly)), Title: halfDayTitles[attends], Kind: ical.KindLesson, AllDay: true, Start: d, End: d})
		}
	}
	return out, nil
}

// TeacherEvents are none: a teacher has no half-days.
func (CalendarSource) TeacherEvents(context.Context, ical.DB, ical.Asked, string) ([]ical.Event, error) {
	return nil, nil
}
