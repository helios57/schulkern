package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Classes and coaches (slice 1A.8; UJ-17.S17, S18, E8; REQ-CUST-GOV-025, REQ-CUST-COMM-005): every
// student has a coach, her own assignment or else the class teacher (student_enrollments.coach_user_id
// NULL). The office moves students to another coach; each move is an audit row, and the student
// with an own login, her guardians with custody or academic view (never an info-only one) and the
// old and the new coach are told in the same transaction, with the office's optional message
// (PROFILES §3, *A student's coach changed*).

// MaxMove is how many students one move takes.
const MaxMove = 100

// MaxMessage is the length of the optional message of a change, in characters.
const MaxMessage = 200

// ErrSameCoach: every student of a move has that coach already; nothing changes.
var ErrSameCoach = errors.New("people: the students have that coach already")

// ClassSummary is a class of the class list.
type ClassSummary struct {
	ID               string
	Name             string
	ClassTeacherName string
	Grades           []int32
	Students         int
	SiteID           string
	// Levels are the levels of the students' grades in grade order, each once; "" is no level (slice 1D.16).
	Levels []string
}

// CoachSummary is a teacher of the class list with her coachees.
type CoachSummary struct {
	UserID         string
	Name           string
	ClassTeacherOf []string
	Coachees       int
	// CanDeputize: a teacher whose account is not locked, who can be appointed a deputy (slice 2D.19).
	CanDeputize bool
	// MayCoach: she can be chosen as a coach (may_coach).
	MayCoach bool
}

// Coachee is a student with the coach in effect.
type Coachee struct {
	StudentID   string
	FirstName   string
	LastName    string
	Grade       int
	ClassName   string
	CoachUserID string
}

// CoachChange is a coach change of the audit trail, with the names as they are now.
type CoachChange struct {
	At          time.Time
	StudentName string
	Before      string
	After       string
	ActorName   string
}

// Coaching is the class list: the classes of today's school year, the coaches and the students,
// narrowed to one site when siteID is set (a class without a site is at the first site).
type Coaching struct {
	Classes  []ClassSummary
	Coaches  []CoachSummary
	Coachees []Coachee
}

const siteOfClass = `coalesce(c.site_id, ` + firstSite + `)`

// ReadCoaching returns the class list of today.
func ReadCoaching(ctx context.Context, db Querier, today time.Time, siteID string) (Coaching, error) {
	day := today.Format(time.DateOnly)
	var out Coaching
	rows, err := db.Query(ctx, `
		SELECT c.class_id::text, c.name, coalesce(t.first_name || ' ' || t.last_name, ''),
		       coalesce(array_agg(DISTINCT e.grade::int ORDER BY e.grade::int) FILTER (WHERE e.grade IS NOT NULL), '{}'),
		       count(e.student_id)::int, coalesce(`+siteOfClass+`::text, ''), '{}'::text[]
		FROM classes c JOIN released_years y USING (academic_year_id)
		LEFT JOIN users t ON t.user_id = c.class_teacher_user_id
		LEFT JOIN student_enrollments e ON e.class_id = c.class_id AND e.active_period @> $1::date
		WHERE y.period @> $1::date AND c.archived_at IS NULL AND ($2 = '' OR `+siteOfClass+`::text = $2)
		GROUP BY c.class_id, c.name, t.first_name, t.last_name
		ORDER BY c.name COLLATE "und-x-icu", c.class_id`, day, siteID)
	if err != nil {
		return out, fmt.Errorf("people: listing the classes: %w", err)
	}
	if out.Classes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ClassSummary]); err != nil {
		return out, fmt.Errorf("people: listing the classes: %w", err)
	}
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return out, fmt.Errorf("people: listing the classes: %w", err)
	}
	hand, err := settings.HandOfClasses(ctx, db, today)
	if err != nil {
		return out, fmt.Errorf("people: listing the classes: %w", err)
	}
	for i := range out.Classes {
		out.Classes[i].Levels = classLevels(levels, hand, out.Classes[i].ID, out.Classes[i].Grades)
	}
	rows, err = db.Query(ctx, `
		WITH coached AS (
			SELECT coalesce(e.coach_user_id, c.class_teacher_user_id) AS coach
			FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id
			WHERE e.active_period @> $1::date AND ($2 = '' OR `+siteOfClass+`::text = $2)
		)
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name,
		       coalesce((SELECT array_agg(c.name ORDER BY c.name COLLATE "und-x-icu")
		                 FROM classes c JOIN released_years y USING (academic_year_id)
		                 WHERE c.class_teacher_user_id = u.user_id AND c.archived_at IS NULL AND y.period @> $1::date), '{}'),
		       (SELECT count(*) FROM coached WHERE coach = u.user_id)::int, u.roles & $3 <> 0 AND u.status <> 'LOCKED', may_coach(u.user_id)
		FROM users u
		WHERE (u.roles & $3 <> 0 AND u.status <> 'LOCKED') OR u.user_id IN (SELECT coach FROM coached)
		ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", u.user_id`, day, siteID, int32(authz.RoleTeacher))
	if err != nil {
		return out, fmt.Errorf("people: listing the coaches: %w", err)
	}
	if out.Coaches, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CoachSummary]); err != nil {
		return out, fmt.Errorf("people: listing the coaches: %w", err)
	}
	rows, err = db.Query(ctx, `
		SELECT s.student_id::text, s.first_name, s.last_name, e.grade::int, c.name,
		       coalesce(coalesce(e.coach_user_id, c.class_teacher_user_id)::text, '')
		FROM students s
		JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $1::date
		JOIN classes c ON c.class_id = e.class_id
		WHERE $2 = '' OR `+siteOfClass+`::text = $2
		ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", s.student_id`, day, siteID)
	if err != nil {
		return out, fmt.Errorf("people: listing the coachees: %w", err)
	}
	if out.Coachees, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Coachee]); err != nil {
		return out, fmt.Errorf("people: listing the coachees: %w", err)
	}
	return out, nil
}

