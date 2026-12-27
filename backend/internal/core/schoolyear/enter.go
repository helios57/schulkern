// Package schoolyear answers which school year is today's and which years a person may see, and keeps what a school prepares for the next one
// (REQ-CUST-ACAD-080 to -084, REQ-CUST-GOV-062; ADR-31; docs/architecture/SCHOOL-YEAR.md). Nothing prepared stands in a table of facts: a
// child is enrolled in a released year or not at all. core/people reads the table of the children who wait itself, because this package imports it.
package schoolyear

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Querier reads, in a transaction or from the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Actor is who makes a change: the account and the roles of the session.
type Actor struct {
	UserID string
	Roles  authz.Role
}

// Source is where an entry comes from.
type Source string

// The sources of an entry.
const (
	Office    Source = "OFFICE"
	Admission Source = "ADMISSION"
	Import    Source = "IMPORT"
)

// Guardian is somebody the office names as a guardian of a child who enters. She is words in the entry: her account, her role and her link come with the
// enrolment, in the same transaction, and nothing of her account changes before (REQ-CUST-GOV-062).
type Guardian struct {
	FirstName, LastName, Email string
	// TrialAddress: the office said that the address of the child's trial is hers (people.NewGuardian).
	TrialAddress bool
}

// Entry is a child who enters the school on a day. Her record exists. ClassID and CoachUserID may be empty: nobody has chosen them yet.
type Entry struct {
	StudentID string
	FirstDay  time.Time
	Grade     int
	ClassID   string
	// CoachUserID "" is the class teacher, as for every enrolment.
	CoachUserID string
	// Guardian is nil when nobody is named; an entry that has one keeps her then. After an accepted offer the guardians are linked by the caller.
	Guardian *Guardian
	Source   Source
}

// State says what became of an entry.
type State int

const (
	// Waiting: the year is in preparation or does not exist, or no class is chosen. She has no enrolment, so nothing that hangs on one either.
	// Nobody but the readers of the preparation learns class and coach.
	Waiting State = iota + 1
	// Enrolled: she has her enrolment from the first day on.
	Enrolled
)

// StudentEnrolled is the fact that a child who waited is enrolled, by the release of the year or because she got her class later. Its handlers
// run in that transaction (feature.Registrar.OnFact). A call of Enter that enrols at once causes none: the caller is in the transaction.
type StudentEnrolled struct {
	StudentID string
	// FirstDay is the first day of the enrolment.
	FirstDay time.Time
}

// FactName implements feature.Fact.
func (StudentEnrolled) FactName() string { return "StudentEnrolled" }

// ErrInvalid is a wrong value: ErrInvalid.Field names it ("student_id", "first_day", "grade", "class_id", "coach_user_id", "source").
type ErrInvalid struct{ Field string }

func (e ErrInvalid) Error() string { return "schoolyear: invalid " + e.Field }

var (
	// ErrNotFound: there is no such student.
	ErrNotFound = errors.New("schoolyear: not found")
	// ErrAlreadyEnrolled: she is enrolled on the first day or later, otherwise than the entry says.
	ErrAlreadyEnrolled = errors.New("schoolyear: already enrolled")
)

