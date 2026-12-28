// Package calendar is the CalendarSource of the epochs feature (slice 2E.2; REQ-CUST-COMM-009; UJ-15.S18, S19, E9, UJ-16.S14,
// UJ-17.E39): the confirmed modules of a student and the offerings and fixed blocks of a teacher, one event per date in the weeks of
// every epoch that is not over. An entry has a title, a time and a room, nothing else: no note, warning, comment or name of a
// participant. It reads the current state at every call, so a subscription shows a moved offering or a renamed room at the next fetch.
package calendar

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
)

// Source is the epochs feature's calendar source.
type Source struct{}

// entry is what somebody has on one date.
type entry struct {
	key, title, room string
	day              time.Time
	from, to         int // minutes after midnight
}

// reach is from when to when a calendar reads: an epoch that runs stands there from its first day on, as a subscription had it.
const reach = `
	WITH reach AS (SELECT min(lower(e.active_period)) AS first, least(max(upper(e.active_period) - 1), $3::date) AS last FROM epochs e WHERE upper(e.active_period) > $2::date),
	days AS (SELECT d AS day FROM reach, school_days(reach.first, reach.last) d)`

// studentSQL is what a student has on each date (student_lessons, the one answer): the confirmed enrolments of released offerings with a fixed time, her
// approved self modules with a time, and on a special day its offerings alone (REQ-CUST-ACAD-113).
const studentSQL = reach + `,
	lessons AS (SELECT l.day, l.lesson_id FROM reach, student_lessons(ARRAY[$1::uuid], reach.first, reach.last) l WHERE reach.first <= reach.last)
	SELECT l.lesson_id::text, d.title, d.room, l.day, (extract(epoch FROM d.starts_at) / 60)::int, (extract(epoch FROM d.ends_at) / 60)::int
	FROM lessons l JOIN days USING (day) JOIN lesson_details(ARRAY(SELECT DISTINCT lesson_id FROM lessons)) d ON d.lesson_id = l.lesson_id
	WHERE d.starts_at < d.ends_at ORDER BY l.day, d.starts_at, l.lesson_id`

// teacherSQL is what a teacher holds on each date (teacher_lessons), and the fixed blocks of the time grids her offerings sit in and of the default grid.
const teacherSQL = reach + `,
	lessons AS (SELECT l.day, l.lesson_id FROM reach, teacher_lessons(ARRAY[$1::uuid], reach.first, reach.last) l WHERE reach.first <= reach.last)
	SELECT l.lesson_id::text, d.title, d.room, l.day, (extract(epoch FROM d.starts_at) / 60)::int, (extract(epoch FROM d.ends_at) / 60)::int
	FROM lessons l JOIN days USING (day) JOIN lesson_details(ARRAY(SELECT DISTINCT lesson_id FROM lessons)) d ON d.lesson_id = l.lesson_id
	WHERE d.starts_at < d.ends_at
	UNION ALL
	SELECT w.time_window_id::text, w.label, '', days.day, (extract(epoch FROM w.starts_at) / 60)::int, (extract(epoch FROM w.ends_at) / 60)::int
	FROM time_windows w JOIN days ON extract(isodow FROM days.day) = w.weekday JOIN epochs e ON e.active_period @> days.day AND upper(e.active_period) > $2::date
	WHERE w.kind = 'FIXED' AND w.starts_at < w.ends_at
	  AND w.grid_id IN (SELECT default_time_grid_id()
	                    UNION SELECT o.grid_id FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id
	                          WHERE t.user_id = $1::uuid AND o.status = 'RELEASED')
	ORDER BY 4, 5, 1`

// StudentEvents are what the student has at a fixed time, one event per date of the epochs that are not over.
func (Source) StudentEvents(ctx context.Context, db ical.DB, q ical.Asked, studentID string) ([]ical.Event, error) {
	return events(ctx, db, studentSQL, studentID, q, "s")
}

// TeacherEvents are what the teacher holds at a fixed time and the fixed blocks of her time grids.
func (Source) TeacherEvents(ctx context.Context, db ical.DB, q ical.Asked, userID string) ([]ical.Event, error) {
	return events(ctx, db, teacherSQL, userID, q, "t")
}

// Live: her plan, an offering, a special day, and the time windows and epochs of the settings.
func (Source) Live() []string {
	return []string{plans.PlanEventType, offerings.EventType, special.EventType}
}

// events runs the query: one event per entry. A module on a holiday does not take place (school_days).
func events(ctx context.Context, db ical.DB, query, owner string, q ical.Asked, scope string) ([]ical.Event, error) {
	var until *string // a file or a subscription has no end
	if !q.Until.IsZero() {
		last := q.Until.Format(time.DateOnly)
		until = &last
	}
	rows, err := db.Query(ctx, query, owner, q.From.Format(time.DateOnly), until)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ical.Event, error) {
		var e entry
		if err := r.Scan(&e.key, &e.title, &e.room, &e.day, &e.from, &e.to); err != nil {
			return ical.Event{}, err
		}
		return ical.Event{UID: uid(scope, owner, e.key, e.day), Summary: e.title, Location: e.room, Start: at(e.day, e.from), End: at(e.day, e.to), Kind: ical.KindModule}, nil
	})
}

// at is the time of the day (minutes after midnight) on a date, in the school's time zone.
func at(day time.Time, minutes int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), minutes/60, minutes%60, 0, 0, clock.Zurich)
}

// uid is the same for the same entry on the same date and the same owner, and says nothing about them.
func uid(scope, owner, key string, day time.Time) string {
	sum := sha256.Sum256([]byte(scope + "|" + owner + "|" + key + "|" + day.Format(time.DateOnly)))
	return hex.EncodeToString(sum[:16]) + "@schulkern"
}
