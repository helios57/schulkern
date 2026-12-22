package comm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/ical"
)

// CalendarSource puts the events of the school into the calendars (ADR-24, CalendarSource; REQ-CUST-COMM-002, -009): a title, a time and
// the meeting point, read as they stand at every call.
type CalendarSource struct{}

// entries runs a query of ID, title, place, day, start and end. The owner is part of the UID: in the calendar of a family the event of two
// children is two entries.
func entries(ctx context.Context, db ical.DB, owner, sql string, args ...any) ([]ical.Event, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (e ical.Event, err error) {
		var id string
		var day time.Time
		var from, to int
		if err = r.Scan(&id, &e.Summary, &e.Location, &day, &from, &to); err != nil {
			return e, err
		}
		at := func(minutes int) time.Time {
			return time.Date(day.Year(), day.Month(), day.Day(), minutes/60, minutes%60, 0, 0, clock.Zurich)
		}
		sum := sha256.Sum256([]byte(owner + "|" + id))
		e.UID, e.Start, e.End = hex.EncodeToString(sum[:16])+"@schulkern", at(from), at(to)
		return e, nil
	})
}

const eventColumns = `a.announcement_id::text, a.title, coalesce(a.place, ''), a.event_day,
	(extract(epoch FROM a.starts_at) / 60)::int, (extract(epoch FROM a.ends_at) / 60)::int`

// StudentEvents are the published events that reached the student and are not over: those she is registered for, not after she left the group, and while the
// registration is open also those nobody has answered for her. An event that takes no registration stands there for everyone.
func (CalendarSource) StudentEvents(ctx context.Context, db ical.DB, today time.Time, studentID string) ([]ical.Event, error) {
	return entries(ctx, db, studentID, `
		SELECT `+eventColumns+`
		FROM announcements a JOIN announcement_students s USING (announcement_id) LEFT JOIN announcement_responses r USING (announcement_id, student_id)
		WHERE s.student_id = $1::uuid AND s.left_on IS NULL AND a.kind = 'EVENT' AND a.state = 'PUBLISHED' AND a.event_day >= $2::date
		  AND (NOT a.registration OR coalesce(r.coming, a.register_until >= $2::date))`, studentID, iso(today))
}

// TeacherEvents are the published events the teacher wrote that are not over.
func (CalendarSource) TeacherEvents(ctx context.Context, db ical.DB, today time.Time, userID string) ([]ical.Event, error) {
	return entries(ctx, db, userID, `
		SELECT `+eventColumns+` FROM announcements a
		WHERE a.author_user_id = $1::uuid AND a.kind = 'EVENT' AND a.state = 'PUBLISHED' AND a.event_day >= $2::date`, userID, iso(today))
}
