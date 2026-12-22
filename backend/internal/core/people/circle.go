package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Custodian is a guardian with custody of a student today: whom the school calls first and who keeps the child's health data and contacts.
type Custodian struct {
	GuardianID, UserID, Name string
	// Phones are her numbers in E.164, the mobile first; Kinds says what each of them is (PhoneKinds).
	Phones, Kinds []string
	// Role is what she is to the child, from the school's list of contact roles; both "" for none.
	RoleID, Role string
}

// CustodiansOf returns the guardians with custody of a student on the day, never an information-only link, by name. Every place that tells or
// calls "the guardians with custody" about where a child is or what happened to her reads them here, so a restriction has one place to act.
func CustodiansOf(ctx context.Context, db Querier, day time.Time, studentID string) ([]Custodian, error) {
	all, err := CustodiansOfEach(ctx, db, day, []string{studentID})
	// There is at most one key: the ID as the database spells it, which may not be the caller's spelling.
	for _, custodians := range all {
		return custodians, err
	}
	return nil, err
}

// CustodiansOfEach is CustodiansOf for several students at once, by student.
func CustodiansOfEach(ctx context.Context, db Querier, day time.Time, studentIDs []string) (map[string][]Custodian, error) {
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, g.user_id::text, u.first_name || ' ' || u.last_name,
		       ARRAY(SELECT p.number FROM guardian_phones p WHERE p.guardian_id = g.guardian_id
		             ORDER BY array_position(ARRAY['MOBILE', 'PRIVATE', 'WORK'], p.kind)),
		       ARRAY(SELECT p.kind FROM guardian_phones p WHERE p.guardian_id = g.guardian_id
		             ORDER BY array_position(ARRAY['MOBILE', 'PRIVATE', 'WORK'], p.kind)),
		       coalesce(r.role_id::text, ''), coalesce(r.name, '')
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		LEFT JOIN guardian_roles gr ON gr.student_id = sg.student_id AND gr.guardian_id = sg.guardian_id LEFT JOIN contact_roles r ON r.role_id = gr.role_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND sg.custody AND NOT sg.info_only
		ORDER BY u.first_name, u.last_name, g.guardian_id`, studentIDs, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the guardians with custody: %w", err)
	}
	out := map[string][]Custodian{}
	var student string
	var c Custodian
	if _, err := pgx.ForEachRow(rows, []any{&student, &c.GuardianID, &c.UserID, &c.Name, &c.Phones, &c.Kinds, &c.RoleID, &c.Role}, func() error {
		out[student] = append(out[student], c)
		c = Custodian{}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the guardians with custody: %w", err)
	}
	return out, nil
}

// Responsible are the two people of the school who are responsible for a student on a day: her class teacher and her coach (her own
// assignment, else the class teacher). Either is "" for none, both for a student who is not enrolled that day. A coach's deputy is not
// among them: what only they may read stays with them.
type Responsible struct{ ClassTeacher, Coach string }

// Is reports whether the person is one of the two.
func (r Responsible) Is(userID string) bool {
	return userID != "" && (r.ClassTeacher == userID || r.Coach == userID)
}

// ResponsibleFor returns who is responsible for the student on the day.
func ResponsibleFor(ctx context.Context, db Querier, day time.Time, studentID string) (Responsible, error) {
	var r Responsible
	err := db.QueryRow(ctx, `
		SELECT coalesce(c.class_teacher_user_id::text, ''), coalesce(coalesce(e.coach_user_id, c.class_teacher_user_id)::text, '')
		FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid AND e.active_period @> $2::date`,
		studentID, day.Format(time.DateOnly)).Scan(&r.ClassTeacher, &r.Coach)
	if errors.Is(err, pgx.ErrNoRows) {
		return Responsible{}, nil
	}
	if err != nil {
		return Responsible{}, fmt.Errorf("people: reading who is responsible: %w", err)
	}
	return r, nil
}

// CircleOf returns the accounts whose open pages follow a student's contacts and health data on the day: her guardians with custody, herself,
// her class teacher and her coach.
func CircleOf(ctx context.Context, db Querier, day time.Time, studentID string) ([]string, error) {
	custodians, err := CustodiansOf(ctx, db, day, studentID)
	if err != nil {
		return nil, err
	}
	r, err := ResponsibleFor(ctx, db, day, studentID)
	if err != nil {
		return nil, err
	}
	var own string
	if err := db.QueryRow(ctx, `SELECT coalesce(user_id::text, '') FROM students WHERE student_id = $1::uuid`, studentID).Scan(&own); err != nil {
		return nil, fmt.Errorf("people: reading the student: %w", err)
	}
	ids := []string{own, r.ClassTeacher, r.Coach}
	for _, c := range custodians {
		ids = append(ids, c.UserID)
	}
	slices.Sort(ids)
	return slices.DeleteFunc(slices.Compact(ids), func(id string) bool { return id == "" }), nil
}
