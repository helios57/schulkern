package people

import (
	"context"
	"encoding/json"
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

// The school's classes as a setting (slice 1D.17; REQ-CUST-GOV-029, REQ-TECH-SYS-011; UJ-17.S72, S73, E47,
// E48, E49, E53; ADR-24). A class has no external ID: the roster sync finds it by the name the files use. A
// rename of a class the sync knows (classes.from_import) is a field_overrides row (entity CLASS, field
// name, source_value the import's name), and so is a class teacher the school set by hand (field
// class_teacher, source_value the teacher the source named); a sync keeps both. A change of the class
// teacher writes no coach_user_id: the students without an own assignment follow the class teacher.

// ClassNameMax is the longest name of a class, in characters.
const ClassNameMax = 40

// The reasons stored with the corrections the school makes by hand (they are not typed in).
const (
	reasonClassRenamed = "Klasse umbenannt"
	reasonClassTeacher = "Klassenlehrperson geändert"
)

// ClassInUseError: a class with students cannot be archived.
type ClassInUseError struct {
	Name     string
	Students int
}

func (e *ClassInUseError) Error() string {
	return fmt.Sprintf("people: class %q has %d students", e.Name, e.Students)
}

// NoCoachError: clearing the class teacher would leave these students without a coach (a plain
// confirmation, ADR-23: no reason, no request).
type NoCoachError struct{ Names []string }

func (e *NoCoachError) Error() string { return "people: students would have no coach" }

// ClassSave is what the school admin enters for a class.
type ClassSave struct {
	// ID is the class; "" creates one.
	ID string
	ClassFields
	// ConfirmNoCoach accepts that students are left without a coach.
	ConfirmNoCoach bool
	// Opened is the class as the form was opened with it; nil is not compared.
	Opened *ClassFields
}

// ClassFields is all a form can change of a class. A save, the stored row and the state a form was opened with share it, so a
// field added here is compared with the opened state without another line.
type ClassFields struct {
	Name string
	// SiteID "" leaves the site as it is (a new class is at the first site).
	SiteID    string
	TeacherID string
}

// classFields reads the fields of a request or of the class it was opened with.
func classFields(m interface {
	GetName() string
	GetSiteId() string
	GetClassTeacherId() string
}) ClassFields {
	return ClassFields{Name: m.GetName(), SiteID: m.GetSiteId(), TeacherID: m.GetClassTeacherId()}
}

// ClassSaved is what a save changed, for the live pages and the follow-up of the service.
type ClassSaved struct {
	ID string
	// Facts are the accounts whose authorization facts changed (the old and the new class teacher).
	Facts []string
	// Moved are the students whose coach in effect changed, Guardians their guardians' accounts and
	// Coaches the old and the new class teacher.
	Moved     []string
	Guardians []string
	Coaches   []string
	// Left are the coaches of an open change of a student (coach_moves) that this one closed.
	Left map[string][]string
}

type classRow struct {
	ClassFields // the effective site ("" without one)
	teacherName string
	fromImport  bool
	archived    bool
}

// SaveClass creates or changes a class of the school year: one audit row per changed field, the notices of
// a changed class teacher (the old and the new one; the coach change of her students without an own
// assignment, as MoveCoachees tells it) in batch.
func SaveClass(ctx context.Context, db TxDB, now, today time.Time, actor Actor, in ClassSave, batch *notify.Batch) (ClassSaved, error) {
	name := strings.TrimSpace(in.Name)
	switch {
	case name == "":
		return ClassSaved{}, invalid("class_name_empty")
	case utf8.RuneCountInString(name) > ClassNameMax:
		return ClassSaved{}, invalid("class_name_long")
	case in.ID != "" && !isUUID(in.ID):
		return ClassSaved{}, invalid("class_id")
	}
	if in.SiteID != "" {
		var ok bool
		if !isUUID(in.SiteID) {
			return ClassSaved{}, invalid("site_id")
		}
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE site_id = $1::uuid)`, in.SiteID).Scan(&ok); err != nil {
			return ClassSaved{}, fmt.Errorf("people: reading a site: %w", err)
		}
		if !ok {
			return ClassSaved{}, invalid("site_id")
		}
	}
	if in.TeacherID != "" && !isUUID(in.TeacherID) {
		return ClassSaved{}, invalid("class_teacher")
	}
	teacherName := ""
	if in.ID == "" {
		var err error
		if teacherName, err = classTeacherName(ctx, db, in.TeacherID); err != nil {
			return ClassSaved{}, err
		}
		return createClass(ctx, db, now, today, actor, in, name, teacherName, batch)
	}

	var yearID string
	var was classRow
	err := db.QueryRow(ctx, `
		SELECT c.academic_year_id::text, c.name, coalesce(c.class_teacher_user_id::text, ''),
		       coalesce(t.first_name || ' ' || t.last_name, ''), coalesce(coalesce(c.site_id, `+firstSite+`)::text, ''),
		       c.from_import, c.archived_at IS NOT NULL
		FROM classes c LEFT JOIN users t ON t.user_id = c.class_teacher_user_id
		WHERE c.class_id = $1::uuid FOR UPDATE OF c`, in.ID).Scan(&yearID, &was.Name, &was.TeacherID, &was.teacherName, &was.SiteID, &was.fromImport, &was.archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClassSaved{}, invalid("class_id")
	}
	if err != nil {
		return ClassSaved{}, fmt.Errorf("people: reading a class: %w", err)
	}
	if was.archived {
		return ClassSaved{}, ErrClassArchived
	}
	// A class of a school year that is over stays as it was (its students moved on).
	var over, released bool
	if err := db.QueryRow(ctx, `SELECT upper(period) <= $2::date, year_released(academic_year_id) FROM academic_years WHERE academic_year_id = $1::uuid`, yearID, today.Format(time.DateOnly)).Scan(&over, &released); err != nil {
		return ClassSaved{}, fmt.Errorf("people: reading the school year of a class: %w", err)
	}
	// A class of the year in preparation is changed there, where nobody is told (SchoolYearService); here it does not exist.
	if !released {
		return ClassSaved{}, invalid("class_id")
	}
	if over {
		return ClassSaved{}, ErrClassYearOver
	}
	// The row is locked: what somebody else saved since the form was opened is never overwritten.
	if in.Opened != nil && *in.Opened != was.ClassFields {
		return ClassSaved{}, settings.ErrStale
	}
	ov, err := overrides(ctx, db, "CLASS", in.ID)
	if err != nil {
		return ClassSaved{}, err
	}
	if name != was.Name {
		if err := checkClassName(ctx, db, yearID, in.ID, name); err != nil {
			return ClassSaved{}, err
		}
	}
	var out ClassSaved
	out.ID = in.ID
	teacherChanged := in.TeacherID != was.TeacherID
	var orphans []coachee
	if teacherChanged {
		if orphans, err = coacheesOfClass(ctx, db, in.ID, today); err != nil {
			return ClassSaved{}, err
		}
		if in.TeacherID == "" && !in.ConfirmNoCoach {
			// Whoever a pickup restriction names is asked about the others only.
			kept := KeptBack(ctx)
			var names []string
			for _, o := range orphans {
				if !slices.Contains(kept, o.id) {
					names = append(names, o.name)
				}
			}
			// The only child may be one of those: she still confirms, and nobody is named.
			if len(orphans) > 0 {
				return ClassSaved{}, &NoCoachError{Names: names}
			}
		}
	}
	// The class teacher is checked only when she changes: a class whose teacher was locked meanwhile can still be renamed or
	// moved. Her account comes after the students (the lock order).
	if !teacherChanged {
		teacherName = was.teacherName
	} else if teacherName, err = classTeacherName(ctx, db, in.TeacherID); err != nil {
		return ClassSaved{}, err
	}
	entry := func(field, before, after string) error {
		return audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.SettingsChanged,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: field, Before: before, After: after})
	}

	if name != was.Name {
		if _, err := db.Exec(ctx, `UPDATE classes SET name = $2 WHERE class_id = $1::uuid`, in.ID, name); err != nil {
			if isUnique(err) {
				return ClassSaved{}, invalid("class_name_taken")
			}
			return ClassSaved{}, fmt.Errorf("people: renaming a class: %w", err)
		}
		if was.fromImport {
			source, kept := ov["name"]
			switch {
			case kept && name == source:
				_, err = db.Exec(ctx, `DELETE FROM field_overrides WHERE entity = 'CLASS' AND entity_id = $1::uuid AND field = 'name'`, in.ID)
			case !kept:
				_, err = db.Exec(ctx, `
					INSERT INTO field_overrides (entity, entity_id, field, source_value, reason, created_by, created_at)
					VALUES ('CLASS', $1::uuid, 'name', $2, $3, $4::uuid, $5)`, in.ID, was.Name, reasonClassRenamed, actor.UserID, now)
			}
			if err != nil {
				return ClassSaved{}, fmt.Errorf("people: keeping the class name: %w", err)
			}
		}
		if err := entry("class", was.Name, name); err != nil {
			return ClassSaved{}, err
		}
	}
	if in.SiteID != "" && in.SiteID != was.SiteID {
		var from, to string
		if err := db.QueryRow(ctx, `SELECT coalesce((SELECT name FROM sites WHERE site_id = NULLIF($1, '')::uuid), ''), name FROM sites WHERE site_id = $2::uuid`,
			was.SiteID, in.SiteID).Scan(&from, &to); err != nil {
			return ClassSaved{}, fmt.Errorf("people: reading the sites: %w", err)
		}
		if _, err := db.Exec(ctx, `UPDATE classes SET site_id = $2::uuid WHERE class_id = $1::uuid`, in.ID, in.SiteID); err != nil {
			return ClassSaved{}, fmt.Errorf("people: moving a class: %w", err)
		}
		if err := entry("class_site", siteJSON(name, from), siteJSON(name, to)); err != nil {
			return ClassSaved{}, err
		}
		// The grid follows the site: the students and their guardians (as in events.ScopesOf) get fresh scopes.
		if out.Facts, err = classFamilies(ctx, db, in.ID, today); err != nil {
			return ClassSaved{}, err
		}
	}
	if teacherChanged {
		if _, err := db.Exec(ctx, `UPDATE classes SET class_teacher_user_id = NULLIF($2, '')::uuid WHERE class_id = $1::uuid`, in.ID, in.TeacherID); err != nil {
			return ClassSaved{}, fmt.Errorf("people: changing a class teacher: %w", err)
		}
		if was.fromImport {
			source, kept := ov["class_teacher"]
			switch {
			case kept && in.TeacherID == source:
				_, err = db.Exec(ctx, `DELETE FROM field_overrides WHERE entity = 'CLASS' AND entity_id = $1::uuid AND field = 'class_teacher'`, in.ID)
			case !kept:
				_, err = db.Exec(ctx, `
					INSERT INTO field_overrides (entity, entity_id, field, source_value, reason, created_by, created_at)
					VALUES ('CLASS', $1::uuid, 'class_teacher', NULLIF($2, '')::text, $3, $4::uuid, $5)`,
					in.ID, was.TeacherID, reasonClassTeacher, actor.UserID, now)
			}
			if err != nil {
				return ClassSaved{}, fmt.Errorf("people: keeping the class teacher: %w", err)
			}
		}
		if err := entry("class_teacher", teacherJSON(name, was.teacherName), teacherJSON(name, teacherName)); err != nil {
			return ClassSaved{}, err
		}
		if err := tellClassTeacher(ctx, db, batch, name, was.TeacherID, was.teacherName, in.TeacherID, teacherName); err != nil {
			return ClassSaved{}, err
		}
		out.Coaches = nonEmpty(was.TeacherID, in.TeacherID)
		out.Facts = nonEmpty(append(out.Facts, out.Coaches...)...)
		if err := tellCoachChange(ctx, db, now, today, actor, batch, orphans, coachRef{was.TeacherID, was.teacherName}, coachRef{in.TeacherID, teacherName}, &out); err != nil {
			return ClassSaved{}, err
		}
	}
	return out, nil
}

// ErrClassYearOver: a class of a school year that is over is not changed.
var ErrClassYearOver = errors.New("people: the class belongs to a school year that is over")

// ErrClassArchived: an archived class is not changed; restore it first.
var ErrClassArchived = errors.New("people: the class is archived")

func createClass(ctx context.Context, db TxDB, now, today time.Time, actor Actor, in ClassSave, name, teacherName string, batch *notify.Batch) (ClassSaved, error) {
	var yearID string
	err := db.QueryRow(ctx, `SELECT academic_year_id::text FROM released_years WHERE upper(period) > $1::date ORDER BY lower(period) LIMIT 1`,
		today.Format(time.DateOnly)).Scan(&yearID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClassSaved{}, invalid("year")
	}
	if err != nil {
		return ClassSaved{}, fmt.Errorf("people: reading the school year: %w", err)
	}
	if err := checkClassName(ctx, db, yearID, "", name); err != nil {
		return ClassSaved{}, err
	}
	var id string
	err = db.QueryRow(ctx, `
		INSERT INTO classes (academic_year_id, name, site_id, class_teacher_user_id, from_import)
		VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, false) RETURNING class_id::text`,
		yearID, name, in.SiteID, in.TeacherID).Scan(&id)
	if isUnique(err) {
		return ClassSaved{}, invalid("class_name_taken")
	}
	if err != nil {
		return ClassSaved{}, fmt.Errorf("people: adding a class: %w", err)
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "class", After: name}); err != nil {
		return ClassSaved{}, err
	}
	out := ClassSaved{ID: id}
	if in.TeacherID != "" {
		if err := tellClassTeacher(ctx, db, batch, name, "", "", in.TeacherID, teacherName); err != nil {
			return ClassSaved{}, err
		}
		out.Facts = []string{in.TeacherID}
	}
	return out, nil
}

// checkClassName refuses a name another class of the year has (class_name_taken) or that the import uses for
// another class (class_name_taken:<that class>).
func checkClassName(ctx context.Context, db Querier, yearID, classID, name string) error {
	var other string
	err := db.QueryRow(ctx, `
		SELECT c.name FROM field_overrides o JOIN classes c ON c.class_id = o.entity_id
		WHERE o.entity = 'CLASS' AND o.field = 'name' AND o.source_value = $1 AND c.academic_year_id = $2::uuid
		  AND c.class_id IS DISTINCT FROM NULLIF($3, '')::uuid`, name, yearID, classID).Scan(&other)
	if err == nil {
		return invalid("class_name_taken:" + other)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("people: checking a class name: %w", err)
	}
	var taken bool
	if err := db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM classes WHERE academic_year_id = $2::uuid AND name = $1 AND class_id IS DISTINCT FROM NULLIF($3, '')::uuid)`,
		name, yearID, classID).Scan(&taken); err != nil {
		return fmt.Errorf("people: checking a class name: %w", err)
	}
	if taken {
		return invalid("class_name_taken")
	}
	return nil
}

