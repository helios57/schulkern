package schoolyear

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// What the office sets by hand in a school year in preparation (slice 11A.2b; REQ-CUST-ACAD-080, REQ-CUST-ACAD-081, REQ-CUST-ADM-008;
// docs/architecture/SCHOOL-YEAR.md §3; UJ-07.S6, S20 to S22, E27). Nothing here is a fact, and nobody is told. Every change locks the year
// against its release (hold), carries the version of what it was opened with, and writes one audit row per child, group or class.

var (
	// ErrReleased: the year is released; what changes now is a change of an enrolment.
	ErrReleased = errors.New("schoolyear: the year is released")
	// ErrStale: somebody else saved since the page was opened; nothing is written.
	ErrStale = errors.New("schoolyear: stale")
)

// UsedError: the class cannot be removed while Children of the year are in it.
type UsedError struct{ Children int }

func (e UsedError) Error() string {
	return fmt.Sprintf("schoolyear: %d children are in the class", e.Children)
}

// ErrNotEmpty: the year cannot be removed while it has epochs, something else of a feature, or children who enter with it.
var ErrNotEmpty = errors.New("schoolyear: the year is not empty")

// Choice is what stands by hand for a child; a nil field follows the proposal.
type Choice struct {
	// Goes: she is not in the new year; false: she stays although she would finish.
	Goes  *bool
	Grade *int
	// ClassID "" leaves the class open. CoachID "" is no coach of her own: the class teacher.
	ClassID, LevelID, CoachID *string
}

func (c Choice) empty() bool {
	return c.Goes == nil && c.Grade == nil && c.ClassID == nil && c.LevelID == nil && c.CoachID == nil
}

// Save is the choice for one child, all of it, with the version it was opened with (0: nothing stood by hand).
type Save struct {
	StudentID string
	Version   int64
	Choice
	// KeepsOpen: whoever saves was not shown what the current year has changed since the choice was made, so that stays open (Changed).
	KeepsOpen bool
}

// Saved is the version of a child's choice after a save, 0 when nothing stands by hand any more.
type Saved struct {
	StudentID string
	Version   int64
}

// Hold locks a year in preparation against its release for the rest of the transaction and returns it.
func Hold(ctx context.Context, tx pgx.Tx, yearID string) (y Year, err error) {
	if err := hold(ctx, tx, yearID); err != nil {
		return Year{}, err
	}
	y, _, err = InPreparation(ctx, tx) // at most one is
	return y, err
}

func hold(ctx context.Context, tx pgx.Tx, yearID string) error {
	if !isUUID(yearID) {
		return ErrNotFound
	}
	var one int
	var released bool
	err := tx.QueryRow(ctx, `SELECT 1 FROM academic_years WHERE academic_year_id = $1::uuid FOR SHARE`, yearID).Scan(&one)
	if err == nil {
		// Asked once the lock is held: a release that was under way is seen.
		err = tx.QueryRow(ctx, `SELECT year_released($1::uuid)`, yearID).Scan(&released)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return fmt.Errorf("schoolyear: holding a year: %w", err)
	case released:
		return ErrReleased
	}
	return nil
}

