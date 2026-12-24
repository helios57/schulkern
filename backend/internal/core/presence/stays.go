package presence

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Stay is a time of a school day, "HH:MM" from From to before Until, in which a child belongs at the school: Expected there, or Absent or
// OutWithSchool. What lies in no Stay is not hers (her week does not hold it, she is not enrolled, there is no school).
type Stay struct {
	From, Until string
	Why         Why
}

// Lunch reads who of the students is registered for lunch on the day: whoever eats is there at midday, also without a midday in her week.
type Lunch func(ctx context.Context, db Querier, day time.Time, students []string) (map[string]bool, error)

// SetLunch registers the feature that keeps the lunch.
func (h *Hooks) SetLunch(l Lunch) { h.lunch = l }

// eating are the students registered for lunch on the day.
func (h *Hooks) eating(ctx context.Context, db Querier, day time.Time, students []string) (map[string]bool, error) {
	if h == nil || h.lunch == nil {
		return nil, nil
	}
	return h.lunch(ctx, db, day, students)
}

// Stays turns the parts of a day into times, for the lists that ask who is there at an instant: each part she is expected for or away for, cut where
// an absence of a part of it begins and ends. A half-day reported as a whole takes the morning or the afternoon away, never the midday between them:
// PartsOn has decided that already.
func (h *Hooks) Stays(ctx context.Context, db Querier, day time.Time, p settings.SchoolDay, students []string) (map[string][]Stay, error) {
	r, err := h.read(ctx, db, day, students)
	if err != nil || len(r.days) == 0 {
		return nil, err
	}
	eats, err := h.eating(ctx, db, day, students)
	if err != nil {
		return nil, err
	}
	parts, err := h.partsOf(ctx, db, day, p, students, r, eats)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]Stay, len(parts))
	for id, x := range parts {
		var stays []Stay
		for part, half := range map[settings.Part]Half{settings.Morning: x.Morning, settings.Midday: x.Midday, settings.Afternoon: x.Afternoon} {
			from, until := p.Window(part)
			switch {
			case from >= until:
			case half.Why == Absent || half.Why == OutWithSchool:
				stays = append(stays, Stay{from, until, half.Why})
			case half.Expected():
				stays = append(stays, cut(Stay{from, until, Expected}, r.timed[id])...)
			}
		}
		out[id] = joined(stays)
	}
	return out, nil
}

// Planned tells for each enrolled student in which parts of the weekday she is there by her week alone: without absences, and as if there were school.
func (h *Hooks) Planned(ctx context.Context, db Querier, day time.Time, p settings.SchoolDay, students []string) (map[string]Parts, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT student_id::text FROM student_enrollments WHERE student_id = ANY($1::uuid[]) AND active_period @> $2::date`, students, iso(day))
	if err != nil {
		return nil, fmt.Errorf("presence: reading the enrolments: %w", err)
	}
	enrolled, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("presence: reading the enrolments: %w", err)
	}
	r := reading{timed: map[string][]Span{}, days: map[string]Day{}}
	attends := func(string, time.Time) Halves { return Whole }
	if h != nil && h.attends != nil && len(enrolled) > 0 {
		if attends, err = h.attends(ctx, db, enrolled, day, day); err != nil {
			return nil, err
		}
	}
	for _, id := range enrolled {
		has := attends(id, day)
		r.days[id] = Day{half(has.Morning, nil, dayStart, dayEnd), half(has.Afternoon, nil, dayStart, dayEnd)}
	}
	return h.partsOf(ctx, db, day, p, enrolled, r, nil)
}

// cut takes the timed spans out of a stay: before, between and after them she is there.
func cut(s Stay, spans []Span) []Stay {
	edges := []string{s.From, s.Until}
	for _, x := range spans {
		for _, at := range []string{x.From, x.Until} {
			if at > s.From && at < s.Until {
				edges = append(edges, at)
			}
		}
	}
	slices.Sort(edges)
	edges = slices.Compact(edges)
	var out []Stay
	for i := 1; i < len(edges); i++ {
		piece := Stay{edges[i-1], edges[i], Expected}
		if x, ok := weightiest(spans, func(x Span) bool { return x.From <= piece.From && x.Until >= piece.Until }); ok {
			piece.Why = x.Why
		}
		out = append(out, piece)
	}
	return out
}

// joined puts stays that touch and say the same together.
func joined(stays []Stay) []Stay {
	slices.SortFunc(stays, func(a, b Stay) int { return strings.Compare(a.From, b.From) })
	var out []Stay
	for _, s := range stays {
		if n := len(out); n > 0 && out[n-1].Until == s.From && out[n-1].Why == s.Why {
			out[n-1].Until = s.Until
			continue
		}
		out = append(out, s)
	}
	return out
}
