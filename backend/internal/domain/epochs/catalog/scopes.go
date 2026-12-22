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

// CoachDay is the day whose coach (CoachSQL) looks after what an epoch left open for a student: the day itself while she is enrolled on
// it, else the last day of the epoch (slice 2F.10): the enrolments end with the school year, and the completions of its last epoch are
// recorded and told in the summer.
func CoachDay(ctx context.Context, db DB, day time.Time, e Epoch, student string) (time.Time, error) {
	var enrolled bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date)`,
		student, day.Format(time.DateOnly)).Scan(&enrolled); err != nil {
		return day, err
	}
	if enrolled || day.Before(e.Last) {
		return day, nil
	}
	return e.Last, nil
}

// CoachFor is the coach of CoachDay, "" for none.
func CoachFor(ctx context.Context, db DB, day time.Time, e Epoch, student string) (string, error) {
	d, err := CoachDay(ctx, db, day, e, student)
	if err != nil {
		return "", err
	}
	var coach string
	err = db.QueryRow(ctx, `SELECT coalesce(`+CoachSQL("$1::uuid", "$2::date")+`::text, '')`, student, d.Format(time.DateOnly)).Scan(&coach)
	return coach, err
}

// CircleOf lists the accounts of a student's circle: her own, her guardians' and her coach's of today
// (CoachSQL), for the notice and the live event of a personal offering. Only guardians with custody or
// academic view and not info-only count (PROFILES §3, *Family*), by their link of today.
func CircleOf(ctx context.Context, db Querier, today time.Time, studentID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT u FROM (
		    SELECT user_id::text AS u FROM students WHERE student_id = $1::uuid
		    UNION ALL SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		            WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date
		            AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		    UNION ALL SELECT `+CoachSQL("$1::uuid", "$2::date")+`::text) x
		WHERE u IS NOT NULL ORDER BY u`, studentID, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// OfferingScopes names who gets the live event of an offering: a released one reaches the teachers, the
// office, the families of the students whose grid it is on (the scope grid:<grid>:<school year>, slice 2D.10:
// a payload must be safe for all its scopes) and the circle of each student enrolled in it; a draft reaches
// only its teachers and the office, and a personal offering its teachers, the office and, once released, the
// circle of its student (UJ-14.E11) and every teacher (every teacher reads it, question 11, slice 2D.9).
// personalStudentID is empty for a normal offering.
// formerGrids are the grids a change of grid took the offering from: their families are told that it left.
func OfferingScopes(ctx context.Context, tx Querier, now time.Time, offeringID string, draft bool, personalStudentID string, formerGrids ...string) ([]string, error) {
	if !draft && personalStudentID == "" {
		rows, err := tx.Query(ctx, `
			SELECT o.grid_id::text, e.academic_year_id::text FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id WHERE o.offering_id = $1::uuid`, offeringID)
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
		if grid != "" { // an offering that does not exist has no grid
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
		circle, err := CircleOf(ctx, tx, Day(now), personalStudentID)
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
