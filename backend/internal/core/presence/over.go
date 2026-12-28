package presence

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Over is On for every day from first to last, read once: the answer knows each of the students on each of the days. Who is enrolled is known as on the
// first day, like everywhere (attending_stays).
func (h *Hooks) Over(ctx context.Context, db Querier, first, last time.Time, students []string) (func(student string, day time.Time) Day, error) {
	open := map[time.Time]bool{}
	stays := map[string][][2]time.Time{}
	spans := map[string]map[time.Time][]Span{}
	attends := func(string, time.Time) Halves { return Whole }
	noon := ""
	if len(students) > 0 && !last.Before(first) {
		days, err := SchoolDays(ctx, db, first, last)
		if err != nil {
			return nil, err
		}
		for _, d := range days {
			open[d] = true
		}
		rows, err := db.Query(ctx, `SELECT student_id::text, lower(period), coalesce(upper(period), 'infinity'::date) = 'infinity', coalesce(nullif(upper(period), 'infinity'), lower(period))
			FROM attending_stays($2::date) WHERE student_id = ANY($1::uuid[])`, students, iso(first))
		if err != nil {
			return nil, fmt.Errorf("presence: reading the enrolments: %w", err)
		}
		var id string
		var from, until time.Time
		var endless bool
		if _, err := pgx.ForEachRow(rows, []any{&id, &from, &endless, &until}, func() error {
			if endless {
				until = last.AddDate(0, 0, 1)
			}
			stays[id] = append(stays[id], [2]time.Time{from, until})
			return nil
		}); err != nil {
			return nil, fmt.Errorf("presence: reading the enrolments: %w", err)
		}
		if noon, err = border(ctx, db); err != nil {
			return nil, err
		}
		if h != nil && h.attends != nil {
			if attends, err = h.attends(ctx, db, students, first, last); err != nil {
				return nil, err
			}
		}
		if h != nil {
			for _, s := range h.sources {
				list, err := s.Away(ctx, db, first, last, students)
				if err != nil {
					return nil, err
				}
				for _, x := range list {
					if spans[x.StudentID] == nil {
						spans[x.StudentID] = map[time.Time][]Span{}
					}
					spans[x.StudentID][x.Day] = append(spans[x.StudentID][x.Day], x.bounded(noon))
				}
			}
		}
	}
	return func(student string, day time.Time) Day {
		switch {
		case !slices.ContainsFunc(stays[student], func(p [2]time.Time) bool { return !day.Before(p[0]) && day.Before(p[1]) }):
			return Day{Half{Why: NotEnrolled}, Half{Why: NotEnrolled}}
		case !open[day]:
			return Day{Half{Why: NoSchool}, Half{Why: NoSchool}}
		}
		has, away := attends(student, day), spans[student][day]
		return Day{half(has.Morning, away, dayStart, noon), half(has.Afternoon, away, noon, dayEnd)}
	}, nil
}
