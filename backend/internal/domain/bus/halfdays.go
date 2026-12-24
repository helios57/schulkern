package bus

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The bus and the half-days (REQ-CUST-ACAD-005, ADR-24): a student who is no longer at the school on a half-day may still ride then. Which rides
// she needs instead only the family and the office can tell, so nothing is changed: the preview names the rides, and an approved change names
// them to the office.

// HalfDays is what the feature tells about a change of the half-days (halfdays.Effects) and does when one is approved (halfdays.Follower).
type HalfDays struct{}

// left are the rides of the student that a trip makes on half-days which the change takes away, and the first day on which one of those
// half-days is gone.
func left(ctx context.Context, db halfdays.Querier, now time.Time, c halfdays.Change) (out lines, first time.Time, err error) {
	today := command.Today(now)
	for _, w := range c.Weeks {
		gone := w.Before &^ w.After
		from := w.From
		if from.Before(today) {
			from = today
		}
		if gone == 0 || !from.Before(w.To) {
			continue
		}
		rows, err := db.Query(ctx, `
			SELECT DISTINCT v.direction, v.weekday, to_char(v.stops_at, 'HH24:MI'), v.stop, r.name, bus_afternoon(v.direction, v.weekday, v.school_time)
			FROM bus_rides($1::date, $2::date) v JOIN bus_routes r USING (route_id) WHERE v.student_id = $3::uuid AND v.stops_at IS NOT NULL ORDER BY 1 DESC, 2`,
			command.ISO(from), command.ISO(w.To.AddDate(0, 0, -1)), c.StudentID)
		if err != nil {
			return nil, first, err
		}
		var direction string
		var weekday int
		var t told
		var afternoon bool
		if _, err := pgx.ForEachRow(rows, []any{&direction, &weekday, &t.Time, &t.Stop, &t.Route, &afternoon}, func() error {
			if gone&(halfdays.HalfDay{Weekday: weekday, Afternoon: afternoon}).Mask() == 0 {
				return nil
			}
			if first.IsZero() {
				first = from
			}
			ride := t
			if !slices.ContainsFunc(out, func(x line) bool {
				return x.Direction == direction && *x.After == ride && slices.Contains(x.Days, weekday)
			}) {
				out.add(weekday, line{Direction: direction, After: &ride})
			}
			return nil
		}); err != nil {
			return nil, first, err
		}
	}
	return out, first, nil
}

// HalfDayEffects names the rides that nobody needs any more; none for a student without one.
func (HalfDays) HalfDayEffects(ctx context.Context, db halfdays.Querier, now time.Time, c halfdays.Change) ([]halfdays.Effect, error) {
	rides, _, err := left(ctx, db, now, c)
	if err != nil || len(rides) == 0 {
		return nil, err
	}
	return []halfdays.Effect{{Kind: halfdays.EffectBus, Title: i18n.T(c.Locale, i18n.NoticeTopicBus, nil),
		Text: i18n.T(c.Locale, i18n.HalfDaysBus, map[string]string{"rides": rides.text(c.Locale)})}}, nil
}

// HalfDaysChanged tells the office which rides an approved change leaves to decide.
func (HalfDays) HalfDaysChanged(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c halfdays.Change) error {
	rides, from, err := left(ctx, tx, now, c)
	if err != nil || len(rides) == 0 {
		return err
	}
	n := newNotices(actor, now)
	if err := n.halfDays(ctx, tx, c.StudentID, from, rides); err != nil {
		return err
	}
	return n.close(ctx, tx)
}
