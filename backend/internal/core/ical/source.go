package ical

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// DB is what a source reads with: a pool or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Asked is what a calendar wants to know of a source. The days are Zurich calendar days as UTC midnight.
type Asked struct {
	// From and Until are the days a page shows, both included. Until zero is a file or a subscription: everything a source has that is not over on
	// From, with the weeks gone of an epoch that runs, so that they stay in the app of whoever subscribed.
	From, Until time.Time
	// Today is the day of the call: a page can show days gone, for which it matters what holds now (an event nobody answered in time).
	Today time.Time
	// Reader is the account that reads; empty for a file of the office and for a student without an account. A conference stands only in the calendar
	// of those who go to it, and a separated parent never learns of the other's.
	Reader string
}

// holds reports whether an entry touches the days asked for.
func (q Asked) holds(e Event) bool {
	if q.Until.IsZero() {
		return true
	}
	first, last := e.Start, e.End
	if !e.AllDay {
		first, last = day(e.Start), day(e.End)
	}
	return !last.Before(q.From) && !first.After(q.Until)
}

// Source is the CalendarSource of ADR-24: what an enabled feature puts into the calendars. It reads the current state at every call
// (a subscription is never a copy) and returns only a title, a time and a room: no note, warning, comment or name of a participant. What it
// returns beside the days asked for is left out.
type Source interface {
	// StudentEvents are the entries about the student.
	StudentEvents(ctx context.Context, db DB, q Asked, studentID string) ([]Event, error)
	// TeacherEvents are the entries of a member of the staff: what she teaches, the fixed blocks and the dates of the school.
	TeacherEvents(ctx context.Context, db DB, q Asked, userID string) ([]Event, error)
	// Live are the types of the live events after which the entries can be other ones.
	Live() []string
}

// Sources are the sources of the enabled features. The zero value is ready and holds none: every calendar is then empty.
type Sources struct {
	list []Source
}

// Add registers a source; the composition root does it once at start, before the first call.
func (s *Sources) Add(src Source) {
	s.list = append(s.list, src)
}

// Live are the types of the live events after which a calendar can hold something else.
func (s *Sources) Live() []string {
	var out []string
	if s != nil {
		for _, src := range s.list {
			out = append(out, src.Live()...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// collect asks every source and keeps what touches the days asked for.
func (s *Sources) collect(q Asked, ask func(Source) ([]Event, error)) ([]Event, error) {
	var out []Event
	if s == nil {
		return out, nil
	}
	for _, src := range s.list {
		events, err := ask(src)
		if err != nil {
			return nil, err
		}
		for _, e := range events {
			if q.holds(e) {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// teacher collects the events of every source for a teacher.
func (s *Sources) teacher(ctx context.Context, db DB, today time.Time, userID string) ([]Event, error) {
	q := Asked{From: today, Today: today, Reader: userID}
	return s.collect(q, func(src Source) ([]Event, error) { return src.TeacherEvents(ctx, db, q, userID) })
}
