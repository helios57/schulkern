package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// A student's level by hand (slice 2D.15, issue #361; REQ-CUST-GOV-028; UJ-17.S76, S101, E54, E102; ADR-24): it holds from
// a day of the school year until its end or the next change. student_levels has the one that holds until the end of the
// year, student_level_history those before a later change; nobody else reads or writes the two. Which level a student has
// on a day is the SQL function student_level_id, for every reader; here are only how she has it and what comes next. A
// class or grade change within the year leaves it alone, and the next school year has none.

// ErrSameLevel: the student has that level already, in the same way (nothing changes).
var ErrSameLevel = errors.New("people: the student has that level already")

// StudentLevel is a student's level on a day and how she has it. LevelID is "" when no level holds her grade and none was set.
type StudentLevel struct {
	LevelID, Name string
	// ByHand: set by hand from the day From on, for the school year YearName.
	ByHand   bool
	From     time.Time
	YearName string
	// GradeLevelID and GradeLevelName are the level of her grade: where a reset leads.
	GradeLevelID, GradeLevelName string
	// Next is the change that comes after the day, nil for none.
	Next *NextLevel
}

// NextLevel is a change of a student's level that is set already and begins on a later day.
type NextLevel struct {
	From   time.Time
	Name   string
	ByHand bool
}

// span is a level by hand from a day (included) to a day (left out; zero: the end of the school year).
type span struct {
	levelID  string
	from, to time.Time
}

func (s span) holds(day time.Time) bool {
	return !day.Before(s.from) && (s.to.IsZero() || day.Before(s.to))
}

// levelFacts are what the standing and the change of a student's level read: the enrolment of the day.
type levelFacts struct {
	grade            int
	yearID, yearName string
	first, last      time.Time // the school year, both days included
	levelID          string    // her level on the day (student_level_id)
	coachID          string
	studentUser      string
	studentName      string
	spans            []span // the levels by hand of the school year, by day
}

func readLevelFacts(ctx context.Context, db Querier, today time.Time, studentID string, lock bool) (levelFacts, error) {
	var f levelFacts
	sql := `
		SELECT e.grade::int, y.academic_year_id::text, y.name, lower(y.period), upper(y.period) - 1,
		       coalesce(student_level_id(e.student_id, $2::date, $2::date)::text, ''),
		       coalesce(coalesce(e.coach_user_id, c.class_teacher_user_id)::text, ''),
		       coalesce(s.user_id::text, ''), s.first_name || ' ' || s.last_name
		FROM student_enrollments e
		JOIN students s ON s.student_id = e.student_id
		JOIN classes c ON c.class_id = e.class_id
		JOIN academic_years y ON y.academic_year_id = c.academic_year_id
		WHERE e.student_id = $1::uuid AND e.active_period @> $2::date`
	if lock {
		sql += ` FOR UPDATE OF e`
	}
	if !isUUID(studentID) {
		return f, ErrNotFound
	}
	err := db.QueryRow(ctx, sql, studentID, today.Format(time.DateOnly)).Scan(&f.grade, &f.yearID, &f.yearName, &f.first, &f.last, &f.levelID,
		&f.coachID, &f.studentUser, &f.studentName)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, ErrNotFound
	}
	if err != nil {
		return f, fmt.Errorf("people: reading a student's level: %w", err)
	}
	// A row without a first day (the previous binary) holds from what the history leaves of the year.
	rows, err := db.Query(ctx, `
		SELECT level_id::text, lower(period), upper(period) FROM student_level_history WHERE student_id = $1::uuid AND academic_year_id = $2::uuid
		UNION ALL
		SELECT level_id::text, coalesce(from_day, (SELECT max(upper(h.period)) FROM student_level_history h
		                                           WHERE h.student_id = $1::uuid AND h.academic_year_id = $2::uuid), $3::date), NULL
		FROM student_levels WHERE student_id = $1::uuid AND academic_year_id = $2::uuid
		ORDER BY 2`, studentID, f.yearID, f.first.Format(time.DateOnly))
	if err != nil {
		return f, err
	}
	f.spans, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (span, error) {
		var x span
		var to *time.Time
		err := r.Scan(&x.levelID, &x.from, &to)
		if to != nil {
			x.to = *to
		}
		return x, err
	})
	return f, err
}

