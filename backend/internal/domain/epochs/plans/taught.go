package plans

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
)

var _ people.TaughtGroups = Facts{}

// TaughtGroups are the released offerings a teacher teaches in the epochs of the school year that are not over, each with its confirmed
// participants who are at the school on the day, for the conferences with their parents and the letters to them (REQ-CUST-COMM-001, -006);
// without a teacher they are those of all teachers. A personal offering is the business of its student's circle and is left out, and so is an
// offering nobody has a place in yet. Whoever came with a copy is a participant like any other, named in Unseen until her coach confirms the plan
// (REQ-CUST-ACAD-104): here the staff and the jobs ask, and a family's own call reads through a connection without them (Hidden).
func (Facts) TaughtGroups(ctx context.Context, db people.Querier, day time.Time, teacher string) ([]people.TaughtGroup, error) {
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, m.title || coalesce(' (' || o.topic || ')', '') || ', ' || 'E' || e.number, array_agg(DISTINCT p.student_id::text ORDER BY p.student_id::text),
		       coalesce(array_agg(DISTINCT p.student_id::text ORDER BY p.student_id::text) FILTER (WHERE en.quiet), '{}')
		FROM module_offerings o JOIN modules m USING (module_id) JOIN epochs e USING (epoch_id)
		JOIN released_years y USING (academic_year_id) JOIN enrolments en ON en.offering_id = o.offering_id AND en.status = 'CONFIRMED'
		JOIN epoch_plans p ON p.plan_id = en.plan_id
		WHERE ($1 = '' OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = NULLIF($1, '')::uuid))
		  AND EXISTS (SELECT 1 FROM student_enrollments s WHERE s.student_id = p.student_id AND s.active_period @> $2::date)
		  AND o.status = 'RELEASED' AND o.personal_for_student_id IS NULL AND upper(e.active_period) > $2::date AND y.period @> $2::date
		GROUP BY o.offering_id, m.title, o.topic, e.number ORDER BY e.number, m.title, o.offering_id`, teacher, day.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (g people.TaughtGroup, err error) {
		err = r.Scan(&g.ID, &g.Name, &g.Students, &g.Unseen)
		return g, err
	})
}

// Teaching is who teaches whom in the school year of the day: the teachers of the released offerings of all its epochs with their confirmed
// participants who are at the school on the day. A personal offering counts too: its teacher is in its student's circle.
func (Facts) Teaching(ctx context.Context, db people.Querier, day time.Time, teacher, student string) ([]people.Teaches, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT t.user_id::text, p.student_id::text
		FROM module_offerings o JOIN module_offering_teachers t USING (offering_id) JOIN epochs e USING (epoch_id) JOIN released_years y USING (academic_year_id)
		JOIN enrolments en ON en.offering_id = o.offering_id AND en.status = 'CONFIRMED' JOIN epoch_plans p ON p.plan_id = en.plan_id
		WHERE y.period @> $1::date AND o.status = 'RELEASED' AND EXISTS (SELECT 1 FROM student_enrollments s WHERE s.student_id = p.student_id AND s.active_period @> $1::date)
		  AND ($2 = '' OR t.user_id = NULLIF($2, '')::uuid) AND ($3 = '' OR p.student_id = NULLIF($3, '')::uuid)
		ORDER BY 1, 2`, day.Format(time.DateOnly), teacher, student)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x people.Teaches, err error) {
		err = r.Scan(&x.Teacher, &x.Student)
		return x, err
	})
}
