package onsite

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// What the lunch of the staff asks of the staff plan (REQ-CUST-OPS-014): who works at the school on a day, and who is away at midday.

// Workers are the people who can be planned at the instant, by name: the staff that signs in, and the people without a login until their last day.
func Workers(ctx context.Context, db Querier, at time.Time) ([]Person, error) {
	rows, err := db.Query(ctx, whoPlanned+`
		AND (m.last_day IS NULL OR m.last_day >= $3::date)
		AND NOT EXISTS (SELECT 1 FROM staff_exits e WHERE e.user_id = u.user_id AND e.state = 'PLANNED' AND e.last_day < $3::date) ORDER BY 3, 4, 1`, int32(planned), at, today(at))
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the staff: %w", err)
	}
	out, err := scanPeople(rows)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the staff: %w", err)
	}
	return out, nil
}

// WorkersOn is Workers at noon of a day.
func WorkersOn(ctx context.Context, db Querier, day time.Time) ([]Person, error) {
	return Workers(ctx, db, atNoon(day))
}

// AwayAtNoon are the days from first to last on which somebody is away at midday by her absences in the plan, by the ID of the person (Person.ID): in a
// school whose day has no midday, those on which she is away in the morning and in the afternoon. person "" is everybody.
func AwayAtNoon(ctx context.Context, db Querier, first, last time.Time, person string) (map[string]map[time.Time]bool, error) {
	parts, err := settings.ReadParts(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT coalesce(m.user_id, m.member_id)::text, d.day::date
		FROM staff_absences a JOIN staff_members m USING (member_id)
		CROSS JOIN LATERAL generate_series(greatest(a.first_day, $1::date), least(a.last_day, $2::date), interval '1 day') d (day)
		WHERE ($4 = '' OR coalesce(m.user_id, m.member_id)::text = $4)
		  AND CASE WHEN $3 THEN get_bit(a.parts, 1) = 1 ELSE get_bit(a.parts, 0) = 1 AND get_bit(a.parts, 2) = 1 END`, first, last, parts.HasMidday(), person)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading who is away at midday: %w", err)
	}
	out := map[string]map[time.Time]bool{}
	var id string
	var day time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &day}, func() error {
		if out[id] == nil {
			out[id] = map[time.Time]bool{}
		}
		out[id][day] = true
		return nil
	}); err != nil {
		return nil, fmt.Errorf("onsite: reading who is away at midday: %w", err)
	}
	return out, nil
}

// VisitorsEating are the announced visitors who eat along on a day that is not over yet.
func VisitorsEating(ctx context.Context, db Querier, now, day time.Time) ([]Somebody, error) {
	times, err := settings.ReadDay(ctx, db)
	if err != nil {
		return nil, err
	}
	list, err := visitorsOn(ctx, db, now, day, times)
	return slices.DeleteFunc(list, func(s Somebody) bool { return !s.Eats }), err
}

// Moved is what a feature hears when a day of an adult or a visit changes: whose (Person.ID, "" for a visit) and from which day to which.
type Moved struct {
	PersonID    string
	First, Last time.Time
}

// Follower does in the transaction of the change what a feature keeps by it.
type Follower func(ctx context.Context, tx pgx.Tx, now time.Time, m Moved) error

// AddFollower registers a feature that follows the absences of the staff and the visits.
func (h *Hooks) AddFollower(f Follower) { h.followers = append(h.followers, f) }

// follow tells the features; without hooks nobody follows.
func (h *Hooks) follow(ctx context.Context, tx pgx.Tx, now time.Time, m Moved) error {
	if h == nil {
		return nil
	}
	for _, f := range h.followers {
		if err := f(ctx, tx, now, m); err != nil {
			return err
		}
	}
	return nil
}