// Day is the calendar day of an instant in Zurich, at midnight UTC as pgx reads a date.
func Day(t time.Time) time.Time {
	z := t.In(clock.Zurich)
	return time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// Enter brings a child into the school on a day: at once with an enrolment when the school year of that day is released and her class is known,
// else as an entry that waits for the year or the class. The year of a day between two years is the one that follows. The same call again
// changes nothing; another one for a child who waits replaces her entry. now is the instant of the injected clock; tx is the caller's
// transaction. It locks the year, then the student: the order of the release.
func Enter(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, e Entry) (State, error) {
	day := e.FirstDay.Format(time.DateOnly)
	switch {
	case !isUUID(e.StudentID):
		return 0, ErrInvalid{"student_id"}
	case e.FirstDay.IsZero() || day < Day(now).Format(time.DateOnly):
		return 0, ErrInvalid{"first_day"}
	case e.Grade < 0 || e.Grade > 12:
		return 0, ErrInvalid{"grade"}
	case e.ClassID != "" && !isUUID(e.ClassID):
		return 0, ErrInvalid{"class_id"}
	case e.CoachUserID != "" && !isUUID(e.CoachUserID):
		return 0, ErrInvalid{"coach_user_id"}
	case e.Source != Office && e.Source != Admission && e.Source != Import:
		return 0, ErrInvalid{"source"}
	}
	var yearID, from, to string
	var released bool
	err := tx.QueryRow(ctx, `
		SELECT academic_year_id::text, greatest(lower(period), $1::date)::text, upper(period)::text FROM academic_years
		WHERE upper(period) > $1::date ORDER BY lower(period) LIMIT 1 FOR SHARE`, day).Scan(&yearID, &from, &to)
	if err == nil {
		// Asked once the lock is held: a release that was under way is seen.
		err = tx.QueryRow(ctx, `SELECT year_released($1::uuid)`, yearID).Scan(&released)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("schoolyear: reading the year of an entry: %w", err)
	}
	var one int
	err = tx.QueryRow(ctx, `SELECT 1 FROM students WHERE student_id = $1::uuid FOR NO KEY UPDATE`, e.StudentID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("schoolyear: locking a student: %w", err)
	}
	if err := checkPlace(ctx, tx, yearID, e); err != nil {
		return 0, err
	}
	var g Guardian
	if e.Guardian != nil {
		g = Guardian{FirstName: strings.TrimSpace(e.Guardian.FirstName), LastName: strings.TrimSpace(e.Guardian.LastName), TrialAddress: e.Guardian.TrialAddress}
		if g.Email, err = people.GuardianToBe(ctx, tx, g.FirstName, g.LastName, e.Guardian.Email); err != nil {
			return 0, err
		}
	}
	var enrolled, same bool
	if err := tx.QueryRow(ctx, `
		SELECT count(*) > 0, coalesce(bool_and(lower(active_period) = $3::date AND grade = $4 AND class_id = nullif($5, '')::uuid
		                                       AND coach_user_id IS NOT DISTINCT FROM nullif($6, '')::uuid), false)
		FROM student_enrollments WHERE student_id = $1::uuid AND upper(active_period) > $2::date`,
		e.StudentID, day, orDay(from, day), e.Grade, e.ClassID, e.CoachUserID).Scan(&enrolled, &same); err != nil {
		return 0, fmt.Errorf("schoolyear: reading the enrolments: %w", err)
	}
	if enrolled && !same {
		return 0, ErrAlreadyEnrolled
	}
	if enrolled {
		return Enrolled, nil
	}
	entry := audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.StudentEnters, SubjectKind: audit.KindStudent,
		SubjectID: e.StudentID, Field: "first_day", After: orDate(from, e.FirstDay).Format("02.01.2006")}
	if yearID != "" && released && e.ClassID != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
			VALUES ($1::uuid, daterange($2::date, $3::date), $4, $5::uuid, nullif($6, '')::uuid)`,
			e.StudentID, from, to, e.Grade, e.ClassID, e.CoachUserID); err != nil {
			return 0, fmt.Errorf("schoolyear: enrolling: %w", err)
		}
		var was Guardian
		if err := tx.QueryRow(ctx, `DELETE FROM student_entries WHERE student_id = $1::uuid
			RETURNING coalesce(guardian_first_name, ''), coalesce(guardian_last_name, ''), coalesce(guardian_email, ''), guardian_trial_address`, e.StudentID).
			Scan(&was.FirstName, &was.LastName, &was.Email, &was.TrialAddress); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("schoolyear: ending an entry: %w", err)
		}
		if g == (Guardian{}) {
			g = was
		}
		if err := link(ctx, tx, now, actor, e.StudentID, g); err != nil {
			return 0, err
		}
		// Of a child who came for a trial the office was asked for the first day (REQ-CUST-COMM-033): it stays when the entry ends.
		var trial bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM trial_children WHERE student_id = $1::uuid)`, e.StudentID).Scan(&trial); err != nil {
			return 0, fmt.Errorf("schoolyear: reading the trial of a child: %w", err)
		}
		if trial {
			if _, err := people.FillReportFacts(ctx, tx, e.StudentID, people.ReportFacts{EnteredOn: orDate(from, e.FirstDay).Format(time.DateOnly)}, true); err != nil {
				return 0, err
			}
		}
		return Enrolled, audit.Append(ctx, tx, now, entry)
	}
	entry.After = e.FirstDay.Format("02.01.2006")
	// Nothing is written, and nothing audited, when she waits with the same values already.
	tag, err := tx.Exec(ctx, `
		INSERT INTO student_entries AS s (student_id, first_day, grade, class_id, coach_user_id, source, entered_by, entered_at, guardian_first_name, guardian_last_name, guardian_email,
		    guardian_trial_address)
		VALUES ($1::uuid, $2::date, $3, nullif($4, '')::uuid, nullif($5, '')::uuid, $6, nullif($7, '')::uuid, $8, nullif($9, ''), nullif($10, ''), nullif($11, ''), $12)
		ON CONFLICT (student_id) DO UPDATE SET first_day = EXCLUDED.first_day, grade = EXCLUDED.grade, class_id = EXCLUDED.class_id,
		       coach_user_id = EXCLUDED.coach_user_id, source = EXCLUDED.source, entered_by = EXCLUDED.entered_by, entered_at = EXCLUDED.entered_at,
		       guardian_first_name = coalesce(EXCLUDED.guardian_first_name, s.guardian_first_name), guardian_last_name = coalesce(EXCLUDED.guardian_last_name, s.guardian_last_name),
		       guardian_email = coalesce(EXCLUDED.guardian_email, s.guardian_email),
		       guardian_trial_address = CASE WHEN EXCLUDED.guardian_email IS NULL THEN s.guardian_trial_address ELSE EXCLUDED.guardian_trial_address END, row_version = s.row_version + 1
		WHERE (s.first_day, s.grade, s.class_id, s.coach_user_id) IS DISTINCT FROM (EXCLUDED.first_day, EXCLUDED.grade, EXCLUDED.class_id, EXCLUDED.coach_user_id)
		   OR EXCLUDED.guardian_email IS NOT NULL AND (s.guardian_first_name, s.guardian_last_name, s.guardian_email, s.guardian_trial_address)
		      IS DISTINCT FROM (EXCLUDED.guardian_first_name, EXCLUDED.guardian_last_name, EXCLUDED.guardian_email, EXCLUDED.guardian_trial_address)`,
		e.StudentID, day, e.Grade, e.ClassID, e.CoachUserID, string(e.Source), actor.UserID, now, g.FirstName, g.LastName, g.Email, g.TrialAddress)
	if err != nil {
		return 0, fmt.Errorf("schoolyear: writing an entry: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return Waiting, nil
	}
	return Waiting, audit.Append(ctx, tx, now, entry)
}

