package absences

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// LockCalendar holds every report back while the school days move, and waits for those that run (settings.CalendarEffects).
func (s *Service) LockCalendar(ctx context.Context, tx pgx.Tx) error { return lockCalendar(ctx, tx) }

// CalendarChanged follows school days that came or went inside a stored absence (settings.CalendarEffects): a holiday that moves turns a day
// between the first and the last into a school day, and the features that an absence touches learn it like a report, in the transaction that
// moves the holiday. Nobody gets a notice: the family reported these days, and the calendar is no news of the child.
func (s *Service) CalendarChanged(ctx context.Context, tx pgx.Tx, c settings.CalendarChange, now time.Time) error {
	days := slices.Concat(c.Opened, c.Closed)
	slices.SortFunc(days, time.Time.Compare)
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT student_id::text FROM absences
		WHERE cancelled_at IS NULL AND EXISTS (SELECT 1 FROM unnest($1::date[]) d WHERE d BETWEEN first_day AND last_day) ORDER BY 1`, days)
	if err != nil {
		return err
	}
	students, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if len(students) == 0 {
		return nil
	}
	if err := s.Publish(ctx, tx, presence.AbsencesFollow{StudentIDs: students}); err != nil {
		return err
	}
	for _, id := range students {
		if err := s.follow(ctx, tx, now, id, days, c); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) follow(ctx context.Context, tx pgx.Tx, now time.Time, student string, days []time.Time, c settings.CalendarChange) error {
	if err := lockStudent(ctx, tx, student); err != nil {
		return err
	}
	slots, err := s.Presence.SlotsOn(ctx, tx, student, days)
	if err != nil {
		return err
	}
	reported, err := covered(ctx, tx, student, days[0], days[len(days)-1])
	if err != nil {
		return err
	}
	var changes []presence.DayChange
	for _, x := range slots {
		d := presence.DayChange{Day: x.Day, After: reported[x.Day].And(x.Halves)}
		if slices.ContainsFunc(c.Closed, x.Day.Equal) {
			d.Before, d.After = d.After, presence.None
		}
		if d.Before != d.After {
			changes = append(changes, d)
		}
	}
	if len(changes) == 0 {
		return nil
	}
	if err := s.Publish(ctx, tx, presence.AbsenceChanged{StudentID: student, Days: changes, ActorUserID: c.ActorUserID, At: now}); err != nil {
		return err
	}
	return announce(ctx, tx, now, student, span{First: changes[0].Day, Last: changes[len(changes)-1].Day}, "")
}