// SaveStudents saves the choices for one or many children in the caller's transaction: all of them or none. The same choice again confirms it: the
// change of the current year that it did not know is seen.
func SaveStudents(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, yearID string, saves []Save) ([]Saved, error) {
	if err := hold(ctx, tx, yearID); err != nil {
		return nil, err
	}
	saves = slices.Clone(saves)
	slices.SortFunc(saves, func(a, b Save) int { return cmp.Compare(a.StudentID, b.StudentID) })
	ids := make([]string, len(saves))
	for i, s := range saves {
		if !isUUID(s.StudentID) {
			return nil, ErrNotFound
		}
		if i > 0 && ids[i-1] == s.StudentID {
			return nil, ErrInvalid{"student_id"}
		}
		ids[i] = s.StudentID
	}
	names, err := checkChoices(ctx, tx, yearID, saves)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT y.student_id::text, y.version, y.seen, h.seen, h.goes, h.grade::integer, CASE WHEN h.class_set THEN coalesce(h.class_id::text, '') END, h.level_id::text,
		       CASE WHEN h.coach_set THEN coalesce(h.coach_user_id::text, '') END, coalesce(c.name, ''), coalesce(l.name, ''), coalesce(u.first_name || ' ' || u.last_name, ''), y.changed
		FROM year_enrolments($1::uuid, $3::date) y
		LEFT JOIN year_student_choices h ON h.academic_year_id = $1::uuid AND h.student_id = y.student_id
		LEFT JOIN classes c ON c.class_id = h.class_id LEFT JOIN school_levels l ON l.level_id = h.level_id LEFT JOIN users u ON u.user_id = h.coach_user_id
		WHERE y.student_id = ANY($2::uuid[]) ORDER BY y.student_id`, yearID, ids, now.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading the choices: %w", err)
	}
	type held struct {
		id      string
		version int64
		seen    []byte
		had     []byte
		Choice
		class, level, coach string
		changed             bool
	}
	before, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (h held, err error) {
		err = r.Scan(&h.id, &h.version, &h.seen, &h.had, &h.Goes, &h.Grade, &h.ClassID, &h.LevelID, &h.CoachID, &h.class, &h.level, &h.coach, &h.changed)
		return h, err
	})
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading the choices: %w", err)
	}
	if len(before) != len(saves) {
		return nil, ErrNotFound
	}
	out := make([]Saved, 0, len(saves))
	for i, s := range saves {
		was := before[i]
		if s.Version != was.version {
			return nil, ErrStale
		}
		if equal(s.Choice, was.Choice) && (!was.changed || s.KeepsOpen) {
			out = append(out, Saved{StudentID: s.StudentID, Version: was.version})
			continue
		}
		seen := was.seen
		if was.changed && s.KeepsOpen {
			seen = was.had
		}
		version, err := write(ctx, tx, now, actor, yearID, s, seen)
		if err != nil {
			return nil, err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.YearStudentSet, SubjectKind: audit.KindStudent,
			SubjectID: s.StudentID, RelatedID: yearID, Field: "year_choice",
			Before: choiceText(was.Choice, was.class, was.level, was.coach), After: choiceText(s.Choice, names[value(s.ClassID)], names[value(s.LevelID)], names[value(s.CoachID)])}); err != nil {
			return nil, err
		}
		out = append(out, Saved{StudentID: s.StudentID, Version: version})
	}
	return out, nil
}

// write stores one choice; ErrStale when another transaction was faster.
func write(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, yearID string, s Save, seen []byte) (int64, error) {
	if s.empty() {
		tag, err := tx.Exec(ctx, `DELETE FROM year_student_choices WHERE academic_year_id = $1::uuid AND student_id = $2::uuid AND row_version = $3`, yearID, s.StudentID, s.Version)
		if err != nil {
			return 0, fmt.Errorf("schoolyear: resetting a child: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return 0, ErrStale
		}
		return 0, nil
	}
	var version int64
	err := tx.QueryRow(ctx, `
		INSERT INTO year_student_choices AS h (academic_year_id, student_id, goes, grade, class_set, class_id, level_id, coach_set, coach_user_id, seen, set_by, set_at)
		SELECT $1::uuid, $2::uuid, $3, $4, $5::text IS NOT NULL, nullif($5, '')::uuid, $6::uuid, $7::text IS NOT NULL, nullif($7, '')::uuid, $8, nullif($9, '')::uuid, $10
		ON CONFLICT (academic_year_id, student_id) DO UPDATE SET goes = EXCLUDED.goes, grade = EXCLUDED.grade, class_set = EXCLUDED.class_set, class_id = EXCLUDED.class_id,
		       level_id = EXCLUDED.level_id, coach_set = EXCLUDED.coach_set, coach_user_id = EXCLUDED.coach_user_id, seen = EXCLUDED.seen, set_by = EXCLUDED.set_by,
		       set_at = EXCLUDED.set_at, row_version = nextval('year_choice_version')
		WHERE h.row_version = $11
		RETURNING row_version`, yearID, s.StudentID, s.Goes, s.Grade, s.ClassID, s.LevelID, s.CoachID, seen, actor.UserID, now, s.Version).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrStale
	}
	if err != nil {
		return 0, fmt.Errorf("schoolyear: saving a child: %w", err)
	}
	return version, nil
}

// checkChoices refuses a grade that no school has, a class of another year or one that is gone, a level that is none, and whoever cannot be
// chosen as a coach (may_coach). It returns the names by ID.
func checkChoices(ctx context.Context, tx pgx.Tx, yearID string, saves []Save) (map[string]string, error) {
	want := map[string]string{}
	for _, s := range saves {
		if s.Grade != nil && (*s.Grade < 0 || *s.Grade > 12) {
			return nil, ErrInvalid{"grade"}
		}
		for field, id := range map[string]*string{"class_id": s.ClassID, "level_id": s.LevelID, "coach_user_id": s.CoachID} {
			if id == nil || *id == "" && field != "level_id" {
				continue
			}
			if !isUUID(*id) {
				return nil, ErrInvalid{field}
			}
			want[*id] = field
		}
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	rows, err := tx.Query(ctx, `
		SELECT class_id::text, 'class_id', name FROM classes WHERE class_id = ANY($1::uuid[]) AND academic_year_id = $2::uuid AND archived_at IS NULL
		UNION ALL SELECT level_id::text, 'level_id', name FROM school_levels WHERE level_id = ANY($1::uuid[])
		UNION ALL SELECT user_id::text, 'coach_user_id', first_name || ' ' || last_name FROM users WHERE user_id = ANY($1::uuid[]) AND may_coach(user_id)`, ids, yearID)
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading class, level and coach: %w", err)
	}
	names := map[string]string{}
	var id, field, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &field, &name}, func() error {
		if want[id] == field {
			names[id] = name
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("schoolyear: reading class, level and coach: %w", err)
	}
	for _, id := range ids {
		if _, ok := names[id]; !ok {
			return nil, ErrInvalid{want[id]}
		}
	}
	return names, nil
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func alike[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func equal(a, b Choice) bool {
	return alike(a.Goes, b.Goes) && alike(a.Grade, b.Grade) && alike(a.ClassID, b.ClassID) && alike(a.LevelID, b.LevelID) && alike(a.CoachID, b.CoachID)
}

// choiceText is a choice in the audit trail: what stands by hand as "field:value", joined by "|"; "" when nothing does. The page of the trail
// translates it (core/people/audit-text.ts).
func choiceText(c Choice, class, level, coach string) string {
	var parts []string
	add := func(field, v string) { parts = append(parts, field+":"+strings.ReplaceAll(v, "|", "/")) }
	if c.Goes != nil {
		add("goes", strconv.FormatBool(*c.Goes))
	}
	if c.Grade != nil {
		add("grade", strconv.Itoa(*c.Grade))
	}
	if c.ClassID != nil {
		add("class", class)
	}
	if c.LevelID != nil {
		add("level", level)
	}
	if c.CoachID != nil {
		add("coach", coach)
	}
	return strings.Join(parts, "|")
}

// Move sends the children of a class who reach a grade to a class of the new year; ToClassID "" leaves them open, child by child. The same class
// again confirms it: what the rule says now is seen. Version is 0 for a group that has no answer yet.
type Move struct {
	FromClassID, ToClassID string
	Grade                  int
	Version                int64
}

// SetMove saves where a group goes and returns its version.
func SetMove(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, yearID string, m Move) (int64, error) {
	if err := hold(ctx, tx, yearID); err != nil {
		return 0, err
	}
	if !isUUID(m.FromClassID) || m.ToClassID != "" && !isUUID(m.ToClassID) {
		return 0, ErrInvalid{"class_id"}
	}
	var from, to, before string
	var known, target bool
	var version int64
	if err := tx.QueryRow(ctx, `
		SELECT coalesce((SELECT c.name FROM classes c JOIN academic_years y USING (academic_year_id) WHERE c.class_id = $2::uuid AND y.period @> year_base_day($1::uuid)), ''),
		       EXISTS (SELECT 1 FROM student_enrollments e WHERE e.class_id = $2::uuid AND e.active_period @> year_base_day($1::uuid)),
		       $3 = '' OR EXISTS (SELECT 1 FROM classes WHERE class_id = nullif($3, '')::uuid AND academic_year_id = $1::uuid AND archived_at IS NULL),
		       coalesce((SELECT name FROM classes WHERE class_id = nullif($3, '')::uuid), ''),
		       coalesce((SELECT c.name FROM classes c WHERE c.class_id = coalesce((SELECT v.to_class_id FROM year_class_moves v WHERE v.academic_year_id = $1::uuid AND v.from_class_id = $2::uuid AND v.new_grade = $4),
		                                                                         CASE WHEN m.from_class_id IS NULL THEN proposed_class($1::uuid, $2::uuid, $4) END)), ''),
		       coalesce(m.row_version, 0)
		FROM (SELECT 1) one LEFT JOIN year_class_moves m ON m.academic_year_id = $1::uuid AND m.from_class_id = $2::uuid AND m.new_grade = $4`,
		yearID, m.FromClassID, m.ToClassID, m.Grade).Scan(&from, &known, &target, &to, &before, &version); err != nil {
		return 0, fmt.Errorf("schoolyear: reading a group: %w", err)
	}
	switch {
	case from == "" || !known || m.Grade < 0 || m.Grade > 12:
		return 0, ErrNotFound
	case !target:
		return 0, ErrInvalid{"class_id"}
	case version != m.Version:
		return 0, ErrStale
	}
	err := tx.QueryRow(ctx, `
		INSERT INTO year_class_moves AS m (academic_year_id, from_class_id, new_grade, to_class_id, proposed_class_id, set_by, set_at, row_version)
		VALUES ($1::uuid, $2::uuid, $3::integer, nullif($4, '')::uuid, proposed_class($1::uuid, $2::uuid, $3::integer), nullif($5, '')::uuid, $6, nextval('year_choice_version'))
		ON CONFLICT (academic_year_id, from_class_id, new_grade) DO UPDATE SET to_class_id = EXCLUDED.to_class_id, proposed_class_id = EXCLUDED.proposed_class_id,
		       set_by = EXCLUDED.set_by, set_at = EXCLUDED.set_at, row_version = EXCLUDED.row_version
		WHERE m.row_version = $7
		RETURNING row_version`, yearID, m.FromClassID, m.Grade, m.ToClassID, actor.UserID, now, m.Version).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrStale
	}
	if err != nil {
		return 0, fmt.Errorf("schoolyear: saving a group: %w", err)
	}
	group := from + "|" + strconv.Itoa(m.Grade) + "|"
	return version, audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.YearGroupMoved, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, RelatedID: yearID, Field: "year_group", Before: group + before, After: group + to})
}

// ClassFields is what the office enters for a class of the new year.
type ClassFields struct {
	Name, SiteID, TeacherID string
	// Places is how many children it should have at most, 0 for no limit.
	Places int
}

// ClassNameMax is the longest name of a class (people.ClassNameMax).
const ClassNameMax = 40

// SaveClass adds a class to the new year (id "") or changes one; opened is what the form was opened with. The class of the current year stays as it
// is, and nobody is told, also not the class teacher.
func SaveClass(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, yearID, id string, f ClassFields, opened *ClassFields) (string, error) {
	if err := hold(ctx, tx, yearID); err != nil {
		return "", err
	}
	f.Name = strings.TrimSpace(f.Name)
	switch {
	case f.Name == "":
		return "", ErrInvalid{"class_name_empty"}
	case utf8.RuneCountInString(f.Name) > ClassNameMax:
		return "", ErrInvalid{"class_name_long"}
	case f.Places < 0 || f.Places > 1000:
		return "", ErrInvalid{"places"}
	case f.SiteID != "" && !isUUID(f.SiteID):
		return "", ErrInvalid{"site_id"}
	case f.TeacherID != "" && !isUUID(f.TeacherID):
		return "", ErrInvalid{"class_teacher"}
	case id != "" && !isUUID(id):
		return "", ErrNotFound
	}
	var site, teacher bool
	if err := tx.QueryRow(ctx, `
		SELECT $1 = '' OR EXISTS (SELECT 1 FROM sites WHERE site_id = nullif($1, '')::uuid),
		       $2 = '' OR EXISTS (SELECT 1 FROM users WHERE user_id = nullif($2, '')::uuid AND roles & $3 <> 0 AND status <> 'LOCKED')`,
		f.SiteID, f.TeacherID, int32(authz.RoleTeacher)).Scan(&site, &teacher); err != nil {
		return "", fmt.Errorf("schoolyear: reading site and class teacher: %w", err)
	}
	if !site {
		return "", ErrInvalid{"site_id"}
	}
	before := ""
	if id != "" {
		was, text, err := class(ctx, tx, yearID, id, true)
		if err != nil {
			return "", err
		}
		if opened != nil && *opened != was {
			return "", ErrStale
		}
		// A class teacher who left meanwhile stays until somebody chooses another one: the open points say so.
		teacher = teacher || f.TeacherID == was.TeacherID
		before = text
	}
	if !teacher {
		return "", ErrInvalid{"class_teacher"}
	}
	var err error
	if id == "" {
		err = tx.QueryRow(ctx, `
			INSERT INTO classes (academic_year_id, name, site_id, class_teacher_user_id, places, from_import)
			VALUES ($1::uuid, $2, nullif($3, '')::uuid, nullif($4, '')::uuid, nullif($5, 0), false) RETURNING class_id::text`, yearID, f.Name, f.SiteID, f.TeacherID, f.Places).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE classes SET name = $2, site_id = coalesce(nullif($3, '')::uuid, site_id), class_teacher_user_id = nullif($4, '')::uuid, places = nullif($5, 0) WHERE class_id = $1::uuid`,
			id, f.Name, f.SiteID, f.TeacherID, f.Places)
	}
	if pg := (*pgconn.PgError)(nil); errors.As(err, &pg) && pg.Code == "23505" {
		return "", ErrInvalid{"class_name_taken"}
	}
	if err != nil {
		return "", fmt.Errorf("schoolyear: saving a class: %w", err)
	}
	_, after, err := class(ctx, tx, yearID, id, false)
	if err != nil || after == before {
		return id, err
	}
	return id, audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.YearClassSet, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, RelatedID: yearID, Field: "year_class", Before: before, After: after})
}

