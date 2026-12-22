package plans

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
)

var _ people.TaughtGroups = Facts{}

// TaughtGroups are the released offerings a teacher teaches in the epochs of the school year that are not over, each with its confirmed
// participants, for the conferences with their parents (REQ-CUST-COMM-006). A personal offering is the business of its student's circle
// and is left out, and so is an offering nobody has a place in yet.
func (Facts) TaughtGroups(ctx context.Context, db people.Querier, day time.Time, teacher string) ([]people.TaughtGroup, error) {
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, m.title || coalesce(' (' || o.topic || ')', '') || ', ' || 'E' || e.number, array_agg(DISTINCT p.student_id::text ORDER BY p.student_id::text)
		FROM module_offerings o JOIN module_offering_teachers t USING (offering_id) JOIN modules m USING (module_id) JOIN epochs e USING (epoch_id)
		JOIN academic_years y USING (academic_year_id) JOIN enrolments en ON en.offering_id = o.offering_id AND en.status = 'CONFIRMED'
		JOIN epoch_plans p ON p.plan_id = en.plan_id
		WHERE t.user_id = $1::uuid AND o.status = 'RELEASED' AND o.personal_for_student_id IS NULL AND upper(e.active_period) > $2::date AND y.period @> $2::date
		GROUP BY o.offering_id, m.title, o.topic, e.number ORDER BY e.number, m.title, o.offering_id`, teacher, day.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (g people.TaughtGroup, err error) {
		err = r.Scan(&g.ID, &g.Name, &g.Students)
		return g, err
	})
}
