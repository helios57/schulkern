package meals

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// CalendarSource puts the days on which a student eats at school into her calendar (ADR-24, CalendarSource; REQ-CUST-COMM-008): one entry for
// each day without a time, never the menu, which may say something about her health or faith, and never what it costs.
type CalendarSource struct{}

// StudentEvents are the meals from a day to the end of the last school year there is, without the cancelled ones and those of a day of absence.
func (CalendarSource) StudentEvents(ctx context.Context, db ical.DB, q ical.Asked, studentID string) ([]ical.Event, error) {
	r, err := readRules(ctx, db, false)
	if err != nil {
		return nil, err
	}
	st, err := readState(ctx, db, studentID, r, q.From)
	if err != nil {
		return nil, err
	}
	var last time.Time
	for _, y := range st.calendar.Years {
		if y.To.After(last) {
			last = y.To
		}
	}
	if !q.Until.IsZero() && q.Until.Before(last) {
		last = q.Until
	}
	var out []ical.Event
	for d := q.From; !d.After(last); d = d.AddDate(0, 0, 1) {
		if _, eats := st.meal(d); !eats || st.overrides[iso(d)].off() {
			continue
		}
		out = append(out, ical.Event{UID: ical.UID("meal", studentID, iso(d)), Title: i18n.CalendarMeal, Kind: ical.KindMeal, AllDay: true, Start: d, End: d})
	}
	return out, nil
}

// Live: her subscription, a meal that was cancelled or added, and the days with lunch.
func (CalendarSource) Live() []string { return []string{EventStudent, EventSettings} }

// TeacherEvents are none.
func (CalendarSource) TeacherEvents(context.Context, ical.DB, ical.Asked, string) ([]ical.Event, error) {
	return nil, nil
}