type coachee struct{ id, name, userID string }

// coacheesOfClass returns the students of the class (now or from a later day on) without an own coach: the class teacher is theirs.
func coacheesOfClass(ctx context.Context, db Querier, classID string, today time.Time) ([]coachee, error) {
	// The students first (LockStudents); the class's row is held, so no other student joins meanwhile.
	if err := lockRows(ctx, db, `
		SELECT 1 FROM students WHERE student_id IN (SELECT e.student_id FROM student_enrollments e
		       WHERE e.class_id = $1::uuid AND e.active_period && daterange($2::date, NULL))
		ORDER BY student_id FOR NO KEY UPDATE`, classID, today.Format(time.DateOnly)); err != nil {
		return nil, fmt.Errorf("people: locking the class's students: %w", err)
	}
	// Then lock every enrolment of the class, in the order of MoveCoachees, and read them in a second statement: a move of a
	// coachee (which gives or takes her own coach) that is still running is waited for, and the list then shows the coach it set.
	if err := lockRows(ctx, db, `
		SELECT 1 FROM student_enrollments e
		WHERE e.class_id = $1::uuid AND e.active_period && daterange($2::date, NULL)
		ORDER BY e.student_id FOR UPDATE`, classID, today.Format(time.DateOnly)); err != nil {
		return nil, fmt.Errorf("people: locking the class's students: %w", err)
	}
	rows, err := db.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce(s.user_id::text, '')
		FROM student_enrollments e JOIN students s ON s.student_id = e.student_id
		WHERE e.class_id = $1::uuid AND e.active_period && daterange($2::date, NULL) AND e.coach_user_id IS NULL
		GROUP BY s.student_id, s.first_name, s.last_name, s.user_id
		ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", s.student_id`, classID, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the class: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (coachee, error) {
		var c coachee
		err := r.Scan(&c.id, &c.name, &c.userID)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("people: reading the class: %w", err)
	}
	return out, nil
}

