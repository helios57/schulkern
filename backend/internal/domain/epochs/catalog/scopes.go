package catalog

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/events"
)

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// CoachSQL is the one rule of who a student's coach is (slice 2D.9; DATA-MODEL *Week plans for coaches and
// teachers*): the coach of her enrolment that is active on the day (the class teacher when it names none), NULL
// without one. A former coach is no coach any more. student and day are SQL expressions (a uuid and a date).
func CoachSQL(student, day string) string {
	return `(SELECT coalesce(se.coach_user_id, c.class_teacher_user_id) FROM student_enrollments se
	         JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = ` + student + ` AND se.active_period @> ` + day + `
	         ORDER BY lower(se.active_period) DESC LIMIT 1)`
}

// CoachFor is the coach who looks after a student's completions on a day, "" for none: her coach of the day; in the summer, when nobody is
// enrolled, the one at the end of the school year that ended (SchoolDay, slice 2F.10). A student who left has none, so nobody hears of a
// student she may not see any more.
func CoachFor(ctx context.Context, db DB, day time.Time, student string) (string, error) {
	at, err := SchoolDay(ctx, db, day)
	if err != nil {
		return "", err
	}
	var coach string
	err = db.QueryRow(ctx, `SELECT coalesce(`+CoachSQL("$1::uuid", "$2::date")+`::text, '')`, student, at.Format(time.DateOnly)).Scan(&coach)
	return coach, err
}

// CircleOf lists the accounts of a student's circle: her own, her guardians' and her coach's of today
// (CoachSQL), for the notice and the live event of a personal offering. Only guardians with custody or
// academic view and not info-only count (PROFILES §3, *Family*), by their link of today, and never anybody whom a pickup restriction
// names for the student, in no role: what this circle hears is when and where she will be (REQ-CUST-SAFE-012).
func CircleOf(ctx context.Context, db Querier, today time.Time, studentID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT u FROM (
		    SELECT user_id::text AS u FROM students WHERE student_id = $1::uuid
		    UNION ALL SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		            WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date
		            AND guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view)
		    UNION ALL SELECT `+CoachSQL("$1::uuid", "$2::date")+`::text) x
		WHERE u IS NOT NULL AND NOT pickup_restricted($1::uuid, u::uuid, daterange($2::date, NULL)) ORDER BY u`, studentID, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// EnrolledCircle is who hears of a change to an offering the student is enrolled in: her circle (CircleOf), and her coach alone while the enrolment
// came with a copy and the coach has not confirmed the plan (enrolments.quiet, REQ-CUST-ACAD-104).
func EnrolledCircle(ctx context.Context, db Querier, today time.Time, studentID, offeringID string) ([]string, error) {
	circle, err := CircleOf(ctx, db, today, studentID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT coalesce(`+CoachSQL("$1::uuid", "$2::date")+`::text, '') FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE pl.student_id = $1::uuid AND en.offering_id = $3::uuid AND en.quiet`, studentID, today.Format(time.DateOnly), offeringID)
	if err != nil {
		return nil, err
	}
	coach, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(coach) == 0 {
		return circle, err
	}
	return slices.DeleteFunc(circle, func(u string) bool { return u != coach[0] }), nil
}

// PlanQuiet tells whether a plan that staff submitted and the coach has not confirmed holds nothing but what came with a copy, and no self module: the
// family has done nothing with it and hears nothing of it (REQ-CUST-ACAD-104).
func PlanQuiet(ctx context.Context, db Querier, planID string) (bool, error) {
	rows, err := db.Query(ctx, `
		SELECT 1 FROM epoch_plans pl WHERE pl.plan_id = $1::uuid AND pl.state <> 'CONFIRMED' AND pl.submitted_on_behalf
		AND (SELECT bool_and(en.quiet) FROM enrolments en WHERE en.plan_id = pl.plan_id AND en.status <> 'CANCELLED')
		AND NOT EXISTS (SELECT 1 FROM self_modules sm WHERE sm.student_id = pl.student_id AND sm.epoch_id = pl.epoch_id)`, planID)
	if err != nil {
		return false, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[int])
	return len(found) > 0, err
}

// OfferingCircle is who hears of a released personal offering: the circle of its student (CircleOf), and nobody while its school year is in
// preparation (REQ-CUST-GOV-062, slice 11A.2a).
func OfferingCircle(ctx context.Context, db Querier, today time.Time, offeringID, studentID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id WHERE o.offering_id = $1::uuid AND NOT year_released(e.academic_year_id)`, offeringID)
	if err != nil {
		return nil, err
	}
	prepared, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil || len(prepared) > 0 {
		return nil, err
	}
	return CircleOf(ctx, db, today, studentID)
}

// OfferingScopes names who gets the live event of an offering: a released one reaches the teachers, the
// office, the families of the students whose grid it is on (the scope grid:<grid>:<school year>, slice 2D.10:
// a payload must be safe for all its scopes) and the circle of each student enrolled in it; a draft reaches
// only its teachers and the office, and a personal offering its teachers, the office and, once released, the
// circle of its student (UJ-14.E11) and every teacher (every teacher reads it, question 11, slice 2D.9).
// personalStudentID is empty for a normal offering.
// formerGrids are the grids a change of grid took the offering from: their families are told that it left.
// An offering of a school year in preparation reaches staff alone, whatever its state (REQ-CUST-GOV-062, slice 11A.2a).
func OfferingScopes(ctx context.Context, tx Querier, now time.Time, offeringID string, draft bool, personalStudentID string, formerGrids ...string) ([]string, error) {
	if !draft && personalStudentID == "" {
		rows, err := tx.Query(ctx, `
			SELECT o.grid_id::text, e.academic_year_id::text FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
			WHERE o.offering_id = $1::uuid AND year_released(e.academic_year_id)`, offeringID)
		if err != nil {
			return nil, err
		}
		var grid, year string
		for rows.Next() {
			if err := rows.Scan(&grid, &year); err != nil {
				return nil, err
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		scopes := []string{events.ScopeOffice, events.ScopeTeachers}
		if grid != "" { // none for an offering of a year in preparation
			scopes = append(scopes, events.GridScope(grid, year))
			for _, g := range formerGrids {
				if g != "" && g != grid && !slices.Contains(scopes, events.GridScope(g, year)) {
					scopes = append(scopes, events.GridScope(g, year))
				}
			}
		}
		rows, err = tx.Query(ctx, `
			SELECT DISTINCT pl.student_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			WHERE en.offering_id = $1::uuid AND en.status NOT IN ('CANCELLED', 'REJECTED')`, offeringID)
		if err != nil {
			return nil, err
		}
		students, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		for _, st := range students {
			circle, err := CircleOf(ctx, tx, Day(now), st)
			if err != nil {
				return nil, err
			}
			for _, u := range circle {
				if !slices.Contains(scopes, events.UserScope(u)) {
					scopes = append(scopes, events.UserScope(u))
				}
			}
		}
		return scopes, nil
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid`, offeringID)
	if err != nil {
		return nil, err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	if !draft {
		circle, err := OfferingCircle(ctx, tx, Day(now), offeringID, personalStudentID)
		if err != nil {
			return nil, err
		}
		users = append(users, circle...)
	}
	scopes := []string{events.ScopeOffice}
	if !draft {
		scopes = append(scopes, events.ScopeTeachers)
	}
	for _, u := range users {
		if !slices.Contains(scopes, events.UserScope(u)) {
			scopes = append(scopes, events.UserScope(u))
		}
	}
	return scopes, nil
}
