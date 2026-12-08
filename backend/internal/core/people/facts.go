package people

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Relations reads a person's relationship facts today (AUTH-AND-SECURITY §3): the students she is a
// guardian of (with the rights per child), the students she coaches (an own assignment, or the class
// teacher's when there is none) and the students of the classes she teaches as class teacher. The
// rules of internal/core/authz decide with them; the RPCs of later slices load them per call.
func Relations(ctx context.Context, db Querier, today time.Time, userID string) (authz.Relations, error) {
	r := authz.Relations{
		Guardian:     map[string]authz.GuardianRights{},
		Coachees:     map[string]bool{},
		ClassMembers: map[string]bool{},
	}
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, sg.custody, sg.academic_view, sg.info_only
		FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date`, userID, today.Format(time.DateOnly))
	if err != nil {
		return authz.Relations{}, fmt.Errorf("people: reading relations: %w", err)
	}
	var student string
	var rights authz.GuardianRights
	if _, err := pgx.ForEachRow(rows, []any{&student, &rights.Custody, &rights.AcademicView, &rights.InfoOnly}, func() error {
		r.Guardian[student] = rights
		return nil
	}); err != nil {
		return authz.Relations{}, fmt.Errorf("people: reading relations: %w", err)
	}
	rows, err = db.Query(ctx, `
		SELECT e.student_id::text, coalesce(coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid, false),
		       coalesce(c.class_teacher_user_id = $1::uuid, false)
		FROM student_enrollments e JOIN classes c USING (class_id)
		WHERE e.active_period @> $2::date
		  AND (e.coach_user_id = $1::uuid OR c.class_teacher_user_id = $1::uuid)`, userID, today.Format(time.DateOnly))
	if err != nil {
		return authz.Relations{}, fmt.Errorf("people: reading relations: %w", err)
	}
	var coach, member bool
	if _, err := pgx.ForEachRow(rows, []any{&student, &coach, &member}, func() error {
		if coach {
			r.Coachees[student] = true
		}
		if member {
			r.ClassMembers[student] = true
		}
		return nil
	}); err != nil {
		return authz.Relations{}, fmt.Errorf("people: reading relations: %w", err)
	}
	return r, nil
}
