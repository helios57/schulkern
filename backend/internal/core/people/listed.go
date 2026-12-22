package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
)

// What the telephone list and the class list read of the people (slices 9B.5 and 9B.6; REQ-CUST-GOV-049 to -052; package lists puts them
// together): the children enrolled on a day, their guardians with what each is to the child, whom the school does not hand a child over to,
// and the child's own mobile number.

// FieldMobile is a student's own mobile number as the audit trail and the roster (student_phone) name it.
const FieldMobile = "mobile"

func storedMobile(ctx context.Context, db rowReader, id string, lock bool) (string, error) {
	var n string
	update := ""
	if lock {
		update = " FOR NO KEY UPDATE"
	}
	err := db.QueryRow(ctx, `SELECT coalesce(mobile, '') FROM students WHERE student_id = $1::uuid`+update, id).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("people: reading a mobile number: %w", err)
	}
	return n, nil
}

// SetMobile stores a student's own mobile number as typed ("" for none), one audit row when it changed; ErrInvalid "mobile" for text that is
// no number.
func SetMobile(ctx context.Context, db DB, now time.Time, actor Actor, id, text string) (bool, error) {
	next := ""
	if strings.TrimSpace(text) != "" {
		n, ok := NormalizePhone(text)
		if !ok {
			return false, invalid(FieldMobile)
		}
		next = n
	}
	if !isUUID(id) {
		return false, ErrNotFound
	}
	cur, err := storedMobile(ctx, db, id, true)
	if err != nil || cur == next {
		return false, err
	}
	if _, err := db.Exec(ctx, `UPDATE students SET mobile = NULLIF($2, '') WHERE student_id = $1::uuid`, id, next); err != nil {
		return false, fmt.Errorf("people: storing a mobile number: %w", err)
	}
	return true, audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.PersonUpdated,
		SubjectKind: audit.KindStudent, SubjectID: id, Field: FieldMobile, Before: cur, After: next})
}

// FillMobile writes the number a source holds into an empty field; with write false it only reports whether it would.
func FillMobile(ctx context.Context, db DB, id, number string, write bool) (bool, error) {
	if number == "" {
		return false, nil
	}
	cur, err := storedMobile(ctx, db, id, write)
	if err != nil || cur != "" || !write {
		return err == nil && cur == "", err
	}
	if _, err := db.Exec(ctx, `UPDATE students SET mobile = $2 WHERE student_id = $1::uuid`, id, number); err != nil {
		return false, fmt.Errorf("people: storing a mobile number: %w", err)
	}
	return true, nil
}

// ListedStudent is a child of the school's lists on a day.
type ListedStudent struct {
	ID, FirstName, LastName string
	BirthDate               *time.Time
	ClassID, ClassName      string
	// SiteID is the site of her class ("" while the school has none), LevelID the level she has on the day ("" for none).
	SiteID, LevelID string
	Mobile          string
	// Email is the address the office keeps, AccountEmail the one of her own account.
	Email, AccountEmail string
	CoachName           string
}

// EnrolledStudents returns the children enrolled on the day, by last name.
func EnrolledStudents(ctx context.Context, db Querier, day time.Time) ([]ListedStudent, error) {
	rows, err := db.Query(ctx, `
		SELECT id, first_name, last_name, birth_date, class_id, class_name, site_id, level_id, mobile, email, account_email, coach_name
		FROM (SELECT s.student_id::text AS id, s.first_name, s.last_name, s.birth_date, c.class_id::text AS class_id, c.name AS class_name,
		             coalesce(coalesce(c.site_id, `+firstSite+`)::text, '') AS site_id,
		             coalesce(student_level_id(s.student_id, $1::date, $1::date)::text, '') AS level_id,
		             coalesce(s.mobile, '') AS mobile, coalesce(s.email::text, '') AS email, coalesce(u.email::text, '') AS account_email,
		             coalesce(co.first_name || ' ' || co.last_name, '') AS coach_name
		      FROM students s
		      JOIN student_enrollments e ON `+enrolledToday+`
		      JOIN classes c ON c.class_id = e.class_id
		      LEFT JOIN users u ON u.user_id = s.user_id
		      `+coachJoin+`) r
		ORDER BY `+byName, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: listing the children: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s ListedStudent, err error) {
		err = r.Scan(&s.ID, &s.FirstName, &s.LastName, &s.BirthDate, &s.ClassID, &s.ClassName, &s.SiteID, &s.LevelID, &s.Mobile, &s.Email,
			&s.AccountEmail, &s.CoachName)
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("people: listing the children: %w", err)
	}
	return out, nil
}

