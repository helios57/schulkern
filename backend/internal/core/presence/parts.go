package presence

import (
	"context"
	"fmt"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Parts is a child in the three parts of a school day (REQ-CUST-GOV-054): the two half-days and the midday between them.
type Parts struct{ Morning, Midday, Afternoon Half }

// Middays reads whose week holds the midday of a day (REQ-CUST-ACAD-003); known is false about a student without a week, who is there.
type Middays func(ctx context.Context, db Querier, day time.Time, students []string) (func(student string) (there, known bool), error)

// SetMiddays sets where they come from (MiddaysByWeek); without it every student is there at midday.
func (h *Hooks) SetMiddays(m Middays) { h.middays = m }

// MiddaysByWeek reads them from the feature that keeps the half-days, like ByWeek. About a student without a week nothing is known: she is there.
func MiddaysByWeek(h *halfdays.Hooks) Middays {
	return func(ctx context.Context, db Querier, day time.Time, students []string) (func(string) (bool, bool), error) {
		known, err := h.Attended(ctx, db, students, day, day.AddDate(0, 0, 1))
		if err != nil {
			return nil, fmt.Errorf("presence: reading the middays: %w", err)
		}
		return func(student string) (bool, bool) {
			for _, p := range known[student] {
				if !day.Before(p.From) && day.Before(p.To) {
					return p.Attends.Middays(p.Added).Has(int(day.Weekday())), true
				}
			}
			return true, false
		}, nil
	}
}

// PartsOn tells for each student in which parts of the day she is expected. Every student asked for is in the answer. At midday she is expected when
// her week holds it (REQ-CUST-ACAD-003) and she is not away for every half-day she attends: whoever misses the morning comes for the lunch or after
// it, and the school does not know which. From and Until narrow it like a half-day. In a school without a midday nobody is.
func (h *Hooks) PartsOn(ctx context.Context, db Querier, day time.Time, students []string) (map[string]Parts, error) {
	r, err := h.read(ctx, db, day, students)
	if err != nil || len(r.days) == 0 {
		return nil, err
	}
	parts, err := settings.ReadDay(ctx, db)
	if err != nil {
		return nil, err
	}
	return h.partsOf(ctx, db, day, parts, students, r, nil)
}

// partsOf is PartsOn over a reading; at midday whoever is registered for lunch (eats) is expected too.
func (h *Hooks) partsOf(ctx context.Context, db Querier, day time.Time, parts settings.SchoolDay, students []string, r reading, eats map[string]bool) (map[string]Parts, error) {
	there := func(string) (bool, bool) { return true, false }
	if h != nil && h.middays != nil && parts.HasMidday() {
		var err error
		if there, err = h.middays(ctx, db, day, students); err != nil {
			return nil, err
		}
	}
	out := make(map[string]Parts, len(r.days))
	for id, d := range r.days {
		noon, _ := there(id)
		p := Parts{Morning: d.Morning, Midday: Half{Why: NotHerHalfDay}, Afternoon: d.Afternoon}
		switch {
		case d.Morning.Why == NotEnrolled || d.Morning.Why == NoSchool:
			p.Midday.Why = d.Morning.Why
		case parts.HasMidday() && (noon || eats[id]):
			p.Midday = between(d)
			if p.Midday.Why == NotHerHalfDay && eats[id] {
				p.Midday = Half{} // she comes for the lunch alone
			}
			if p.Midday.Expected() {
				// She comes during the midday or leaves in it, or is away for exactly this time.
				p.Midday = half(true, r.timed[id], parts.From, parts.Until)
			}
		}
		out[id] = p
	}
	return out, nil
}

// KnownAtNoon are the students of whom something says that they stay at the school over noon on the day: their week holds the midday, or they are registered for
// lunch. Without a feature that knows one of the two it is nobody.
func (h *Hooks) KnownAtNoon(ctx context.Context, db Querier, day time.Time, students []string) (map[string]bool, error) {
	eats, err := h.eating(ctx, db, day, students)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id, yes := range eats {
		out[id] = yes
	}
	if h == nil || h.middays == nil {
		return out, nil
	}
	at, err := h.middays(ctx, db, day, students)
	if err != nil {
		return nil, err
	}
	for _, id := range students {
		there, known := at(id)
		out[id] = out[id] || there && known
	}
	return out, nil
}

// between is the midday of a day whose midday belongs to her: expected as soon as she is expected for one half-day, else the reason that weighs most
// among the half-days she attends, known since the last of them; NotHerHalfDay when she attends neither.
func between(d Day) Half {
	if d.Morning.Why == NotHerHalfDay && d.Afternoon.Why == NotHerHalfDay {
		return Half{Why: NotHerHalfDay}
	}
	out := Half{Why: OutWithSchool}
	for _, h := range []Half{d.Morning, d.Afternoon} {
		switch h.Why {
		case Expected:
			return Half{}
		case NotHerHalfDay:
			continue
		}
		out.Why = min(out.Why, h.Why)
		if h.Since.After(out.Since) {
			out.Since = h.Since
		}
	}
	return out
}
