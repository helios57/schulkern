package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/kitchen"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The real class of a student by hand (REQ-CUST-GOV-069; UJ-17.S149, E145): the office gives her another grade, another class or both from today on, as the
// import does (SetEnrolment, Hooks.EnrolmentsChanged).

// ErrSameClass: the student has that grade and class already (nothing changes).
var ErrSameClass = errors.New("people: the student has that grade and class already")

// ClassChange is the grade and the class a student gets.
type ClassChange struct {
	Grade   int
	ClassID string
}

// enrolled is the enrolment of today that a change of the class reads.
type enrolled struct {
	grade                      int
	classID, className, yearID string
	coach, teacher, userID     string
}

func readEnrolled(ctx context.Context, db Querier, today time.Time, studentID string) (enrolled, error) {
	var e enrolled
	err := db.QueryRow(ctx, `
		SELECT e.grade::int, c.class_id::text, c.name, c.academic_year_id::text,
		       coalesce(coalesce(e.coach_user_id, c.class_teacher_user_id)::text, ''), coalesce(c.class_teacher_user_id::text, ''), coalesce(s.user_id::text, '')
		FROM student_enrollments e JOIN students s USING (student_id) JOIN classes c USING (class_id)
		WHERE e.student_id = $1::uuid AND e.active_period @> $2::date`, studentID, today.Format(time.DateOnly)).
		Scan(&e.grade, &e.classID, &e.className, &e.yearID, &e.coach, &e.teacher, &e.userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, fmt.Errorf("people: reading an enrolment: %w", err)
	}
	return e, nil
}

// ChangeClass gives a student the grade and the class from today on. ErrNotFound for a student who is not enrolled today; ErrInvalid "grade" or "class_id" (a
// class of another school year); ErrClassArchived; ErrSameClass. It audits the grade and the class, each when it changes, and tells the family,
// the coach and the class teachers, before and after. It returns the coach and the class teacher she had: they see less of her now.
func ChangeClass(ctx context.Context, db TxDB, now, today time.Time, actor Actor, studentID string, c ClassChange, batch *notify.Batch) ([]string, error) {
	if !isUUID(studentID) {
		return nil, ErrNotFound
	}
	if c.Grade < MinGrade || c.Grade > MaxGrade {
		return nil, invalid("grade")
	}
	if !isUUID(c.ClassID) {
		return nil, invalid("class_id")
	}
	if err := LockStudents(ctx, db, []string{studentID}); err != nil {
		return nil, err
	}
	was, err := readEnrolled(ctx, db, today, studentID)
	if err != nil {
		return nil, err
	}
	var name, yearID string
	var archived bool
	err = db.QueryRow(ctx, `
		SELECT name, academic_year_id::text, archived_at IS NOT NULL
		FROM classes WHERE class_id = $1::uuid FOR SHARE`, c.ClassID).Scan(&name, &yearID, &archived)
	switch {
	case errors.Is(err, pgx.ErrNoRows) || err == nil && yearID != was.yearID:
		return nil, invalid("class_id")
	case err != nil:
		return nil, fmt.Errorf("people: reading a class: %w", err)
	case c.Grade == was.grade && strings.EqualFold(c.ClassID, was.classID):
		return nil, ErrSameClass
	case archived && !strings.EqualFold(c.ClassID, was.classID):
		return nil, ErrClassArchived
	}
	for _, f := range [][3]string{{"grade", strconv.Itoa(was.grade), strconv.Itoa(c.Grade)}, {"class", was.className, name}} {
		if f[1] == f[2] {
			continue
		}
		if err := auditStudent(ctx, db, now, actor, studentID, f[0], f[1], f[2]); err != nil {
			return nil, err
		}
	}
	if err := SetEnrolment(ctx, db, today, studentID, c.Grade, c.ClassID); err != nil {
		return nil, err
	}
	is, err := readEnrolled(ctx, db, today, studentID)
	if err != nil {
		return nil, err
	}
	labels, err := settings.ReadGradeLabels(ctx, db)
	if err != nil {
		return nil, err
	}
	family, _, err := familyOf(ctx, db, today, studentID)
	if err != nil {
		return nil, err
	}
	if _, err := batch.Add(ctx, db, notify.Notice{Kind: notify.KindStudentClass, SubjectKind: notify.SubjectStudent, SubjectID: studentID,
		Params: notify.Params{Before: was.className, After: is.className, Subject: settings.GradeSubject(labels, was.grade), From: settings.GradeSubject(labels, is.grade)}},
		nonEmpty(append([]string{was.userID, was.coach, is.coach, was.teacher, is.teacher}, family...)...)...); err != nil {
		return nil, err
	}
	return nonEmpty(was.coach, was.teacher), nil
}

