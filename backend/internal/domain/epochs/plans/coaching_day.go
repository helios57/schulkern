package plans

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// HeldCoaching is a coaching appointment that takes place on a day, as the day sheet shows it to the team (#565).
type HeldCoaching struct {
	ID, Coach, CoachName, Grid string
	Starts, Ends               string
	Colour                     int32
	// Students are its children by ID and First their first names, in the same order. A child whom a pickup restriction keeps from the reader is not among
	// them, and a coaching with nobody else is not there, so no empty one tells of her.
	Students, First []string
}

// CoachingsOn are the coaching appointments that take place on a day, by their start: their weekday and their weeks, and none in the holidays.
func CoachingsOn(ctx context.Context, db catalog.DB, day time.Time) ([]HeldCoaching, error) {
	list, err := loadAppts(ctx, db, `a.weekday = extract(isodow FROM $1::date) AND a.first_day <= $1::date AND (a.last_day IS NULL OR a.last_day >= $1::date)`, false, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("plans: reading the coachings of a day: %w", err)
	}
	off, err := holidays(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("plans: reading the holidays: %w", err)
	}
	var out []HeldCoaching
	kept := people.KeptBack(ctx) // in a command, whose tables hold every child
	for _, a := range list {
		a.students = slices.DeleteFunc(slices.Clone(a.students), func(id string) bool { return slices.Contains(kept, id) })
		if !slices.ContainsFunc(a.days(off), day.Equal) || a.starts == "" || a.ends == "" || len(a.students) == 0 {
			continue
		}
		out = append(out, HeldCoaching{ID: a.id, Coach: a.coach, CoachName: a.coachName, Grid: a.grid, Starts: a.starts, Ends: a.ends, Colour: a.colour, Students: a.students})
	}
	first := map[string]string{}
	var ids []string
	for _, x := range out {
		ids = append(ids, x.Students...)
	}
	rows, err := db.Query(ctx, `SELECT student_id::text, first_name FROM students WHERE student_id = ANY($1::uuid[])`, append([]string{}, ids...))
	if err != nil {
		return nil, fmt.Errorf("plans: reading the children of the coachings: %w", err)
	}
	var id, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { first[id] = name; return nil }); err != nil {
		return nil, fmt.Errorf("plans: reading the children of the coachings: %w", err)
	}
	for i := range out {
		for _, id := range out[i].Students {
			out[i].First = append(out[i].First, first[id])
		}
	}
	return out, nil
}
