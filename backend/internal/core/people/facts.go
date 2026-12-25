package people

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Relations reads a person's relationship facts today (AUTH-AND-SECURITY §3): the students she is a
// guardian of (with the rights per child), the students she acts as coach for (coachFacts) and the students of the
// classes she teaches as class teacher. The
// rules of internal/core/authz decide with them; the RPCs of later slices load them per call.
func Relations(ctx context.Context, db Querier, today time.Time, userID string) (authz.Relations, error) {
	r, err := GuardianRelations(ctx, db, today, userID)
	if err != nil {
		return authz.Relations{}, err
	}
	if err := coachFacts(ctx, db, today, today, userID, nil, &r); err != nil {
		return authz.Relations{}, err
	}
	return r, nil
}

// GuardianRelations reads only the guardian facts of Relations, for a check that asks nothing else (GuardianOf, ActsFor,
// WhereaboutsWithheld).
func GuardianRelations(ctx context.Context, db Querier, today time.Time, userID string) (authz.Relations, error) {
	r := authz.Relations{
		Guardian:     map[string]authz.GuardianRights{},
		Coachees:     map[string]bool{},
		ClassMembers: map[string]bool{},
		Withheld:     map[string]bool{},
	}
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, true, sg.custody, sg.academic_view, sg.info_only, pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date
		UNION ALL
		SELECT DISTINCT r.student_id::text, false, false, false, false, true
		FROM pickup_restrictions r WHERE pickup_restricted(r.student_id, $1::uuid, daterange($2::date, NULL))`, userID, today.Format(time.DateOnly))
	if err != nil {
		return authz.Relations{}, fmt.Errorf("people: reading relations: %w", err)
	}
	var student string
	var linked bool
	var rights authz.GuardianRights
	if _, err := pgx.ForEachRow(rows, []any{&student, &linked, &rights.Custody, &rights.AcademicView, &rights.InfoOnly, &rights.Restricted}, func() error {
		if rights.Restricted {
			r.Withheld[student] = true
		}
		if linked {
			r.Guardian[student] = rights
		}
		return nil
	}); err != nil {
		return authz.Relations{}, fmt.Errorf("people: reading relations: %w", err)
	}
	return r, nil
}

// CoachRelations reads only the coach facts of Relations (Coachees and ClassMembers) for the students given, every student
// when none is given. A coach check asks authz.Relations.CoachOf with them.
func CoachRelations(ctx context.Context, db Querier, today time.Time, userID string, students ...string) (authz.Relations, error) {
	return CoachRelationsAt(ctx, db, today, today, userID, students...)
}

// CoachRelationsAt is CoachRelations for the enrolments of another day: in the summer, when nobody is enrolled, those at the end of the
// school year. A deputy acts only during her own period, so she is asked for today.
func CoachRelationsAt(ctx context.Context, db Querier, enrolled, today time.Time, userID string, students ...string) (authz.Relations, error) {
	r := authz.Relations{Coachees: map[string]bool{}, ClassMembers: map[string]bool{}}
	if !isUUID(userID) {
		return r, nil
	}
	for _, id := range students {
		if !isUUID(id) {
			return r, nil
		}
	}
	if err := coachFacts(ctx, db, enrolled, today, userID, students, &r); err != nil {
		return authz.Relations{}, err
	}
	return r, nil
}

// OwnCoachees are the students enrolled on the day whose coach the person is herself, by her own assignment or as the class teacher of a
// student without one. The coachees of a colleague she stands in for are not hers: CoachRelations has them, for what a deputy does.
func OwnCoachees(ctx context.Context, db Querier, day time.Time, userID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT e.student_id::text FROM student_enrollments e JOIN classes c USING (class_id)
		WHERE e.active_period @> $2::date AND coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid ORDER BY 1`, userID, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the coachees: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// coachFacts adds to r the students enrolled today that the user acts as coach for and those of the classes she teaches
// as class teacher. She acts as coach for a student whose coach she is (the student's own assignment, else the class
// teacher) or whose coach she stands in for as the deputy of today, for all of her coachees or for this one: the SQL rule acts_as_coach_of (slice 2D.19, issue #519), asked with
// the day of the injected clock, so a deputy's period starts and ends without a job. enrolled is the day of the enrolments (today, or
// see CoachRelationsAt); students limits the rows (nil: all). Whoever a pickup restriction names for a student is not her coach here: she
// reads nothing about where the student is, also not as staff (REQ-CUST-SAFE-012).
func coachFacts(ctx context.Context, db Querier, enrolled, today time.Time, userID string, students []string, r *authz.Relations) error {
	if students == nil {
		students = []string{}
	}
	rows, err := db.Query(ctx, `
		SELECT e.student_id::text,
		       coalesce(acts_as_coach_of(e.student_id, coalesce(e.coach_user_id, c.class_teacher_user_id), $1::uuid, $4::date), false),
		       coalesce(c.class_teacher_user_id = $1::uuid, false)
		FROM student_enrollments e JOIN classes c USING (class_id)
		WHERE e.active_period @> $2::date AND (cardinality($3::uuid[]) = 0 OR e.student_id = ANY($3::uuid[]))
		  AND NOT pickup_restricted(e.student_id, $1::uuid, daterange($4::date, NULL))
		  AND (e.coach_user_id = $1::uuid OR c.class_teacher_user_id = $1::uuid
		       OR coalesce(e.coach_user_id, c.class_teacher_user_id) IN (
		          SELECT d.coach_user_id FROM coach_deputies d WHERE d.deputy_user_id = $1::uuid AND d.period @> $4::date))`,
		userID, enrolled.Format(time.DateOnly), students, today.Format(time.DateOnly))
	if err != nil {
		return fmt.Errorf("people: reading relations: %w", err)
	}
	var student string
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
		return fmt.Errorf("people: reading relations: %w", err)
	}
	return nil
}