// EnrolmentsChanged lets everything follow the students whose enrolment, name or days an import or a change by hand wrote in the transaction: the trail has a
// new coach, the features and the texts follow, the open pages show it. coaches and texts are CoachesOf and ReportTexts, read before the writes. It returns
// the accounts whose live streams see more or less now: the student's, her guardians', her coach's and her class teacher's.
func (h *Hooks) EnrolmentsChanged(ctx context.Context, tx pgx.Tx, now, today time.Time, actor Actor, coaches map[string]string, texts map[string]ReportText, students []string) ([]string, error) {
	// A new class or class teacher may change a student's coach: the trail has it, and the features follow, as after a move.
	if err := AuditCoaches(ctx, tx, now, today, actor, coaches); err != nil {
		return nil, err
	}
	if err := h.CoachesChanged(ctx, tx, now, today, actor, coaches); err != nil {
		return nil, err
	}
	// So do the texts about a student whose name or days changed (REQ-CUST-GOV-046).
	if err := h.ReportTextsChanged(ctx, tx, now, texts); err != nil {
		return nil, err
	}
	for _, student := range students {
		if err := AnnounceStudentChanged(ctx, tx, now, today, student); err != nil {
			return nil, err
		}
	}
	moved, err := MovedSince(ctx, tx, today, coaches)
	if err != nil {
		return nil, err
	}
	if err := h.PeopleChanged(ctx, tx, now, append(moved, students...)...); err != nil {
		return nil, err
	}
	// These may now see more or less (AuthzFactsChanged, REALTIME-AND-TRANSPORT §3).
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT u::text FROM students s
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id
		LEFT JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN student_guardians sg ON sg.student_id = s.student_id
		LEFT JOIN guardians g ON g.guardian_id = sg.guardian_id
		CROSS JOIN LATERAL unnest(ARRAY[s.user_id, c.class_teacher_user_id, e.coach_user_id, g.user_id]) AS u
		WHERE s.student_id = ANY($1::uuid[]) AND u IS NOT NULL`, students)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// changeClass is ChangeClass with everything that follows it: the accounts whose live streams change, and how many of her enrolments no longer lie in her
// own time grid. Her plans and enrolments stay as they are.
func (s *Service) changeClass(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, studentID string, c ClassChange) (facts []string, oldGrid int32, err error) {
	if !isUUID(studentID) {
		return nil, 0, ErrNotFound
	}
	today := s.today()
	coaches, err := CoachesOf(ctx, tx, today)
	if err != nil {
		return nil, 0, err
	}
	seen, err := kitchen.See(ctx, tx, now, studentID)
	if err != nil {
		return nil, 0, err
	}
	own, err := s.hooks.ownGridEnrolments(ctx, tx, now, studentID)
	if err != nil {
		return nil, 0, err
	}
	batch := notify.NewBatch(actor.UserID, now)
	left, err := ChangeClass(ctx, tx, now, today, actor, studentID, c, batch)
	if err != nil {
		return nil, 0, err
	}
	if err := touchStudent(ctx, tx, now, studentID); err != nil {
		return nil, 0, err
	}
	if err := seen.Tell(ctx, tx, now); err != nil {
		return nil, 0, err
	}
	if facts, err = s.hooks.EnrolmentsChanged(ctx, tx, now, today, actor, coaches, nil, []string{studentID}); err != nil {
		return nil, 0, err
	}
	facts = append(facts, left...)
	after, err := s.hooks.ownGridEnrolments(ctx, tx, now, studentID)
	if err != nil {
		return nil, 0, err
	}
	for _, id := range own {
		if !slices.Contains(after, id) {
			oldGrid++
		}
	}
	if err := s.hooks.levelChanged(ctx, tx, now, studentID, facts); err != nil {
		return nil, 0, err
	}
	return facts, oldGrid, batch.Close(ctx, tx)
}

// SetStudentClass gives a student another grade, another class or both from today on (REQ-CUST-GOV-069).
func (s *Service) SetStudentClass(ctx context.Context, req *corev1.SetStudentClassRequest) (*corev1.SetStudentClassResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var facts []string
	out := &corev1.SetStudentClassResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetStudentClass", out, func(tx pgx.Tx, now time.Time) (err error) {
		facts, out.OldGridEnrolments, err = s.changeClass(ctx, tx, now, actorOf(p), req.GetStudentId(),
			ClassChange{Grade: int(req.GetGrade()), ClassID: req.GetClassId()})
		return err
	})
	if err != nil {
		return nil, s.commandError(err, "changing a student's class")
	}
	s.facts(facts...)
	s.wake()
	return out, nil
}
