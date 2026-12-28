// Package attending has the one rule about who is at the school and who has left it (REQ-CUST-GOV-072), for core and the features.
package attending

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Querier is a pool, a connection or a transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Left is a child who has left: her last day, and the first day on which that is certain, from which on a time that begins with her leaving is counted.
type Left struct{ Last, Since time.Time }

// At is the one answer to who is at the school and who has left it, for what somebody loses with the last day of a child; with IDs it is about these
// alone. A last day within the school year is one that was entered, and she has left after it. When her enrolment ended with the year, she has left only
// once the next one is settled (attending_years, migration 0530): 30 days after the latest one of its first day, its first enrolment
// and its release (a year in preparation says nothing about anybody, REQ-CUST-GOV-062), because the school enters
// or imports its classes one after the other meanwhile, and what it enters in the holidays, which may begin at once, says nothing about the others before school
// begins. So in the summer, before anybody is enrolled anew, and between the first and the last import of the classes
// she is here. here holds the day whose class, level and coach are hers: today, or her last day while nobody can tell yet that she has left. left holds
// who has. A child who was never enrolled up to today is in neither. It works out no level, so it is cheap to ask. Where
// SQL joins the days of a child, the same rule is attending_stays(day).
func At(ctx context.Context, db Querier, today time.Time, students ...string) (here map[string]time.Time, left map[string]Left, err error) {
	if len(students) == 0 {
		students = nil // an empty list is about everybody too
	}
	rows, err := db.Query(ctx, `
		WITH enrolled AS (
			SELECT e.student_id, c.academic_year_id AS year, lower(e.active_period) AS since, coalesce(upper(e.active_period), 'infinity') AS until
			FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id),
		coming AS (SELECT DISTINCT student_id FROM enrolled WHERE since > $1::date),
		latest AS (SELECT DISTINCT ON (student_id) student_id, year, until FROM enrolled
			WHERE since <= $1::date AND ($2::uuid[] IS NULL OR student_id = ANY($2::uuid[])) ORDER BY student_id, since DESC)
		SELECT l.student_id::text, CASE WHEN l.until > $1::date THEN $1::date ELSE l.until - 1 END,
		       l.until <= $1::date AND f.student_id IS NULL AND (l.until < y.until OR coalesce(y.settled <= $1::date, false)),
		       CASE WHEN l.until > $1::date THEN $1::date -- she is here: an enrolment without an end has no such day
		            WHEN l.until < y.until THEN l.until ELSE greatest(l.until, coalesce(y.settled, l.until)) END
		FROM latest l JOIN attending_years() y ON y.year = l.year LEFT JOIN coming f ON f.student_id = l.student_id`, today.Format(time.DateOnly), students)
	if err != nil {
		return nil, nil, fmt.Errorf("attending: reading who is at the school: %w", err)
	}
	here, left = map[string]time.Time{}, map[string]Left{}
	var id string
	var day, since time.Time
	var gone bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &day, &gone, &since}, func() error {
		if gone {
			left[id] = Left{day, since}
		} else {
			here[id] = day
		}
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("attending: reading who is at the school: %w", err)
	}
	return here, left, nil
}

// Coming are the children who were never at the school up to today and will be, each with her first day; At says nothing about them.
func Coming(ctx context.Context, db Querier, today time.Time) (map[string]time.Time, error) {
	rows, err := db.Query(ctx, `SELECT student_id::text, min(lower(active_period)) FROM student_enrollments GROUP BY student_id HAVING min(lower(active_period)) > $1::date`, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("attending: reading who comes to the school: %w", err)
	}
	out := map[string]time.Time{}
	var id string
	var day time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &day}, func() error { out[id] = day; return nil }); err != nil {
		return nil, fmt.Errorf("attending: reading who comes to the school: %w", err)
	}
	return out, nil
}

// Days are the children of here and their days as two lists, for unnest($n::uuid[], $m::date[]).
func Days(here map[string]time.Time) (students []string, days []time.Time) {
	students, days = make([]string, 0, len(here)), make([]time.Time, 0, len(here))
	for id, day := range here {
		students, days = append(students, id), append(days, day)
	}
	return students, days
}
