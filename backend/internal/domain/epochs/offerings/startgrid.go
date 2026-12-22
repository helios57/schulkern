package offerings

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// startGrids fills what the form of a new offering starts its time grid with (UJ-14.S40, REQ-CUST-ACAD-038): the grid of the caller's
// students and, for the school admin, who offers for a teacher, the one of each teacher's students and the last one of her modules.
func (s *Service) startGrids(ctx context.Context, p session.Principal, today time.Time, out *epochsv1.ListMyOfferingsResponse) error {
	ids := []string{p.UserID}
	admin := p.Roles.Has(authz.RoleSchoolAdmin)
	if admin {
		for _, t := range out.Teachers {
			ids = append(ids, t.UserId)
		}
	}
	grids, err := studentsGrids(ctx, s.pool, ids, today)
	if err != nil {
		return err
	}
	out.StudentsGridId = grids[p.UserID]
	if !admin {
		return nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (t.user_id, o.module_id) t.user_id::text, o.module_id::text, o.grid_id::text
		FROM module_offering_teachers t JOIN module_offerings o ON o.offering_id = t.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
		ORDER BY t.user_id, o.module_id, lower(e.active_period) DESC, o.created_at DESC, o.offering_id`)
	if err != nil {
		return err
	}
	last := map[string][]*epochsv1.ModuleGrid{}
	var teacher, module, grid string
	if _, err := pgx.ForEachRow(rows, []any{&teacher, &module, &grid}, func() error {
		last[teacher] = append(last[teacher], &epochsv1.ModuleGrid{ModuleId: module, GridId: grid})
		return nil
	}); err != nil {
		return err
	}
	for _, t := range out.Teachers {
		t.StudentsGridId, t.LastGrids = grids[t.UserId], last[t.UserId]
	}
	return nil
}

// studentsGrids is, by teacher, the time grid most of her students use: her coachees, the students of her own class and those with an
// active enrolment in an offering of hers whose epoch has not ended. Each counts once, on today or, before her enrolment begins (the
// holidays), on its first day. A tie goes to the default grid, then by name; a teacher without such a student is missing.
func studentsGrids(ctx context.Context, db catalog.DB, teachers []string, today time.Time) (map[string]string, error) {
	rows, err := db.Query(ctx, `
		WITH now_or_next AS (
			SELECT DISTINCT ON (se.student_id) se.student_id, coalesce(se.coach_user_id, c.class_teacher_user_id) AS coach, c.class_teacher_user_id AS class_teacher,
			       student_grid_id(se.student_id, greatest($2::date, lower(se.active_period))) AS grid_id
			FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
			WHERE upper_inf(se.active_period) OR upper(se.active_period) > $2::date
			ORDER BY se.student_id, lower(se.active_period)),
		hers AS (
			SELECT coach AS teacher, student_id FROM now_or_next
			UNION SELECT class_teacher, student_id FROM now_or_next
			UNION SELECT t.user_id, pl.student_id FROM module_offering_teachers t
			      JOIN module_offerings o ON o.offering_id = t.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id AND upper(e.active_period) > $2::date
			      JOIN enrolments en ON en.offering_id = o.offering_id AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')
			      JOIN epoch_plans pl ON pl.plan_id = en.plan_id)
		SELECT DISTINCT ON (h.teacher) h.teacher::text, g.time_grid_id::text
		FROM hers h JOIN now_or_next n USING (student_id) JOIN time_grids g ON g.time_grid_id = n.grid_id
		WHERE h.teacher = ANY($1::uuid[])
		GROUP BY h.teacher, g.time_grid_id, g.name, g.is_default
		ORDER BY h.teacher, count(*) DESC, g.is_default DESC, g.name COLLATE "und-x-icu", g.time_grid_id`, teachers, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var teacher, grid string
	_, err = pgx.ForEachRow(rows, []any{&teacher, &grid}, func() error { out[teacher] = grid; return nil })
	return out, err
}
