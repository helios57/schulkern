package plans

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
)

var _ people.TaughtGroups = Facts{}

// TaughtGroups are the released offerings a teacher teaches in the epochs of the school year that are not over, each with its confirmed
// participants who are at the school on the day, for the conferences with their parents and the letters to them (REQ-CUST-COMM-001, -006);
// without a teacher they are those of all teachers. A personal offering is the business of its student's circle and is left out, and so is an
// offering nobody has a place in yet. Whoever came with a copy is a participant like any other, named in Quiet until her coach confirms the plan
// (REQ-CUST-ACAD-104).
func (Facts) TaughtGroups(ctx context.Context, db people.Querier, day time.Time, teacher string) ([]people.TaughtGroup, error) {
	// The offerings and the children of the day come first, each on its own: how many children a day has is what PostgreSQL guesses worst, and joined
	// into one it went through every enrolment of the school once for each epoch (issue #563).
	rows, err := db.Query(ctx, `
		WITH offered AS MATERIALIZED (
		    SELECT o.offering_id, m.title || coalesce(' (' || o.topic || ')', '') || ', ' || 'E' || e.number AS name, m.title, e.number
		    FROM released_years y JOIN epochs e ON e.academic_year_id = y.academic_year_id AND upper(e.active_period) > $2::date
		    JOIN module_offerings o ON o.epoch_id = e.epoch_id AND o.status = 'RELEASED' AND o.personal_for_student_id IS NULL
		    JOIN modules m ON m.module_id = o.module_id
		    WHERE y.period @> $2::date
		      AND ($1 = '' OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = NULLIF($1, '')::uuid))),
		here AS MATERIALIZED (SELECT DISTINCT s.student_id FROM student_enrollments s WHERE s.active_period @> $2::date),
		taking AS MATERIALIZED (
		    SELECT en.offering_id, en.plan_id, en.quiet FROM offered JOIN enrolments en ON en.offering_id = offered.offering_id AND en.status = 'CONFIRMED')
		SELECT o.offering_id::text, o.name, array_agg(DISTINCT p.student_id ORDER BY p.student_id)::text[],
		       coalesce(array_agg(DISTINCT p.student_id ORDER BY p.student_id) FILTER (WHERE en.quiet), '{}')::text[]
		FROM offered o JOIN taking en ON en.offering_id = o.offering_id JOIN epoch_plans p ON p.plan_id = en.plan_id JOIN here ON here.student_id = p.student_id
		GROUP BY o.offering_id, o.name, o.title, o.number ORDER BY o.number, o.title, o.offering_id`, teacher, day.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (g people.TaughtGroup, err error) {
		err = r.Scan(&g.ID, &g.Name, &g.Students, &g.Quiet)
		return g, err
	})
}

// Teaching is who teaches whom in the school year of the day: the teachers of the released offerings of all its epochs with their confirmed
// participants who are at the school on the day. A personal offering counts too: its teacher is in its student's circle.
func (Facts) Teaching(ctx context.Context, db people.Querier, day time.Time, teacher, student string) ([]people.Teaches, error) {
	// Only the conditions that are asked stand in the question, so whoever asks for one teacher or one child gets the plan for one. OFFSET 0 keeps the
	// enrollment a check of each child: how many children a day has is what PostgreSQL guesses worst, and it began with all of them for one teacher.
	args, one := []any{day.Format(time.DateOnly)}, ""
	if teacher != "" {
		args = append(args, teacher)
		one += ` AND t.user_id = $` + strconv.Itoa(len(args)) + `::uuid`
	}
	if student != "" {
		args = append(args, student)
		one += ` AND p.student_id = $` + strconv.Itoa(len(args)) + `::uuid`
	}
	rows, err := db.Query(ctx, `
		SELECT DISTINCT t.user_id::text, p.student_id::text
		FROM module_offerings o JOIN module_offering_teachers t USING (offering_id) JOIN epochs e USING (epoch_id) JOIN released_years y USING (academic_year_id)
		JOIN enrolments en ON en.offering_id = o.offering_id AND en.status = 'CONFIRMED' JOIN epoch_plans p ON p.plan_id = en.plan_id
		WHERE y.period @> $1::date AND o.status = 'RELEASED' AND EXISTS (SELECT 1 FROM student_enrollments s WHERE s.student_id = p.student_id AND s.active_period @> $1::date OFFSET 0)`+one+`
		ORDER BY 1, 2`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x people.Teaches, err error) {
		err = r.Scan(&x.Teacher, &x.Student)
		return x, err
	})
}
