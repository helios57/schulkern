package offerings

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// studentsGrid is the time grid most students of a teacher use (UJ-14.S40, REQ-CUST-ACAD-038): her coachees, the students of her own
// class and those with an active enrolment in an offering of hers whose epoch has not ended. Each counts once, on today or, before
// her enrolment begins (the holidays), on its first day. Empty without such a student.
func studentsGrid(ctx context.Context, db catalog.DB, teacher string, today time.Time) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		WITH now_or_next AS (
			SELECT DISTINCT ON (se.student_id) se.student_id, greatest($2::date, lower(se.active_period)) AS day,
			       coalesce(se.coach_user_id, c.class_teacher_user_id) = $1::uuid OR c.class_teacher_user_id = $1::uuid AS hers
			FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
			WHERE upper_inf(se.active_period) OR upper(se.active_period) > $2::date
			ORDER BY se.student_id, lower(se.active_period))
		SELECT g.time_grid_id::text
		FROM now_or_next n JOIN time_grids g ON g.time_grid_id = student_grid_id(n.student_id, n.day)
		WHERE n.hers OR EXISTS (
			SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			JOIN module_offerings o ON o.offering_id = en.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
			JOIN module_offering_teachers t ON t.offering_id = o.offering_id
			WHERE pl.student_id = n.student_id AND t.user_id = $1::uuid AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')
			  AND upper(e.active_period) > $2::date)
		GROUP BY g.time_grid_id, g.name, g.is_default
		ORDER BY count(*) DESC, g.is_default DESC, g.name COLLATE "und-x-icu", g.time_grid_id LIMIT 1`, teacher, today.Format(time.DateOnly)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}
