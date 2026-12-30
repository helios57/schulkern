package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the import of the roster (internal/core/adapters) writes on the people it matched by external ID, in its transaction.
// It computes what differs; nothing here deletes a record.

// SetEnrolment gives a student the grade and class from today on. The enrolment that holds today
// ends yesterday and a new one with the same coach runs to its end, so the history keeps the old
// class; an enrolment that starts today is changed in place. A student without an enrolment today
// gets one from today to the end of the class's school year.
func SetEnrolment(ctx context.Context, db DB, today time.Time, studentID string, grade int, classID string) error {
	if grade < MinGrade || grade > MaxGrade {
		return invalid("grade")
	}
	day := today.Format(time.DateOnly)
	var from, to time.Time
	var coach string
	err := db.QueryRow(ctx, `
		SELECT lower(active_period), upper(active_period), coalesce(coach_user_id::text, '')
		FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date FOR UPDATE`,
		studentID, day).Scan(&from, &to, &coach)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		_, err = db.Exec(ctx, `
			INSERT INTO student_enrollments (student_id, active_period, grade, class_id)
			SELECT $1::uuid, daterange($2::date, upper(y.period)), $3, c.class_id
			FROM classes c JOIN academic_years y USING (academic_year_id) WHERE c.class_id = $4::uuid`,
			studentID, day, grade, classID)
	case err != nil:
	case from.Format(time.DateOnly) == day:
		_, err = db.Exec(ctx, `
			UPDATE student_enrollments SET grade = $3, class_id = $4::uuid
			WHERE student_id = $1::uuid AND active_period @> $2::date`, studentID, day, grade, classID)
	default:
		if _, err = db.Exec(ctx, `
			UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date)
			WHERE student_id = $1::uuid AND active_period @> $2::date`, studentID, day); err != nil {
			break
		}
		_, err = db.Exec(ctx, `
			INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
			VALUES ($1::uuid, daterange($2::date, $3::date), $4, $5::uuid, NULLIF($6, '')::uuid)`,
			studentID, day, to.Format(time.DateOnly), grade, classID, coach)
	}
	if err != nil {
		return fmt.Errorf("people: changing an enrolment: %w", err)
	}
	return nil
}

// SetStaffName writes a staff member's name as the file holds it.
func SetStaffName(ctx context.Context, db DB, now time.Time, userID, first, last string) error {
	first, last = strings.TrimSpace(first), strings.TrimSpace(last)
	if first == "" || last == "" {
		return invalid("name")
	}
	if _, err := db.Exec(ctx, `UPDATE users SET first_name = $2, last_name = $3, updated_at = $4 WHERE user_id = $1::uuid`,
		userID, first, last, now); err != nil {
		return fmt.Errorf("people: changing a staff member: %w", err)
	}
	return nil
}

// SetClassTeacher makes the teacher the class teacher of the class.
func SetClassTeacher(ctx context.Context, db DB, classID, userID string) error {
	if _, err := db.Exec(ctx, `UPDATE classes SET class_teacher_user_id = $2::uuid WHERE class_id = $1::uuid`, classID, userID); err != nil {
		return fmt.Errorf("people: changing a class teacher: %w", err)
	}
	return nil
}

// TouchStudent counts a change of a student's record (row_version) at the instant.
func TouchStudent(ctx context.Context, db DB, now time.Time, id string) error {
	return touchStudent(ctx, db, now, id)
}

// AnnounceChanged tells the office's open pages that the people changed (scope office, IDs only).
func AnnounceChanged(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	return changed(ctx, tx, now, id)
}

// AnnounceStudentChanged tells the office's open pages and the student's guardians' start pages that
// her record changed (no content; PROFILES §3: an import tells nobody personally).
func AnnounceStudentChanged(ctx context.Context, tx pgx.Tx, now, today time.Time, id string) error {
	guardians, err := guardianUsers(ctx, tx, today, id)
	if err != nil {
		return err
	}
	if err := childrenChanged(ctx, tx, now, id, guardians...); err != nil {
		return err
	}
	return changed(ctx, tx, now, id)
}