// link makes the person the office named with a child who is enrolled now her guardian: the one moment in which an account is made, gets the role or
// opens again, and in which the link begins.
func link(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, studentID string, g Guardian) error {
	if g == (Guardian{}) {
		return nil
	}
	var locale string
	if err := tx.QueryRow(ctx, `SELECT preferred_locale FROM students WHERE student_id = $1::uuid`, studentID).Scan(&locale); err != nil {
		return fmt.Errorf("schoolyear: reading the language of a family: %w", err)
	}
	id, created, _, err := people.LinkGuardian(ctx, tx, now, Day(now), studentID, people.NewGuardian{FirstName: g.FirstName, LastName: g.LastName, Email: g.Email,
		Locale: i18n.Locale(locale), Flags: people.DefaultFlags, CreatedBy: actor.UserID, TrialAddress: g.TrialAddress})
	if err != nil {
		return err
	}
	if created {
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.PersonCreated, SubjectKind: audit.KindGuardian, SubjectID: id}); err != nil {
			return err
		}
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.GuardianLinked, SubjectKind: audit.KindGuardian, SubjectID: id,
		RelatedID: studentID, Field: "flags", After: strings.Join(people.DefaultFlags.Names(), ",")})
}

// checkPlace refuses a class of another year, or an archived one, and whoever cannot be chosen as a coach (may_coach).
func checkPlace(ctx context.Context, tx pgx.Tx, yearID string, e Entry) error {
	var class, coach bool
	if err := tx.QueryRow(ctx, `
		SELECT $1 = '' OR EXISTS (SELECT 1 FROM classes WHERE class_id = nullif($1, '')::uuid AND academic_year_id = nullif($2, '')::uuid AND archived_at IS NULL),
		       $3 = '' OR may_coach(nullif($3, '')::uuid)`,
		e.ClassID, yearID, e.CoachUserID).Scan(&class, &coach); err != nil {
		return fmt.Errorf("schoolyear: reading class and coach: %w", err)
	}
	if !class {
		return ErrInvalid{"class_id"}
	}
	if !coach {
		return ErrInvalid{"coach_user_id"}
	}
	return nil
}

func orDay(from, day string) string {
	if from == "" {
		return day
	}
	return from
}

// orDate is the day from ("" for none) or else day.
func orDate(from string, day time.Time) time.Time {
	if t, err := time.Parse(time.DateOnly, from); err == nil {
		return t
	}
	return day
}

// Entering counts the children who enter the school in the span of days [from, to), those who wait and those who are enrolled already, by the
// level of their grade ("" for a grade that no level holds): what the places per level and entry year are compared with. A child who was at the
// school before does not enter.
func Entering(ctx context.Context, db Querier, from, to time.Time) (map[string]int, error) {
	rows, err := db.Query(ctx, `
		SELECT coalesce(l.level_id::text, ''), count(*)::int FROM (
		    SELECT grade FROM student_entries WHERE first_day >= $1::date AND first_day < $2::date
		    UNION ALL
		    SELECT e.grade FROM student_enrollments e WHERE lower(e.active_period) >= $1::date AND lower(e.active_period) < $2::date
		      AND NOT EXISTS (SELECT 1 FROM student_enrollments b WHERE b.student_id = e.student_id AND lower(b.active_period) < lower(e.active_period))) x
		LEFT JOIN school_levels l ON x.grade BETWEEN l.grade_from AND l.grade_to
		GROUP BY l.level_id`, from.Format(time.DateOnly), to.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("schoolyear: counting who enters: %w", err)
	}
	out := map[string]int{}
	var level string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&level, &n}, func() error { out[level] = n; return nil }); err != nil {
		return nil, fmt.Errorf("schoolyear: counting who enters: %w", err)
	}
	return out, nil
}