// classFamilies: the accounts of the class's current students and of their guardians with custody or academic view
// (not info-only, valid today), the same ones events.ScopesOf gives a grid scope.
func classFamilies(ctx context.Context, db Querier, classID string, today time.Time) ([]string, error) {
	rows, err := db.Query(ctx, `
		WITH kids AS (SELECT DISTINCT e.student_id FROM student_enrollments e
		              WHERE e.class_id = $1::uuid AND (upper_inf(e.active_period) OR upper(e.active_period) > $2::date))
		SELECT DISTINCT u::text FROM (
		    SELECT s.user_id AS u FROM kids k JOIN students s ON s.student_id = k.student_id
		    UNION ALL
		    SELECT g.user_id FROM kids k JOIN student_guardians sg ON sg.student_id = k.student_id JOIN guardians g ON g.guardian_id = sg.guardian_id
		    WHERE sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only) x
		WHERE u IS NOT NULL ORDER BY 1`, classID, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the class families: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("people: reading the class families: %w", err)
	}
	return ids, nil
}

// tellClassTeacher writes the notice of a set, changed or cleared class teacher to the old and the new one.
func tellClassTeacher(ctx context.Context, db TxDB, batch *notify.Batch, class, oldID, oldName, newID, newName string) error {
	for _, id := range nonEmpty(oldID, newID) {
		if _, err := batch.Add(ctx, db, notify.Notice{Kind: notify.KindClassTeacherChanged, SubjectKind: notify.SubjectAccount, SubjectID: id,
			Params: notify.Params{Before: oldName, After: newName, Subject: class}}, id); err != nil {
			return err
		}
	}
	return nil
}