// class reads a class of the year, and its text in the audit trail "name|site|class teacher|places".
func class(ctx context.Context, tx pgx.Tx, yearID, id string, lock bool) (f ClassFields, text string, err error) {
	sql := `SELECT c.name, coalesce(c.site_id::text, ''), coalesce(c.class_teacher_user_id::text, ''), coalesce(c.places, 0)::integer,
		       concat_ws('|', replace(c.name, '|', '/'), coalesce(replace(s.name, '|', '/'), ''), coalesce(replace(u.first_name || ' ' || u.last_name, '|', '/'), ''), coalesce(c.places::text, ''))
		FROM classes c LEFT JOIN sites s ON s.site_id = c.site_id LEFT JOIN users u ON u.user_id = c.class_teacher_user_id
		WHERE c.class_id = $1::uuid AND c.academic_year_id = $2::uuid AND c.archived_at IS NULL`
	if lock {
		sql += ` FOR UPDATE OF c`
	}
	err = tx.QueryRow(ctx, sql, id, yearID).Scan(&f.Name, &f.SiteID, &f.TeacherID, &f.Places, &text)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClassFields{}, "", ErrNotFound
	}
	if err != nil {
		return ClassFields{}, "", fmt.Errorf("schoolyear: reading a class: %w", err)
	}
	return f, text, nil
}

