package ical

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The calendar of a child (slice 8A.7; REQ-CUST-COMM-008): what every enabled feature knows about her, for one reader.

// The kinds of entry a source may name; a page shows each with an icon and its word. A source can have one of its own: the page then shows the
// entry without a word.
const (
	KindLesson     = "lesson"     // half-days of the timetable
	KindModule     = "module"     // a module of an epoch
	KindMeal       = "meal"       // lunch
	KindEvent      = "event"      // an event of the school
	KindConference = "conference" // a conference with a teacher
	KindHoliday    = "holiday"    // holidays and days off
	KindDate       = "date"       // a date of the school year
)

// Child are the entries about a student, sorted by time, in the reader's language. Whoever reads the calendar of the student is decided before:
// people.Relations, and people.RestrictedFor for whom a pickup restriction names, who gets nothing at all about her.
func (s *Sources) Child(ctx context.Context, db DB, q Asked, studentID string, l i18n.Locale) ([]Event, error) {
	out, err := s.collect(q, func(src Source) ([]Event, error) { return src.StudentEvents(ctx, db, q, studentID) })
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i] = out[i].named(l)
	}
	slices.SortStableFunc(out, func(a, b Event) int {
		return cmp.Or(a.Start.Compare(b.Start), cmp.Compare(a.Summary, b.Summary), cmp.Compare(a.UID, b.UID))
	})
	return out, nil
}

// named fills the neutral title of an entry that has no words of its own.
func (e Event) named(l i18n.Locale) Event {
	if e.Summary == "" && e.Title != "" {
		e.Summary = i18n.T(l, e.Title, nil)
	}
	return e
}

// UID is the same for the same entry and owner at every call, and says nothing about them.
func UID(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p + "|"))
	}
	return hex.EncodeToString(h.Sum(nil)[:16]) + "@schulkern"
}

// Holidays are the holidays and days off of the school's calendar (settings, ADR-22), under the names the school gave them.
type Holidays struct{}

// StudentEvents are the holidays of every school year that are not over: the same entries for every student.
func (Holidays) StudentEvents(ctx context.Context, db DB, q Asked, _ string) ([]Event, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT name, first_day, last_day FROM school_holidays WHERE year_released(academic_year_id) AND last_day >= $1::date ORDER BY first_day, last_day, name`, q.From.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (e Event, err error) {
		e.Kind, e.AllDay, e.Shared = KindHoliday, true, true
		err = r.Scan(&e.Summary, &e.Start, &e.End)
		e.UID = UID("holiday", e.Summary, e.Start.Format(time.DateOnly))
		return e, err
	})
}

// TeacherEvents are the same: the staff see the dates of the school, and the holidays are among them (REQ-CUST-COMM-020).
func (h Holidays) TeacherEvents(ctx context.Context, db DB, q Asked, userID string) ([]Event, error) {
	return h.StudentEvents(ctx, db, q, userID)
}

// Live: the school's calendar is a setting.
func (Holidays) Live() []string {
	return []string{string((&corev1.SchoolSettingsChanged{}).ProtoReflect().Descriptor().FullName())}
}