// tellCoachChange audits and tells the coach change of the students without an own assignment, as MoveCoachees
// does: the student with a login, the family, the old and the new coach (none when the class has no class teacher any more)
// and the old coach's deputy of today.
func tellCoachChange(ctx context.Context, db TxDB, now, today time.Time, actor Actor, batch *notify.Batch, students []coachee,
	before, after coachRef, out *ClassSaved) error {
	out.Left = map[string][]string{}
	ids := make([]string, len(students))
	for i, s := range students {
		ids[i] = s.id
	}
	// The deputies of every coach concerned at once, before anything of them is read.
	if err := holdDeputies(ctx, db, []string{before.id, after.id}, ids...); err != nil {
		return err
	}
	for _, s := range students {
		if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.CoachChanged,
			SubjectKind: audit.KindStudent, SubjectID: s.id, Field: "coach", Before: before.name, After: after.name}); err != nil {
			return err
		}
		_, guardians, err := familyOf(ctx, db, today, s.id)
		if err != nil {
			return err
		}
		// Whoever was not told yet of a change a moment ago (MoveCoach) hears of both as one.
		open, err := takeMove(ctx, db, s.id)
		if err != nil {
			return err
		}
		known, message := before, ""
		if open != nil {
			known, message, out.Left[s.id] = open.before, open.message, open.coaches
		}
		if err := tellCoach(ctx, db, today, batch, s.id, s.userID, known, after, message); err != nil {
			return err
		}
		out.Moved = append(out.Moved, s.id)
		out.Guardians = append(out.Guardians, guardians...)
	}
	return nil
}

