package daysheet

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/onsite"
)

// Places tells core at which other site a child has a module and from when to when (onsite.Places, slice 7B.3; REQ-CUST-SAFE-013): the confirmed
// enrolments of the day, a trial included, in offerings with a fixed time, on a special day the special ones (student_lessons). A module without one
// leaves her with her class.
type Places struct{}

// Elsewhere implements onsite.Places.
func (Places) Elsewhere(ctx context.Context, db onsite.Querier, day time.Time, students []string) ([]onsite.Elsewhere, error) {
	// What a child has is student_lessons; the site of an offering and that of a child are each worked out once.
	rows, err := db.Query(ctx, `
		WITH theirs AS MATERIALIZED (SELECT student_id, lesson_id FROM student_lessons($2::uuid[], $1::date, $1::date) WHERE kind <> 'SELF'),
		lessons AS MATERIALIZED (SELECT * FROM lesson_details(ARRAY(SELECT DISTINCT lesson_id FROM theirs))),
		children AS MATERIALIZED (SELECT t.student_id, student_site_id(t.student_id, $1::date) AS site FROM (SELECT DISTINCT student_id FROM theirs) t)
		SELECT t.student_id::text, l.site_id::text, to_char(l.starts_at, 'HH24:MI'), to_char(l.ends_at, 'HH24:MI')
		FROM theirs t JOIN lessons l ON l.lesson_id = t.lesson_id JOIN children c ON c.student_id = t.student_id
		WHERE l.site_id IS NOT NULL AND l.starts_at < l.ends_at AND l.site_id <> c.site
		ORDER BY 1, 3, 4, 2`, day.Format(time.DateOnly), students)
	if err != nil {
		return nil, fmt.Errorf("daysheet: reading who is at another site: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[onsite.Elsewhere])
	if err != nil {
		return nil, fmt.Errorf("daysheet: reading who is at another site: %w", err)
	}
	return out, nil
}
