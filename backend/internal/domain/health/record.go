package health

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/core/people"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// record is everything the feature knows of a student, read in one statement: the sealed fields come only while the consent stands.
type record struct {
	id, first, last, class, coach string
	grade                         int32
	birth                         *time.Time
	classTeacherID, coachID       string
	// deputyID stands in for the coach at this student today.
	deputyID   string
	consent    bool
	tags       []diet.Tag
	hint, note []byte
	version    int64
	flag       bool
	flagClosed *time.Time
}

const recordSQL = `
	SELECT s.student_id::text, s.first_name, s.last_name, s.birth_date, coalesce(e.grade, 0), coalesce(c.name, ''),
	       coalesce(t.first_name || ' ' || t.last_name, ''), coalesce(c.class_teacher_user_id::text, ''), coalesce(t.user_id::text, ''),
	       coalesce(coach_deputy_for(t.user_id, s.student_id, $1::date)::text, ''),
	       k.consent_id IS NOT NULL,
	       ARRAY(SELECT d.allergen * 2 + d.life_threatening::int FROM student_diet_tags d
	             WHERE d.student_id = s.student_id AND d.consented_at IS NOT NULL AND d.revoked_at IS NULL ORDER BY d.allergen)::int[],
	       CASE WHEN k.consent_id IS NOT NULL THEN h.emergency_hint_sealed END, CASE WHEN k.consent_id IS NOT NULL THEN h.parents_note_sealed END,
	       coalesce(h.row_version, 0),
	       EXISTS (SELECT 1 FROM vital_interest_flags f WHERE f.student_id = s.student_id AND f.closed_at IS NULL),
	       (SELECT max(f.closed_at) FROM vital_interest_flags f WHERE f.student_id = s.student_id AND NOT f.closed_by_consent)
	FROM students s
	LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $1::date
	LEFT JOIN classes c USING (class_id)
	LEFT JOIN users t ON t.user_id = coalesce(e.coach_user_id, c.class_teacher_user_id)
	LEFT JOIN consents k ON k.student_id = s.student_id AND k.purpose = 'HEALTH' AND k.revoked_at IS NULL
	LEFT JOIN student_health_profiles h ON h.student_id = s.student_id`

func scan(r pgx.CollectableRow) (record, error) {
	var x record
	var tags []int32
	err := r.Scan(&x.id, &x.first, &x.last, &x.birth, &x.grade, &x.class, &x.coach, &x.classTeacherID, &x.coachID, &x.deputyID, &x.consent, &tags, &x.hint, &x.note,
		&x.version, &x.flag, &x.flagClosed)
	for _, t := range tags {
		x.tags = append(x.tags, diet.Tag{Allergen: diet.Allergen(t / 2), LifeThreatening: t%2 == 1})
	}
	return x, err
}

// coachedBy reports whether the user is the coach of the student or stands in for her today.
func (x record) coachedBy(userID string) bool { return x.coachID == userID || x.deputyID == userID }

var errNoStudent = errors.New("health: no such student")

// load reads one student on the day; errNoStudent for an unknown one.
func load(ctx context.Context, db people.Querier, day time.Time, studentID string) (record, error) {
	rows, err := db.Query(ctx, recordSQL+` WHERE s.student_id = $2::uuid`, day.Format(time.DateOnly), studentID)
	if err != nil {
		return record{}, fmt.Errorf("health: reading a student: %w", err)
	}
	x, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return record{}, errNoStudent
	}
	if err != nil {
		return record{}, fmt.Errorf("health: reading a student: %w", err)
	}
	return x, nil
}

// loadAll reads the students that a condition selects ($1 is the day, $2… its arguments), by first name.
func loadAll(ctx context.Context, db people.Querier, day time.Time, cond string, args ...any) ([]record, error) {
	rows, err := db.Query(ctx, recordSQL+` WHERE `+cond+` ORDER BY s.first_name, s.last_name, s.student_id`, append([]any{day.Format(time.DateOnly)}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("health: reading students: %w", err)
	}
	out, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return nil, fmt.Errorf("health: reading students: %w", err)
	}
	return out, nil
}

func (x record) student() *healthv1.HealthStudent {
	return &healthv1.HealthStudent{Id: x.id, FirstName: x.first, LastName: x.last, ClassName: x.class, Grade: x.grade}
}

// full is student with the birth date and the coach, for the card.
func (x record) full() *healthv1.HealthStudent {
	s := x.student()
	s.BirthDate, s.CoachName = dateProto(x.birth), x.coach
	return s
}

func (x record) allergies() []*healthv1.Allergy {
	var out []*healthv1.Allergy
	for _, t := range x.tags {
		out = append(out, &healthv1.Allergy{Allergen: healthv1.Allergen(t.Allergen), LifeThreatening: t.LifeThreatening})
	}
	return out
}

// lifeThreatening reports whether a tag is.
func (x record) lifeThreatening() bool {
	for _, t := range x.tags {
		if t.LifeThreatening {
			return true
		}
	}
	return false
}
