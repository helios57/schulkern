package people

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// A student's level by hand (slice 2D.15; REQ-CUST-GOV-028; UJ-17.S76, E54; ADR-24): one row of student_levels per
// student and school year. No row is the level that holds her grade; a class or grade change within the year leaves the
// row alone, the next school year has none, and a reset deletes it. Her time grid, the levels of her class and every
// count by level read it.

// ErrSameLevel: the student has that level already, in the same way (nothing changes).
var ErrSameLevel = errors.New("people: the student has that level already")

// StudentLevel is a student's level and how she has it. LevelID is "" when no level holds her grade and none was set.
type StudentLevel struct {
	LevelID, Name string
	// ByHand: set for the school year YearName.
	ByHand   bool
	YearName string
	// GradeLevelID and GradeLevelName are the level of her grade: where a reset leads.
	GradeLevelID, GradeLevelName string
}

// levelFacts are what the standing and the change of a student's level read: the enrolment of the day.
type levelFacts struct {
	grade                  int
	yearID, yearName       string
	handID                 string
	classTeacher, coachID  string
	studentUser, coachName string
	studentName            string
}

func readLevelFacts(ctx context.Context, db Querier, today time.Time, studentID string, lock bool) (levelFacts, error) {
	var f levelFacts
	sql := `
		SELECT e.grade::int, y.academic_year_id::text, y.name, coalesce(sl.level_id::text, ''),
		       coalesce(coalesce(e.coach_user_id, c.class_teacher_user_id)::text, ''),
		       coalesce(s.user_id::text, ''), s.first_name || ' ' || s.last_name
		FROM student_enrollments e
		JOIN students s ON s.student_id = e.student_id
		JOIN classes c ON c.class_id = e.class_id
		JOIN academic_years y ON y.academic_year_id = c.academic_year_id
		LEFT JOIN student_levels sl ON sl.student_id = e.student_id AND sl.academic_year_id = y.academic_year_id
		WHERE e.student_id = $1::uuid AND e.active_period @> $2::date`
	if lock {
		sql += ` FOR UPDATE OF e`
	}
	if !isUUID(studentID) {
		return f, ErrNotFound
	}
	err := db.QueryRow(ctx, sql, studentID, today.Format(time.DateOnly)).Scan(&f.grade, &f.yearID, &f.yearName, &f.handID, &f.coachID, &f.studentUser, &f.studentName)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, ErrNotFound
	}
	if err != nil {
		return f, fmt.Errorf("people: reading a student's level: %w", err)
	}
	return f, nil
}

func (f levelFacts) standing(levels []settings.Level) StudentLevel {
	out := StudentLevel{YearName: f.yearName}
	if l, ok := settings.LevelOf(levels, f.grade); ok {
		out.GradeLevelID, out.GradeLevelName = l.ID, l.Name
		out.LevelID, out.Name = l.ID, l.Name
	}
	if f.handID != "" {
		for _, l := range levels {
			if l.ID == f.handID {
				out.LevelID, out.Name, out.ByHand = l.ID, l.Name, true
			}
		}
	}
	if !out.ByHand {
		out.YearName = ""
	}
	return out
}

// ReadStudentLevel is a student's level today; nil while she has no enrolment today.
func ReadStudentLevel(ctx context.Context, db Querier, today time.Time, studentID string) (*StudentLevel, error) {
	f, err := readLevelFacts(ctx, db, today, studentID, false)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return nil, err
	}
	l := f.standing(levels)
	return &l, nil
}

// LevelSet is the outcome of SetStudentLevel.
type LevelSet struct {
	Level StudentLevel
	// Facts are the accounts whose live streams follow the new grid: the student's and her guardians' with custody or
	// academic view.
	Facts []string
}

// IsCoachOf reports whether the user acts as the student's coach today: her coach (her own assignment, else the class
// teacher) or that coach's deputy of today (slice 2D.19), the authz fact CoachOf.
func IsCoachOf(ctx context.Context, db Querier, today time.Time, studentID, userID string) (bool, error) {
	r, err := CoachRelations(ctx, db, today, userID, studentID)
	return err == nil && r.CoachOf(studentID), err
}