func nonEmpty(ids ...string) []string {
	out := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == "" })
	return slices.Compact(out)
}

// ArchiveClass archives a class without students (ClassInUseError otherwise): it leaves the lists and forms.
func ArchiveClass(ctx context.Context, db TxDB, now, today time.Time, actor Actor, classID string) error {
	if !isUUID(classID) {
		return invalid("class_id")
	}
	var name string
	var archived bool
	err := db.QueryRow(ctx, `SELECT name, archived_at IS NOT NULL FROM classes WHERE class_id = $1::uuid AND year_released(academic_year_id) FOR UPDATE`, classID).Scan(&name, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("class_id")
	}
	if err != nil {
		return fmt.Errorf("people: reading a class: %w", err)
	}
	if archived {
		return invalid("class_id")
	}
	kept := KeptBack(ctx)
	var students int
	if err := db.QueryRow(ctx, `
		SELECT count(DISTINCT student_id)::int FROM student_enrollments
		WHERE class_id = $1::uuid AND student_id <> ALL($3::uuid[]) AND active_period && daterange($2::date, NULL)`, classID, today.Format(time.DateOnly), append([]string{}, kept...)).Scan(&students); err != nil {
		return fmt.Errorf("people: counting the students of a class: %w", err)
	}
	if students > 0 {
		return &ClassInUseError{Name: name, Students: students}
	}
	// Whoever a pickup restriction names is not told whether the class is empty: somebody else of the office archives it (REQ-CUST-SAFE-012).
	if len(kept) > 0 {
		return settings.ErrSomeoneElse
	}
	if _, err := db.Exec(ctx, `UPDATE classes SET archived_at = $2 WHERE class_id = $1::uuid`, classID, now); err != nil {
		return fmt.Errorf("people: archiving a class: %w", err)
	}
	return audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "class_archived", Before: name})
}