// RecentCoachChanges returns the newest limit coach changes of the audit trail, newest first.
func RecentCoachChanges(ctx context.Context, db Querier, limit int) ([]CoachChange, error) {
	rows, err := db.Query(ctx, `
		SELECT a.at, coalesce(st.first_name || ' ' || st.last_name, ''), coalesce(a.before_value, ''), coalesce(a.after_value, ''),
		       coalesce(actor.first_name || ' ' || actor.last_name, '')
		FROM admin_audit_log a
		LEFT JOIN students st ON st.student_id = a.subject_id
		LEFT JOIN users actor ON actor.user_id = a.actor_user_id
		WHERE a.action = $1
		ORDER BY a.at DESC, a.entry_id DESC
		LIMIT $2`, string(audit.CoachChanged), limit)
	if err != nil {
		return nil, fmt.Errorf("people: listing coach changes: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[CoachChange])
	if err != nil {
		return nil, fmt.Errorf("people: listing coach changes: %w", err)
	}
	return out, nil
}

// Move is the outcome of MoveCoachees.
type Move struct {
	// Moved are the students that got the new coach.
	Moved []string
	// Guardians are the accounts of the moved students' current guardians (their start pages
	// show the coach), Coaches the old and the new coach.
	Guardians []string
	Coaches   []string
	// From is the old coach of each moved student ("" for none), To the new one of each. Left are the coaches of an open change that this one closed.
	From, To map[string]string
	Left     map[string][]string
	// Open: the change can still be undone, or an earlier one waits to be told; the students leave nobody for good yet.
	Open bool
}

type moving struct {
	studentID, name, userID, ownCoach, classTeacher, coachID, coachName string
}

// MoveCoachees gives the students the coach target, audited per student, and writes the notices
// of every person concerned into batch. message is the office's optional message (trimmed, at most
// MaxMessage characters). ErrInvalid for no student, an unknown coach or a long message,
// ErrNotFound for a student not enrolled today, ErrSameCoach when nothing would change.
func MoveCoachees(ctx context.Context, db TxDB, now, today time.Time, actor Actor, studentIDs []string, target, message string,
	batch *notify.Batch) (Move, error) {
	left := map[string][]string{}
	move, err := moveCoachees(ctx, db, now, today, actor, studentIDs, target, message, func(m moving, name, text string) error {
		// Whoever was not told yet of a change a moment ago (MoveCoach) hears of both as one.
		before := coachRef{m.coachID, m.coachName}
		if open, err := takeMove(ctx, db, m.studentID); err != nil {
			return err
		} else if open != nil {
			before, left[m.studentID] = open.before, open.coaches
		}
		return tellCoach(ctx, db, today, batch, m.studentID, m.userID, before, coachRef{target, name}, text)
	})
	move.Left = left
	return move, err
}

// moveCoachees gives the students the coach; tell is called for each of them after the change.
func moveCoachees(ctx context.Context, db TxDB, now, today time.Time, actor Actor, studentIDs []string, target, message string,
	tell func(m moving, targetName, message string) error) (Move, error) {
	ids := slices.Clone(studentIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 || len(ids) > MaxMove || !all(ids, isUUID) {
		return Move{}, invalid("students")
	}
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > MaxMessage || strings.ContainsAny(message, "\r\n") {
		return Move{}, invalid("message")
	}
	day := today.Format(time.DateOnly)
	if err := LockStudents(ctx, db, ids); err != nil {
		return Move{}, err
	}
	// Then lock the enrolments, in one order, and read the coaches in a second statement: under
	// READ COMMITTED a move that waited for another one re-checks only the locked rows, so a join in
	// the locking statement would come back with the coach as it was before the other move.
	rows, err := db.Query(ctx, `
		SELECT student_id::text FROM student_enrollments
		WHERE student_id = ANY($1::uuid[]) AND active_period @> $2::date
		ORDER BY student_id
		FOR UPDATE`, ids, day)
	if err != nil {
		return Move{}, fmt.Errorf("people: locking the coachees: %w", err)
	}
	locked, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return Move{}, fmt.Errorf("people: locking the coachees: %w", err)
	}
	// The target's account after the students (the lock order).
	targetName, err := heldCoach(ctx, db, target, "coach")
	if err != nil {
		return Move{}, err
	}
	if len(locked) != len(ids) {
		return Move{}, ErrNotFound
	}
	rows, err = db.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce(s.user_id::text, ''),
		       coalesce(e.coach_user_id::text, ''), coalesce(c.class_teacher_user_id::text, ''),
		       coalesce(co.user_id::text, ''), coalesce(co.first_name || ' ' || co.last_name, '')
		FROM students s
		JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date
		JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN users co ON co.user_id = coalesce(e.coach_user_id, c.class_teacher_user_id)
		WHERE s.student_id = ANY($1::uuid[])
		ORDER BY s.student_id`, ids, day)
	if err != nil {
		return Move{}, fmt.Errorf("people: reading the coachees: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (moving, error) {
		var m moving
		err := r.Scan(&m.studentID, &m.name, &m.userID, &m.ownCoach, &m.classTeacher, &m.coachID, &m.coachName)
		return m, err
	})
	if err != nil {
		return Move{}, fmt.Errorf("people: reading the coachees: %w", err)
	}
	if len(found) != len(ids) {
		return Move{}, ErrNotFound
	}
	// The deputies of every coach concerned at once, before anything of them is read.
	coaches := []string{target}
	for _, m := range found {
		coaches = append(coaches, m.coachID)
	}
	if err := holdDeputies(ctx, db, coaches, ids...); err != nil {
		return Move{}, err
	}
	out := Move{From: map[string]string{}, To: map[string]string{}}
	for _, m := range found {
		if m.coachID == target {
			continue
		}
		// The class teacher needs no own assignment.
		var own any = target
		if target == m.classTeacher {
			own = nil
		}
		if _, err := db.Exec(ctx, `
			UPDATE student_enrollments SET coach_user_id = $3::uuid WHERE student_id = $1::uuid AND active_period @> $2::date`,
			m.studentID, day, own); err != nil {
			return Move{}, fmt.Errorf("people: changing the coach: %w", err)
		}
		if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.CoachChanged,
			SubjectKind: audit.KindStudent, SubjectID: m.studentID, Field: "coach", Before: m.coachName, After: targetName}); err != nil {
			return Move{}, err
		}
		_, guardians, err := familyOf(ctx, db, today, m.studentID)
		if err != nil {
			return Move{}, err
		}
		if err := tell(m, targetName, message); err != nil {
			return Move{}, err
		}
		out.Moved = append(out.Moved, m.studentID)
		out.From[m.studentID], out.To[m.studentID] = m.coachID, target
		out.Guardians = append(out.Guardians, guardians...)
		if m.coachID != "" && !slices.Contains(out.Coaches, m.coachID) {
			out.Coaches = append(out.Coaches, m.coachID)
		}
	}
	if len(out.Moved) == 0 {
		return Move{}, ErrSameCoach
	}
	out.Coaches = append(out.Coaches, target)
	return out, nil
}

// familyOf returns the accounts of a student's guardians of today who are told about her (custody or
// academic view, never info-only; PROFILES §3, *Family*), and the accounts of all her guardians.
func familyOf(ctx context.Context, db Querier, today time.Time, studentID string) ([]string, []string, error) {
	rows, err := db.Query(ctx, `
		SELECT g.user_id::text, guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view) AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date
		ORDER BY g.user_id`, studentID, today.Format(time.DateOnly))
	if err != nil {
		return nil, nil, fmt.Errorf("people: reading the family: %w", err)
	}
	var told, everyone []string
	var id string
	var tell bool
	_, err = pgx.ForEachRow(rows, []any{&id, &tell}, func() error {
		everyone = append(everyone, id)
		if tell {
			told = append(told, id)
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("people: reading the family: %w", err)
	}
	return told, everyone, nil
}

func all[T any](xs []T, ok func(T) bool) bool {
	for _, x := range xs {
		if !ok(x) {
			return false
		}
	}
	return true
}

// classLevels are the levels of a class: those of its students' grades, and those some of them hold by hand
// (slice 2D.15), so a class whose child moved to another level shows both.
func classLevels(levels []settings.Level, hand map[string]settings.ClassHand, classID string, grades []int32) []string {
	if h, ok := hand[classID]; ok {
		return settings.LevelNamesWith(levels, h.Grades, h.Levels)
	}
	return settings.LevelNames(levels, grades)
}
