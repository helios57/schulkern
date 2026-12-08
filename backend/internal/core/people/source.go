package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Writes from the source (REQ-TECH-SYS-011; slice 1A.4): what the roster sync (internal/core/adapters)
// changes on the people it matched by external ID. The sync computes what differs; these functions
// write it in the sync's transaction. A student's imported fields go through WriteFromSource, so a
// local correction survives (corrections.go). Nothing here deletes a record: a record the source no
// longer has is marked (SetMissing).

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

// SetMissing marks a record of the source as missing from it since the instant, or removes the
// mark (nil). kind is KindStudent or KindStaff.
func SetMissing(ctx context.Context, db DB, kind Kind, id string, since *time.Time) error {
	table, key := sourceTable(kind)
	if table == "" {
		return invalid("kind")
	}
	if _, err := db.Exec(ctx, `UPDATE `+table+` SET missing_since = $2 WHERE `+key+` = $1::uuid`, id, since); err != nil {
		return fmt.Errorf("people: marking a missing record: %w", err)
	}
	return nil
}

// MarkSynced records that the source confirmed the record at the instant (the person page's "last
// sync"). kind is KindStudent, KindGuardian or KindStaff.
func MarkSynced(ctx context.Context, db DB, kind Kind, id string, at time.Time) error {
	table, key := sourceTable(kind)
	if kind == KindGuardian {
		table, key = "guardians", "guardian_id"
	}
	if table == "" {
		return invalid("kind")
	}
	if _, err := db.Exec(ctx, `UPDATE `+table+` SET external_synced_at = $2 WHERE `+key+` = $1::uuid`, id, at); err != nil {
		return fmt.Errorf("people: marking a synced record: %w", err)
	}
	return nil
}

func sourceTable(kind Kind) (table, key string) {
	switch kind {
	case KindStudent:
		return "students", "student_id"
	case KindStaff:
		return "users", "user_id"
	}
	return "", ""
}

// SetStaffName writes a staff member's name as the source holds it.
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
// her record changed (no content; PROFILES §3: a sync tells nobody personally).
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