// spanOn is the level by hand on a day, nil for none.
func (f levelFacts) spanOn(day time.Time) *span {
	for i := range f.spans {
		if f.spans[i].holds(day) {
			return &f.spans[i]
		}
	}
	return nil
}

func levelName(levels []settings.Level, id string) string {
	for _, l := range levels {
		if l.ID == id {
			return l.Name
		}
	}
	return ""
}

// standing is the level on a day of the facts' school year: levelID is hers on that day.
func (f levelFacts) standing(levels []settings.Level, day time.Time, levelID string) StudentLevel {
	out := StudentLevel{LevelID: levelID, Name: levelName(levels, levelID)}
	if l, ok := settings.LevelOf(levels, f.grade); ok {
		out.GradeLevelID, out.GradeLevelName = l.ID, l.Name
	}
	var next time.Time
	if held := f.spanOn(day); held != nil {
		out.ByHand, out.From, out.YearName, next = true, held.from, f.yearName, held.to
	} else {
		for _, x := range f.spans {
			if x.from.After(day) {
				next = x.from
				break
			}
		}
	}
	if !next.IsZero() {
		out.Next = &NextLevel{From: next, Name: out.GradeLevelName}
		if x := f.spanOn(next); x != nil {
			out.Next.Name, out.Next.ByHand = levelName(levels, x.levelID), true
		}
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
	l := f.standing(levels, calendarDay(today), f.levelID)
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

// LockCoachOf is IsCoachOf inside the writing transaction: it locks the student's enrollment, so a coach change
// (MoveCoachees, or SaveClass changing the class teacher, which locks the enrolments of the students without an own
// coach) cannot slip in between the check and the write. IsCoachOf reads in a second statement, after the lock.
func LockCoachOf(ctx context.Context, db Querier, today time.Time, studentID, userID string) (bool, error) {
	if _, err := readLevelFacts(ctx, db, today, studentID, true); errors.Is(err, ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return IsCoachOf(ctx, db, today, studentID, userID)
}

// SetStudentLevel sets the student's level by hand from a day on until the end of the school year of today, or resets it
// from that day on when levelID is empty or the level of her grade. Everything set for the day or later gives way; what
// held before it stays, so the epochs that had begun keep their level. from zero is today. ErrNotFound for a student not
// enrolled today, ErrInvalid "level_id" for an unknown level and "from_day" for a day outside the school year,
// ErrSameLevel when nothing would change. One audit row; the family is told, and the coach when someone else did it (the
// batch leaves out the actor).
func SetStudentLevel(ctx context.Context, db TxDB, now, today, from time.Time, actor Actor, studentID, levelID string, batch *notify.Batch) (LevelSet, error) {
	if levelID != "" && !isUUID(levelID) {
		return LevelSet{}, invalid("level_id")
	}
	f, err := readLevelFacts(ctx, db, today, studentID, true)
	if err != nil {
		return LevelSet{}, err
	}
	day := calendarDay(from)
	if from.IsZero() {
		day = calendarDay(today)
	}
	if day.Before(f.first) || day.After(f.last) {
		return LevelSet{}, invalid("from_day")
	}
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return LevelSet{}, err
	}
	if levelID != "" && !slices.ContainsFunc(levels, func(l settings.Level) bool { return l.ID == levelID }) {
		return LevelSet{}, invalid("level_id")
	}
	grade, _ := settings.LevelOf(levels, f.grade)
	// The level of her grade is the reset: a hand level that equals it would only pin her to it against a later move.
	if levelID == grade.ID {
		levelID = ""
	}
	held, before := f.spanOn(day), grade.Name
	if held != nil {
		before = levelName(levels, held.levelID)
	} else if levelID == "" && len(f.spans) > 0 {
		before = levelName(levels, f.spans[len(f.spans)-1].levelID) // a change set for a later day is taken back
	}
	// Nothing changes when the level by hand (or none) holds already on the day and until the end of the year.
	later := slices.ContainsFunc(f.spans, func(x span) bool { return x.from.After(day) })
	if held == nil && levelID == "" && !later || held != nil && held.levelID == levelID && held.to.IsZero() {
		return LevelSet{}, ErrSameLevel
	}
	if err := writeLevels(ctx, db, now, actor, studentID, f, day, levelID); err != nil {
		return LevelSet{}, err
	}
	if f, err = readLevelFacts(ctx, db, today, studentID, false); err != nil {
		return LevelSet{}, err
	}
	after, dayText := grade.Name, day.Format("02.01.2006")
	if levelID != "" {
		after = levelName(levels, levelID)
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.StudentLevelSet,
		SubjectKind: audit.KindStudent, SubjectID: studentID, Field: "level", Before: before, After: strings.TrimSpace(after + " (" + dayText + ")")}); err != nil {
		return LevelSet{}, err
	}
	family, _, err := familyOf(ctx, db, today, studentID)
	if err != nil {
		return LevelSet{}, err
	}
	recipients := append([]string{f.studentUser, f.coachID}, family...)
	params := notify.Params{Before: before, After: after, From: dayText}
	if levelID != "" {
		params.Subject = f.yearName
	}
	if _, err := batch.Add(ctx, db, notify.Notice{Kind: notify.KindStudentLevel, SubjectKind: notify.SubjectStudent, SubjectID: studentID, Params: params},
		recipients...); err != nil {
		return LevelSet{}, err
	}
	return LevelSet{Level: f.standing(levels, calendarDay(today), f.levelID), Facts: nonEmpty(append([]string{f.studentUser}, family...)...)}, nil
}

// calendarDay is the calendar day of a time at midnight UTC, as pgx reads a date.
func calendarDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// writeLevels makes levelID ("" for none) the level by hand from the day on: every level set for the day or later goes, the
// one that held until then ends the day before.
func writeLevels(ctx context.Context, db TxDB, now time.Time, actor Actor, studentID string, f levelFacts, day time.Time, levelID string) error {
	on := day.Format(time.DateOnly)
	type write struct {
		sql  string
		args []any
	}
	var writes []write
	for _, x := range f.spans {
		if x.to.IsZero() && x.from.Before(day) {
			// The level that held until the end of the year keeps its days before the change, with who set it and when.
			writes = append(writes, write{`
				INSERT INTO student_level_history (student_id, academic_year_id, level_id, period, set_by, set_at)
				SELECT student_id, academic_year_id, level_id, daterange($3::date, $4::date), set_by, set_at
				FROM student_levels WHERE student_id = $1::uuid AND academic_year_id = $2::uuid`, []any{studentID, f.yearID, x.from.Format(time.DateOnly), on}})
		}
	}
	writes = append(writes,
		write{`DELETE FROM student_level_history WHERE student_id = $1::uuid AND academic_year_id = $2::uuid AND lower(period) >= $3::date`, []any{studentID, f.yearID, on}},
		write{`
			UPDATE student_level_history SET period = daterange(lower(period), $3::date)
			WHERE student_id = $1::uuid AND academic_year_id = $2::uuid AND upper(period) > $3::date`, []any{studentID, f.yearID, on}},
		write{`DELETE FROM student_levels WHERE student_id = $1::uuid AND academic_year_id = $2::uuid`, []any{studentID, f.yearID}})
	if levelID != "" {
		writes = append(writes, write{`
			INSERT INTO student_levels (student_id, academic_year_id, level_id, from_day, set_by, set_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4::date, $5::uuid, $6)`, []any{studentID, f.yearID, levelID, on, actor.UserID, now}})
	}
	for _, w := range writes {
		if _, err := db.Exec(ctx, w.sql, w.args...); err != nil {
			return fmt.Errorf("people: writing a student's levels: %w", err)
		}
	}
	return nil
}