// RemoveClass takes a class out of the new year, once nobody is in it (UsedError). The class of the current year stays.
func RemoveClass(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, yearID, id string) error {
	if err := holdAlone(ctx, tx, yearID); err != nil {
		return err
	}
	if !isUUID(id) {
		return ErrNotFound
	}
	_, text, err := class(ctx, tx, yearID, id, true)
	if err != nil {
		return err
	}
	var children int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM year_enrolments($1::uuid, $3::date) WHERE class_id = $2::uuid`, yearID, id, now.Format(time.DateOnly)).Scan(&children); err != nil {
		return fmt.Errorf("schoolyear: counting the children of a class: %w", err)
	}
	if children > 0 {
		return UsedError{Children: children}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM classes WHERE class_id = $1::uuid`, id); err != nil {
		return fmt.Errorf("schoolyear: removing a class: %w", err)
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.YearClassSet, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, RelatedID: yearID, Field: "year_class", Before: text})
}

// holdAlone is hold for a change that no other one may cross: whoever saves a child or a group waits.
func holdAlone(ctx context.Context, tx pgx.Tx, yearID string) error {
	if !isUUID(yearID) {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM academic_years WHERE academic_year_id = $1::uuid FOR UPDATE`, yearID); err != nil {
		return fmt.Errorf("schoolyear: holding a year: %w", err)
	}
	return hold(ctx, tx, yearID)
}

// Prepared counts what stands by hand in a year in preparation, and what a reset keeps.
type Prepared struct {
	// Choices of children, Moves of groups, Classes added, changed or removed: gone after a reset.
	Choices, Moves, Classes int
	// Entries (children who enter) and Holidays stay, like what features plan in the year (epochs). With the year itself the holidays go.
	Entries, Holidays int
	// Parts are what the team has already of the year (year_parts): they go with the year too.
	Parts int
	// State is another one as soon as something of it changed, also when the numbers are the same.
	State string
}

// Seen is what somebody read before she confirmed a reset or a removal: State of Prepared. Without are the children it was read without, because a
// pickup restriction names her (people.KeptBack).
type Seen struct {
	State   string
	Without []string
}

// Count reads what a reset would take back and keep, without the children given.
func Count(ctx context.Context, db Querier, yearID string, without ...string) (p Prepared, err error) {
	err = db.QueryRow(ctx, `
		WITH now AS (SELECT * FROM classes WHERE academic_year_id = $1::uuid),
		     copied AS (SELECT c.* FROM classes c JOIN academic_years b USING (academic_year_id) WHERE c.archived_at IS NULL AND b.period @> year_base_day($1::uuid)),
		     choices AS (SELECT * FROM year_student_choices WHERE academic_year_id = $1::uuid AND student_id <> ALL($2::uuid[])),
		     moves AS (SELECT * FROM year_class_moves WHERE academic_year_id = $1::uuid AND set_at IS NOT NULL),
		     entries AS (SELECT student_id FROM year_enrolments($1::uuid, year_base_day($1::uuid)) WHERE from_class_id IS NULL AND student_id <> ALL($2::uuid[])),
		     holidays AS (SELECT * FROM school_holidays WHERE academic_year_id = $1::uuid),
		     parts AS (SELECT part FROM year_parts WHERE academic_year_id = $1::uuid),
		     changed AS (
		        SELECT n.class_id FROM now n WHERE NOT EXISTS (SELECT 1 FROM copied c WHERE c.class_id = n.copied_from AND c.name = n.name AND c.site_id IS NOT DISTINCT FROM n.site_id
		                 AND c.places IS NOT DISTINCT FROM n.places AND n.class_teacher_user_id IS NOT DISTINCT FROM CASE WHEN staff_goes_before(c.class_teacher_user_id, (SELECT lower(period) FROM academic_years WHERE academic_year_id = $1::uuid)) THEN NULL ELSE c.class_teacher_user_id END)
		        UNION ALL SELECT c.class_id FROM copied c WHERE NOT EXISTS (SELECT 1 FROM now n WHERE n.copied_from = c.class_id))
		SELECT (SELECT count(*) FROM choices)::int, (SELECT count(*) FROM moves)::int, (SELECT count(*) FROM changed)::int, (SELECT count(*) FROM entries)::int, (SELECT count(*) FROM holidays)::int, (SELECT count(*) FROM parts)::int,
		       encode(sha256(convert_to(concat_ws('#',
		           (SELECT string_agg(concat_ws('|', student_id, row_version), ',' ORDER BY student_id) FROM choices),
		           (SELECT string_agg(concat_ws('|', from_class_id, new_grade, row_version), ',' ORDER BY from_class_id, new_grade) FROM moves),
		           (SELECT string_agg(concat_ws('|', class_id, name, coalesce(site_id::text, '-'), coalesce(class_teacher_user_id::text, '-'), coalesce(places, 0)), ',' ORDER BY class_id) FROM now),
		           (SELECT string_agg(class_id::text, ',' ORDER BY class_id) FROM changed),
		           (SELECT string_agg(student_id::text, ',' ORDER BY student_id) FROM entries),
		           (SELECT string_agg(concat_ws('|', holiday_id, name, first_day, last_day), ',' ORDER BY holiday_id) FROM holidays),
		           (SELECT string_agg(part, ',' ORDER BY part) FROM parts)), 'UTF8')), 'hex')`,
		yearID, append([]string{}, without...)).Scan(&p.Choices, &p.Moves, &p.Classes, &p.Entries, &p.Holidays, &p.Parts, &p.State)
	if err != nil {
		return Prepared{}, fmt.Errorf("schoolyear: counting the preparation: %w", err)
	}
	return p, nil
}

// Reset takes back everything that stands by hand: the choices, where the groups go, and the classes, which are again those of the current year.
// Children who enter, holidays and epochs stay. ErrStale when something changed since she read what goes.
func Reset(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, yearID string, seen Seen) (Prepared, error) {
	if err := holdAlone(ctx, tx, yearID); err != nil {
		return Prepared{}, err
	}
	p, err := Count(ctx, tx, yearID, seen.Without...)
	if err != nil {
		return Prepared{}, err
	}
	if p.State != seen.State {
		return Prepared{}, ErrStale
	}
	for _, sql := range []string{
		`DELETE FROM year_student_choices WHERE academic_year_id = $1::uuid`,
		`DELETE FROM year_class_moves WHERE academic_year_id = $1::uuid`,
		// A class that is a copy keeps its ID, so a child who enters keeps her class.
		`DELETE FROM classes c WHERE c.academic_year_id = $1::uuid AND NOT EXISTS (
			SELECT 1 FROM classes f JOIN academic_years b USING (academic_year_id) WHERE f.class_id = c.copied_from AND f.archived_at IS NULL AND b.period @> year_base_day($1::uuid))`,
		// Names may change places among each other, so each gets a name of its own first.
		`UPDATE classes SET name = class_id::text WHERE academic_year_id = $1::uuid`,
		`UPDATE classes c SET name = f.name, site_id = f.site_id, places = f.places, archived_at = NULL,
			class_teacher_user_id = CASE WHEN staff_goes_before(f.class_teacher_user_id, lower(y.period)) THEN NULL ELSE f.class_teacher_user_id END
			FROM classes f, academic_years y WHERE c.academic_year_id = $1::uuid AND f.class_id = c.copied_from AND y.academic_year_id = $1::uuid`,
		`SELECT prepare_year($1::uuid)`,
	} {
		if _, err := tx.Exec(ctx, sql, yearID); err != nil {
			return Prepared{}, fmt.Errorf("schoolyear: resetting the preparation: %w", err)
		}
	}
	return p, audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.YearReset, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, RelatedID: yearID, Field: "year_reset", Before: fmt.Sprintf("%d|%d|%d", p.Choices, p.Moves, p.Classes)})
}

// Awaits reports whether a child enters with a school year in preparation, which keeps the year from being removed. It is asked over all children, also for a
// reader who may not know of one of them: she learns that the year stays, never that it is because of a child.
func Awaits(ctx context.Context, db Querier, yearID string) (yes bool, err error) {
	if err = db.QueryRow(ctx, `SELECT year_awaits_somebody($1::uuid)`, yearID).Scan(&yes); err != nil {
		err = fmt.Errorf("schoolyear: asking who enters: %w", err)
	}
	return yes, err
}

// Keeps reports whether a feature keeps something in a school year that must not go with it (the epochs).
type Keeps func(ctx context.Context, db Querier, yearID string) (bool, error)

// Leaving is what has to happen while a school year that is being removed is still there: whoever read something of it is told.
type Leaving func(ctx context.Context, tx pgx.Tx, now time.Time, actorID, yearID string) error

// Remove takes back the creation of a school year in preparation with its classes and holidays. ErrNotEmpty: a child enters with it, or a feature has
// planned something in it; ErrStale as for Reset. leaving runs before the year goes; nil for nothing.
func Remove(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, yearID string, seen Seen, leaving Leaving, keeps ...Keeps) error {
	// The parts change under this lock (yearparts), and it comes before the year, as there: a part taken back at the same moment is told once.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM school_settings FOR UPDATE`); err != nil {
		return fmt.Errorf("schoolyear: holding the settings: %w", err)
	}
	if err := holdAlone(ctx, tx, yearID); err != nil {
		return err
	}
	if awaits, err := Awaits(ctx, tx, yearID); err != nil {
		return err
	} else if awaits {
		return ErrNotEmpty
	}
	for _, k := range keeps {
		if kept, err := k(ctx, tx, yearID); err != nil {
			return err
		} else if kept {
			return ErrNotEmpty
		}
	}
	p, err := Count(ctx, tx, yearID, seen.Without...)
	if err != nil {
		return err
	}
	if p.State != seen.State {
		return ErrStale
	}
	if leaving != nil {
		if err := leaving(ctx, tx, now, actor.UserID, yearID); err != nil {
			return err
		}
	}
	var name string
	// Something that refers to the year or a class without going with it (a level by hand, a chore) keeps it too.
	err = tx.QueryRow(ctx, `WITH c AS (DELETE FROM classes WHERE academic_year_id = $1::uuid) SELECT name FROM academic_years WHERE academic_year_id = $1::uuid`, yearID).Scan(&name)
	if err == nil {
		_, err = tx.Exec(ctx, `DELETE FROM academic_years WHERE academic_year_id = $1::uuid`, yearID)
	}
	if pg := (*pgconn.PgError)(nil); errors.As(err, &pg) && pg.Code == "23503" {
		return ErrNotEmpty
	}
	if err != nil {
		return fmt.Errorf("schoolyear: removing a year: %w", err)
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.YearReset, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, Field: "year_removed", Before: name})
}
