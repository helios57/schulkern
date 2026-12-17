package ical

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// DB is what a source reads with: a pool or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Source is the CalendarSource of ADR-24: what an enabled feature puts into the calendars. It reads the current state at every call
// (a subscription is never a copy), returns only entries with a fixed time, and only a title, a time and a room: no note, warning,
// comment or name of a participant. Today is the Zurich calendar day as UTC midnight; a source returns the events of the epochs
// or periods that are not over.
type Source interface {
	// StudentEvents are the confirmed entries of the student.
	StudentEvents(ctx context.Context, db DB, today time.Time, studentID string) ([]Event, error)
	// TeacherEvents are the entries of the teacher: what she teaches and the fixed blocks.
	TeacherEvents(ctx context.Context, db DB, today time.Time, userID string) ([]Event, error)
}

// Sources are the sources of the enabled features. The zero value is ready and holds none: every calendar is then empty.
type Sources struct {
	list []Source
}

// Add registers a source; the composition root does it once at start, before the first call.
func (s *Sources) Add(src Source) {
	s.list = append(s.list, src)
}

// student collects the events of every source for a student.
func (s *Sources) student(ctx context.Context, db DB, today time.Time, studentID string) ([]Event, error) {
	var out []Event
	if s == nil {
		return out, nil
	}
	for _, src := range s.list {
		events, err := src.StudentEvents(ctx, db, today, studentID)
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
	}
	return out, nil
}

// teacher collects the events of every source for a teacher.
func (s *Sources) teacher(ctx context.Context, db DB, today time.Time, userID string) ([]Event, error) {
	var out []Event
	if s == nil {
		return out, nil
	}
	for _, src := range s.list {
		events, err := src.TeacherEvents(ctx, db, today, userID)
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
	}
	return out, nil
}
