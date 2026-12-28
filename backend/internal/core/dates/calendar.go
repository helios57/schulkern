package dates

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/ical"
)

// CalendarSource puts the released dates into the calendars of the people they are for (ADR-24, CalendarSource; REQ-CUST-COMM-020): the page of a child
// and the subscriptions of the families and the staff. The holidays are ical.Holidays.
type CalendarSource struct{ Clock clock.Clock }

// Live: a date that changed.
func (CalendarSource) Live() []string { return []string{EventType} }

// StudentEvents are the dates for the parents that hold for the child.
func (CalendarSource) StudentEvents(ctx context.Context, db ical.DB, q ical.Asked, studentID string) ([]ical.Event, error) {
	return entries(ctx, db, q, func(yearID string, list []Date) ([]Date, error) {
		of, err := pupils(ctx, db, yearID, list, []string{studentID})
		if err != nil {
			return nil, err
		}
		var out []Date
		for i, d := range list {
			if !d.TeamOnly && len(of[i]) > 0 {
				out = append(out, d)
			}
		}
		return out, nil
	})
}

// TeacherEvents are the dates of the places where the member of the staff works and those she is entered on; the office has all but the meetings of others. A calendar never says who is there: it
// can be opened by anybody who has its address.
func (c CalendarSource) TeacherEvents(ctx context.Context, db ical.DB, q ical.Asked, userID string) ([]ical.Event, error) {
	var office bool
	if err := db.QueryRow(ctx, `SELECT coalesce((SELECT roles_at(user_id, roles, $2) & $3 <> 0 FROM users WHERE user_id = $1::uuid), false)`,
		userID, c.Clock.Now(), int32(authz.Office)).Scan(&office); err != nil {
		return nil, fmt.Errorf("dates: reading the roles: %w", err)
	}
	works, err := worksAt(ctx, db, userID)
	if err != nil {
		return nil, err
	}
	return entries(ctx, db, q, func(_ string, list []Date) ([]Date, error) {
		return slices.DeleteFunc(list, func(d Date) bool { return !(office && !d.Meeting) && !d.forStaff(userID, works) }), nil
	})
}

// entries are the released dates of every school year that are not over on the first day asked for, those that seen keeps.
func entries(ctx context.Context, db ical.DB, q ical.Asked, seen func(yearID string, list []Date) ([]Date, error)) ([]ical.Event, error) {
	rows, err := db.Query(ctx, `SELECT `+dateColumns+` FROM school_dates d WHERE NOT d.draft AND year_released(d.academic_year_id) AND d.last_day >= $1::date ORDER BY d.academic_year_id, d.first_day, d.date_id`, command.ISO(q.From))
	if err != nil {
		return nil, fmt.Errorf("dates: reading for a calendar: %w", err)
	}
	all, err := pgx.CollectRows(rows, scanDate)
	if err != nil {
		return nil, fmt.Errorf("dates: reading for a calendar: %w", err)
	}
	var out []ical.Event
	for len(all) > 0 {
		n := slices.IndexFunc(all, func(d Date) bool { return d.YearID != all[0].YearID })
		if n < 0 {
			n = len(all)
		}
		kept, err := seen(all[0].YearID, slices.Clone(all[:n]))
		if err != nil {
			return nil, err
		}
		for _, d := range kept {
			out = append(out, event(d))
		}
		all = all[n:]
	}
	return out, nil
}

// event is a date in a calendar. One with an open end takes an hour, and one of several days whose times are not both known takes them whole.
func event(d Date) ical.Event {
	e := ical.Event{UID: ical.UID("date", d.ID), Summary: d.Title, Location: d.Place, Kind: ical.KindDate, Shared: true, AllDay: true, Start: d.First, End: d.Last}
	at := func(day time.Time, text string) time.Time {
		t, _ := time.Parse("15:04", text)
		return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, clock.Zurich)
	}
	switch {
	case d.End != "":
		e.AllDay, e.Start, e.End = false, at(d.First, d.Start), at(d.Last, d.End)
	case d.Start != "" && d.First.Equal(d.Last):
		e.AllDay, e.Start = false, at(d.First, d.Start)
		e.End = e.Start.Add(time.Hour)
	}
	return e
}
