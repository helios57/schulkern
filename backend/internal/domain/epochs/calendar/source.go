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
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
)

// Source is the epochs feature's calendar source.
type Source struct{}

// entry is one weekly entry of an epoch before it is spread over the epoch's days.
type entry struct {
	key, title, room string
	weekday          int
	from, to         int // minutes after midnight
	first, last      time.Time
}

// modules is a student's weekly entries: the confirmed enrolments of released offerings with a fixed time (the windows of the
// offering's grid, or its own start and end) and her approved self modules with a time.
const studentSQL = `
	SELECT o.offering_id::text,
	       m.title || coalesce(' · ' || o.group_label, ''),
	       coalesce(r.name, ''),
	       o.weekday,
	       (extract(epoch FROM coalesce(o.starts_at, w1.starts_at)) / 60)::int,
	       (extract(epoch FROM coalesce(o.ends_at, w2.ends_at)) / 60)::int,
	       lower(e.active_period), upper(e.active_period) - 1
	FROM enrolments en
	     JOIN epoch_plans pl ON pl.plan_id = en.plan_id
	     JOIN module_offerings o ON o.offering_id = en.offering_id
	     JOIN modules m ON m.module_id = o.module_id
	     JOIN epochs e ON e.epoch_id = o.epoch_id
	     LEFT JOIN rooms r ON r.room_id = o.room_id
	     LEFT JOIN time_windows w1 ON w1.grid_id = o.grid_id AND w1.weekday = o.weekday AND w1.position = o.first_window
	     LEFT JOIN time_windows w2 ON w2.grid_id = o.grid_id AND w2.weekday = o.weekday AND w2.position = o.last_window
	WHERE pl.student_id = $1::uuid AND en.status = 'CONFIRMED' AND NOT en.quiet AND o.status = 'RELEASED' AND o.weekday IS NOT NULL
	  AND upper(e.active_period) > $2::date
	UNION ALL
	SELECT s.self_module_id::text, s.title, '', s.weekday,
	       (extract(epoch FROM w.starts_at) / 60)::int, (extract(epoch FROM w.ends_at) / 60)::int,
	       lower(e.active_period), upper(e.active_period) - 1
	FROM self_modules s
	     JOIN epochs e ON e.epoch_id = s.epoch_id
	     JOIN time_windows w ON w.grid_id = s.grid_id AND w.weekday = s.weekday AND w.position = s.window_position
	WHERE s.student_id = $1::uuid AND s.state = 'APPROVED' AND s.weekday IS NOT NULL
	  AND upper(e.active_period) > $2::date`

// teacherSQL is a teacher's weekly entries: the released offerings she teaches with a fixed time, and the fixed blocks of the time
// grids her offerings sit in and of the default grid, in every epoch that is not over.
const teacherSQL = `
	SELECT o.offering_id::text,
	       m.title || coalesce(' · ' || o.group_label, ''),
	       coalesce(r.name, ''),
	       o.weekday,
	       (extract(epoch FROM coalesce(o.starts_at, w1.starts_at)) / 60)::int,
	       (extract(epoch FROM coalesce(o.ends_at, w2.ends_at)) / 60)::int,
	       lower(e.active_period), upper(e.active_period) - 1
	FROM module_offering_teachers t
	     JOIN module_offerings o ON o.offering_id = t.offering_id
	     JOIN modules m ON m.module_id = o.module_id
	     JOIN epochs e ON e.epoch_id = o.epoch_id
	     LEFT JOIN rooms r ON r.room_id = o.room_id
	     LEFT JOIN time_windows w1 ON w1.grid_id = o.grid_id AND w1.weekday = o.weekday AND w1.position = o.first_window
	     LEFT JOIN time_windows w2 ON w2.grid_id = o.grid_id AND w2.weekday = o.weekday AND w2.position = o.last_window
	WHERE t.user_id = $1::uuid AND o.status = 'RELEASED' AND o.weekday IS NOT NULL
	  AND upper(e.active_period) > $2::date
	UNION ALL
	SELECT w.time_window_id::text, w.label, '', w.weekday,
	       (extract(epoch FROM w.starts_at) / 60)::int, (extract(epoch FROM w.ends_at) / 60)::int,
	       lower(e.active_period), upper(e.active_period) - 1
	FROM time_windows w, epochs e
	WHERE w.kind = 'FIXED' AND upper(e.active_period) > $2::date
	  AND w.grid_id IN (SELECT default_time_grid_id()
	                    UNION SELECT o.grid_id FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id
	                          WHERE t.user_id = $1::uuid AND o.status = 'RELEASED')`

// StudentEvents are the confirmed modules of the student with a fixed time, one event per date of the epochs that are not over.
func (Source) StudentEvents(ctx context.Context, db ical.DB, q ical.Asked, studentID string) ([]ical.Event, error) {
	return events(ctx, db, studentSQL, studentID, q, "s")
}

// TeacherEvents are the released offerings of the teacher with a fixed time and the fixed blocks of her time grids.
func (Source) TeacherEvents(ctx context.Context, db ical.DB, q ical.Asked, userID string) ([]ical.Event, error) {
	return events(ctx, db, teacherSQL, userID, q, "t")
}

// Live: her plan, an offering, and the time windows and epochs of the settings.
func (Source) Live() []string {
	return []string{plans.PlanEventType, offerings.EventType}
}

// events runs the query and spreads each weekly entry over the school days of its epoch: a module on a holiday does not take place.
func events(ctx context.Context, db ical.DB, query, owner string, q ical.Asked, scope string) ([]ical.Event, error) {
	rows, err := db.Query(ctx, query, owner, q.From.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (entry, error) {
		var e entry
		var from, to *int
		err := r.Scan(&e.key, &e.title, &e.room, &e.weekday, &from, &to, &e.first, &e.last)
		if from != nil && to != nil {
			e.from, e.to = *from, *to
		}
		return e, err
	})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	// An epoch that runs stands there from its first day on, as a subscription had it.
	first := list[0].first
	for _, e := range list {
		if e.first.Before(first) {
			first = e.first
		}
	}
	school, err := duty.SchoolDays(ctx, db, first, q.Until)
	if err != nil {
		return nil, err
	}
	var out []ical.Event
	for _, e := range list {
		if e.to <= e.from {
			continue
		}
		for _, d := range school {
			if int(d.Weekday()) != e.weekday || d.Before(e.first) || d.After(e.last) {
				continue
			}
			out = append(out, ical.Event{
				UID:      uid(scope, owner, e.key, d),
				Summary:  e.title,
				Location: e.room,
				Start:    at(d, e.from),
				End:      at(d, e.to),
				Kind:     ical.KindModule,
			})
		}
	}
	return out, nil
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
