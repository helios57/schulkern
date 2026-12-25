package people

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// SettledDays is how long the children who are not in the new school year yet still count as at the school, from the first day of the first enrolment
// of that year on: the school enters or imports its classes one after the other meanwhile (REQ-CUST-GOV-072).
const SettledDays = 30

// Pupil is a child who is at the school, with her class, level and coach of Day: today, or her last day while nobody can tell yet that she has left.
type Pupil struct {
	ListedStudent
	Day time.Time
}

// WhoIsHere is the one answer to who is at the school and who has left it, for what somebody loses with the last day of a child. A last day within the
// school year is one that was entered, and she has left after it. When her enrolment ended with the year, she has left only once the next one is
// settled (SettledDays): in the summer, before anybody is enrolled anew, and between the first and the last import of the classes she is here. left
// holds the last day by the ID; a child who was never enrolled up to today is in neither.
func WhoIsHere(ctx context.Context, db Querier, today time.Time) (here []Pupil, left map[string]time.Time, err error) {
	rows, err := db.Query(ctx, `
		WITH enrolled AS (
			SELECT e.student_id, c.academic_year_id AS year, y.period AS year_period, lower(e.active_period) AS since, coalesce(upper(e.active_period), 'infinity') AS until
			FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id JOIN academic_years y ON y.academic_year_id = c.academic_year_id),
		ends AS (SELECT DISTINCT ON (x.year) x.year, x.until FROM (SELECT student_id, year, max(until) AS until FROM enrolled GROUP BY student_id, year) x
			GROUP BY x.year, x.until ORDER BY x.year, count(*) DESC, x.until DESC),
		latest AS (SELECT DISTINCT ON (student_id) student_id, year, year_period, until FROM enrolled WHERE since <= $1::date ORDER BY student_id, since DESC)
		SELECT l.student_id::text, CASE WHEN l.until > $1::date THEN $1::date ELSE l.until - 1 END,
		       l.until <= $1::date AND NOT EXISTS (SELECT 1 FROM enrolled n WHERE n.student_id = l.student_id AND n.since > $1::date)
		       AND (l.until < n.until OR coalesce((SELECT min(x.since) FROM enrolled x WHERE lower(x.year_period) >= upper(l.year_period)) + $2::int <= $1::date, false))
		FROM latest l JOIN ends n ON n.year = l.year`, today.Format(time.DateOnly), SettledDays)
	if err != nil {
		return nil, nil, fmt.Errorf("people: reading who has left: %w", err)
	}
	days, left := map[string]time.Time{}, map[string]time.Time{}
	var id string
	var day time.Time
	var gone bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &day, &gone}, func() error {
		if gone {
			left[id] = day
		} else {
			days[id] = day
		}
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("people: reading who has left: %w", err)
	}
	var asked []time.Time
	for _, d := range days {
		if !slices.ContainsFunc(asked, d.Equal) {
			asked = append(asked, d)
		}
	}
	slices.SortFunc(asked, time.Time.Compare)
	for _, d := range asked {
		list, err := EnrolledStudents(ctx, db, d)
		if err != nil {
			return nil, nil, err
		}
		for _, x := range list {
			if hers, ok := days[x.ID]; ok && hers.Equal(d) {
				here = append(here, Pupil{ListedStudent: x, Day: d})
			}
		}
	}
	return here, left, nil
}