// RestoreClass brings an archived class back.
func RestoreClass(ctx context.Context, db TxDB, now time.Time, actor Actor, classID string) error {
	if !isUUID(classID) {
		return invalid("class_id")
	}
	var name string
	err := db.QueryRow(ctx, `
		UPDATE classes SET archived_at = NULL WHERE class_id = $1::uuid AND archived_at IS NOT NULL AND year_released(academic_year_id) RETURNING name`, classID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("class_id")
	}
	if err != nil {
		return fmt.Errorf("people: restoring a class: %w", err)
	}
	if _, err := DropGoneTeacher(ctx, db, now, actor, classID); err != nil {
		return err
	}
	return audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "class_restored", After: name})
}

// GoneTeacher is whether the class has a class teacher who cannot be one any more: she left, is locked or has no role as a teacher.
func GoneTeacher(ctx context.Context, db Querier, classID string) (gone bool, err error) {
	if err := db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM classes c JOIN users u ON u.user_id = c.class_teacher_user_id
		               WHERE c.class_id = $1::uuid AND (u.roles & $2 = 0 OR u.status = 'LOCKED'))`, classID, int32(authz.RoleTeacher)).Scan(&gone); err != nil {
		return false, fmt.Errorf("people: reading a class teacher: %w", err)
	}
	return gone, nil
}

// DropGoneTeacher takes such a class teacher from a class that comes back from the archive, where no exit looked for it.
func DropGoneTeacher(ctx context.Context, db TxDB, now time.Time, actor Actor, classID string) (bool, error) {
	if gone, err := GoneTeacher(ctx, db, classID); err != nil || !gone {
		return false, err
	}
	var class, teacher string
	if err := db.QueryRow(ctx, `
		UPDATE classes c SET class_teacher_user_id = NULL FROM users u WHERE c.class_id = $1::uuid AND u.user_id = c.class_teacher_user_id
		RETURNING c.name, u.first_name || ' ' || u.last_name`, classID).Scan(&class, &teacher); err != nil {
		return false, fmt.Errorf("people: changing a class teacher: %w", err)
	}
	return true, audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "class_teacher", Before: teacherJSON(class, teacher), After: teacherJSON(class, "")})
}

// siteJSON and teacherJSON are how the audit trail stores a class's site and class teacher (the trail
// renders them in the reader's language, UJ-17.S25).
func siteJSON(name, site string) string {
	b, _ := json.Marshal(struct {
		Name string `json:"name"`
		Site string `json:"site"`
	}{name, site}) // two strings always marshal
	return string(b)
}

func teacherJSON(class, teacher string) string {
	b, _ := json.Marshal(struct {
		Name    string `json:"name"`
		Teacher string `json:"teacher"`
	}{class, teacher})
	return string(b)
}

// classTeacherName holds and names an account that may be class teacher: a teacher who is not locked ("" for none).
func classTeacherName(ctx context.Context, db Querier, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	return heldTeacher(ctx, db, id, "class_teacher")
}