// LockCoachOf is IsCoachOf inside the writing transaction: it locks the student's class and enrollment, so a coach
// change cannot slip in between the check and the write.
func LockCoachOf(ctx context.Context, db Querier, today time.Time, studentID, userID string) (bool, error) {
	// The class first, shared, then the enrolment: SaveClass takes the class and then the enrolments of its
	// students in the same order, so a change of the class teacher cannot slip in between the check and the write
	// and the two cannot deadlock. An unknown student or class locks nothing.
	if isUUID(studentID) {
		if err := lockRows(ctx, db, `
			SELECT 1 FROM classes WHERE class_id = (SELECT e.class_id FROM student_enrollments e
			                                        WHERE e.student_id = $1::uuid AND e.active_period @> $2::date)
			FOR SHARE`, studentID, today.Format(time.DateOnly)); err != nil {
			return false, fmt.Errorf("people: locking a student's class: %w", err)
		}
	}
	if _, err := readLevelFacts(ctx, db, today, studentID, true); errors.Is(err, ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return IsCoachOf(ctx, db, today, studentID, userID)
}

// SetStudentLevel sets the student's level by hand for the school year of today, or resets it when levelID is empty or
// the level of her grade. ErrNotFound for a student not enrolled today, ErrInvalid "level_id" for an unknown level,
// ErrSameLevel when nothing would change. One audit row; the family is told, and the coach when someone else did it
// (the batch leaves out the actor).
func SetStudentLevel(ctx context.Context, db TxDB, now, today time.Time, actor Actor, studentID, levelID string, batch *notify.Batch) (LevelSet, error) {
	if levelID != "" && !isUUID(levelID) {
		return LevelSet{}, invalid("level_id")
	}
	f, err := readLevelFacts(ctx, db, today, studentID, true)
	if err != nil {
		return LevelSet{}, err
	}
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return LevelSet{}, err
	}
	before := f.standing(levels)
	if levelID != "" {
		known := false
		for _, l := range levels {
			known = known || l.ID == levelID
		}
		if !known {
			return LevelSet{}, invalid("level_id")
		}
	}
	// The level of her grade is the reset: a hand level that equals it would only pin her to it against a later move.
	if levelID == before.GradeLevelID {
		levelID = ""
	}
	if (levelID == "" && f.handID == "") || levelID == f.handID {
		return LevelSet{}, ErrSameLevel
	}
	if levelID == "" {
		_, err = db.Exec(ctx, `DELETE FROM student_levels WHERE student_id = $1::uuid AND academic_year_id = $2::uuid`, studentID, f.yearID)
	} else {
		_, err = db.Exec(ctx, `
			INSERT INTO student_levels (student_id, academic_year_id, level_id, set_by, set_at) VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5)
			ON CONFLICT (student_id, academic_year_id) DO UPDATE SET level_id = EXCLUDED.level_id, set_by = EXCLUDED.set_by, set_at = EXCLUDED.set_at`,
			studentID, f.yearID, levelID, actor.UserID, now)
	}
	if err != nil {
		return LevelSet{}, fmt.Errorf("people: setting a student's level: %w", err)
	}
	f.handID = levelID
	after := f.standing(levels)
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.StudentLevelSet,
		SubjectKind: audit.KindStudent, SubjectID: studentID, Field: "level", Before: before.Name, After: after.Name}); err != nil {
		return LevelSet{}, err
	}
	family, _, err := familyOf(ctx, db, today, studentID)
	if err != nil {
		return LevelSet{}, err
	}
	recipients := append([]string{f.studentUser, f.coachID}, family...)
	params := notify.Params{Before: before.Name, After: after.Name}
	if after.ByHand {
		params.Subject = f.yearName
	}
	if _, err := batch.Add(ctx, db, notify.Notice{Kind: notify.KindStudentLevel, SubjectKind: notify.SubjectStudent, SubjectID: studentID, Params: params},
		recipients...); err != nil {
		return LevelSet{}, err
	}
	return LevelSet{Level: after, Facts: nonEmpty(append([]string{f.studentUser}, family...)...)}, nil
}