// ListedGuardian is a guardian of a child as the telephone list shows her.
type ListedGuardian struct {
	GuardianID, UserID, FirstName, LastName, Email string
	Custody                                        bool
	RoleID, Role                                   string
	// HouseholdID is "" for a guardian without an address.
	HouseholdID string
	Contact     Contact
}

// ListGuardians returns the guardians linked to the children on the day, by child, whatever their rights: by the place of their role in the
// school's list, those without a role last, then by name.
func ListGuardians(ctx context.Context, db Querier, day time.Time, studentIDs []string) (map[string][]ListedGuardian, error) {
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, g.user_id::text, u.first_name, u.last_name, u.email::text, sg.custody AND NOT sg.info_only,
		       coalesce(r.role_id::text, ''), coalesce(r.name, ''), coalesce(g.household_id::text, '')
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		LEFT JOIN guardian_roles gr ON gr.student_id = sg.student_id AND gr.guardian_id = sg.guardian_id LEFT JOIN contact_roles r ON r.role_id = gr.role_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date
		ORDER BY r.place NULLS LAST, u.first_name COLLATE "und-x-icu", u.last_name COLLATE "und-x-icu", g.guardian_id`,
		studentIDs, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: listing the guardians: %w", err)
	}
	out := map[string][]ListedGuardian{}
	var ids []string
	var student string
	var g ListedGuardian
	if _, err := pgx.ForEachRow(rows, []any{&student, &g.GuardianID, &g.UserID, &g.FirstName, &g.LastName, &g.Email, &g.Custody, &g.RoleID, &g.Role,
		&g.HouseholdID}, func() error {
		out[student] = append(out[student], g)
		ids = append(ids, g.GuardianID)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: listing the guardians: %w", err)
	}
	contacts, err := contactOf(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	for _, list := range out {
		for i := range list {
			list[i].Contact = contacts[list[i].GuardianID]
		}
	}
	return out, nil
}

// NotTo is somebody the school does not hand a child over to: a guardian, or a person without an account (GuardianID "").
type NotTo struct{ GuardianID, Name string }

// Is reports whether the guardian or a person with the name is meant. A name is compared without case and extra spaces, so a forbidden person
// whom somebody entered as an emergency contact is found too.
func (n NotTo) Is(guardianID, name string) bool {
	return (guardianID != "" && guardianID == n.GuardianID) || (name != "" && sameName(name, n.Name))
}

func sameName(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// NotToEach returns, by child, whom a pickup restriction that holds on one of the days names (REQ-CUST-SAFE-012), by name. The restricted person
// herself is never told: whoever answers a guardian asks RestrictedFor and GuardianRelations first.
func NotToEach(ctx context.Context, db Querier, days Days, studentIDs []string) (map[string][]NotTo, error) {
	from, to := days.args()
	rows, err := db.Query(ctx, `
		SELECT student_id::text, coalesce(guardian_id::text, ''), name FROM pickup_forbidden($1::uuid[], daterange($2::date, $3::date)) ORDER BY name, 2`,
		studentIDs, from, to)
	if err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	out := map[string][]NotTo{}
	var student string
	var n NotTo
	if _, err := pgx.ForEachRow(rows, []any{&student, &n.GuardianID, &n.Name}, func() error {
		out[student] = append(out[student], n)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	return out, nil
}

// OwnChildren are the children somebody of the staff reads about only as a guardian does, wherever a list shows them among others: those
// she is linked to today, whatever her rights, and those a pickup restriction keeps from her (REQ-CUST-SAFE-012).
func OwnChildren(ctx context.Context, db Querier, today time.Time, userID string) (map[string]bool, error) {
	r, err := GuardianRelations(ctx, db, today, userID)
	if err != nil {
		return nil, err
	}
	out, err := RestrictedFor(ctx, db, On(today), userID)
	if err != nil {
		return nil, err
	}
	for id := range r.Guardian {
		out[id] = true
	}
	return out, nil
}
