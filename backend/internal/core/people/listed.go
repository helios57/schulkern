package people

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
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
	CoachID, CoachName  string
}

// EnrolledStudents returns the children enrolled on the day, by last name.
func EnrolledStudents(ctx context.Context, db Querier, day time.Time) ([]ListedStudent, error) {
	return listed(ctx, db, `students s JOIN student_enrollments e ON `+enrolledToday, `$1::date`, day.Format(time.DateOnly))
}

// listed reads the children of the students s with their enrolment e, each on the day that the expression names.
func listed(ctx context.Context, db Querier, from, day string, args ...any) ([]ListedStudent, error) {
	rows, err := db.Query(ctx, `
		SELECT id, first_name, last_name, birth_date, class_id, class_name, site_id, level_id, mobile, email, account_email, coach_id, coach_name
		FROM (SELECT s.student_id::text AS id, s.first_name, s.last_name, s.birth_date, c.class_id::text AS class_id, c.name AS class_name,
		             coalesce(coalesce(c.site_id, `+firstSite+`)::text, '') AS site_id,
		             coalesce(student_level_id(s.student_id, `+day+`, `+day+`)::text, '') AS level_id,
		             coalesce(s.mobile, '') AS mobile, coalesce(s.email::text, '') AS email, coalesce(u.email::text, '') AS account_email,
		             coalesce(co.user_id::text, '') AS coach_id, coalesce(co.first_name || ' ' || co.last_name, '') AS coach_name
		      FROM `+from+`
		      JOIN classes c ON c.class_id = e.class_id
		      LEFT JOIN users u ON u.user_id = s.user_id
		      `+coachJoin+`) r
		ORDER BY `+byName, args...)
	if err != nil {
		return nil, fmt.Errorf("people: listing the children: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s ListedStudent, err error) {
		err = r.Scan(&s.ID, &s.FirstName, &s.LastName, &s.BirthDate, &s.ClassID, &s.ClassName, &s.SiteID, &s.LevelID, &s.Mobile, &s.Email,
			&s.AccountEmail, &s.CoachID, &s.CoachName)
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("people: listing the children: %w", err)
	}
	return out, nil
}

// ShortNames are the names of children as a list without last names shows them, by ID: the first name with the initial of the last name, or the
// whole last name where two children of a class would read the same.
func ShortNames(list []ListedStudent) map[string]string {
	short := func(s ListedStudent) string {
		for _, r := range s.LastName {
			return s.FirstName + " " + string(r) + "."
		}
		return s.FirstName
	}
	reads := map[[2]string]int{}
	for _, s := range list {
		reads[[2]string{s.ClassID, strings.ToLower(short(s))}]++
	}
	out := map[string]string{}
	for _, s := range list {
		out[s.ID] = short(s)
		if reads[[2]string{s.ClassID, strings.ToLower(short(s))}] > 1 {
			out[s.ID] = s.FirstName + " " + s.LastName
		}
	}
	return out
}

// Naturally compares two names with their numbers as numbers: "2. Klasse" before "10. Klasse".
func Naturally(a, b string) int {
	x, y := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	for len(x) > 0 && len(y) > 0 {
		n, m := digits(x), digits(y)
		if n > 0 && m > 0 {
			i, _ := strconv.Atoi(string(x[:n]))
			j, _ := strconv.Atoi(string(y[:m]))
			if c := cmp.Compare(i, j); c != 0 {
				return c
			}
			x, y = x[n:], y[m:]
			continue
		}
		if x[0] != y[0] {
			return cmp.Compare(x[0], y[0])
		}
		x, y = x[1:], y[1:]
	}
	return cmp.Compare(len(x), len(y))
}

// digits is how many digits the text starts with, at most nine at a time.
func digits(s []rune) int {
	n := 0
	for n < len(s) && n < 9 && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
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

// OwnChildren are the children somebody of the staff reads about only as a guardian does, wherever a list shows them among others: those
// she is linked to today, whatever her rights, and those a pickup restriction keeps from her, one that begins later from today on (REQ-CUST-SAFE-012).
// What a printed list says about whom she is not handed over to is another question: NotToEach on the day.
func OwnChildren(ctx context.Context, db Querier, today time.Time, userID string) (map[string]bool, error) {
	out := map[string]bool{}
	return out, ownPairs(ctx, db, today, false, []string{userID}, nil, func(student, _ string) { out[student] = true })
}

// KeptFrom is the same question from the side of the children: for each of them the accounts to whom she is an own child.
func KeptFrom(ctx context.Context, db Querier, today time.Time, students []string) (map[string]map[string]bool, error) {
	return keptFrom(ctx, db, today, false, students)
}

// KeptFromAhead is KeptFrom for what is prepared, where a child stands before she enters: an own child is also one whose guardian somebody is from a later
// day on, or whom the office has named with her entry by the address of the account (Entry; REQ-CUST-GOV-085).
func KeptFromAhead(ctx context.Context, db Querier, today time.Time, students []string) (map[string]map[string]bool, error) {
	return keptFrom(ctx, db, today, true, students)
}

func keptFrom(ctx context.Context, db Querier, today time.Time, ahead bool, students []string) (map[string]map[string]bool, error) {
	out := map[string]map[string]bool{}
	return out, ownPairs(ctx, db, today, ahead, nil, students, func(student, user string) {
		if out[student] == nil {
			out[student] = map[string]bool{}
		}
		out[student][user] = true
	})
}

// ownPairs goes through the children and the accounts that are linked to them today, or kept from them by a pickup restriction that holds then or
// begins later; nil asks for every account, or for every child. ahead: also those who will be linked (KeptFromAhead).
func ownPairs(ctx context.Context, db Querier, today time.Time, ahead bool, users, students []string, do func(student, user string)) error {
	rows, err := db.Query(ctx, `
		SELECT x.student_id::text, x.user_id::text FROM (
		    SELECT sg.student_id, g.user_id FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.valid_period && daterange($1::date, CASE WHEN NOT $4 THEN $1::date END, '[]')
		    UNION SELECT n.student_id, u.user_id FROM student_entries n JOIN users u ON u.email = n.guardian_email::citext WHERE $4
		    UNION SELECT r.student_id, r.user_id FROM pickup_restrictions r WHERE r.ended_at IS NULL AND r.valid_period && daterange($1::date, NULL)
		    UNION SELECT r.student_id, g.user_id FROM pickup_restrictions r JOIN guardians g USING (guardian_id) WHERE r.ended_at IS NULL AND r.valid_period && daterange($1::date, NULL)) x
		WHERE x.user_id IS NOT NULL AND ($2::uuid[] IS NULL OR x.user_id = ANY($2)) AND ($3::uuid[] IS NULL OR x.student_id = ANY($3))`,
		today.Format(time.DateOnly), users, students, ahead)
	if err != nil {
		return fmt.Errorf("people: reading whose own children they are: %w", err)
	}
	var student, user string
	if _, err := pgx.ForEachRow(rows, []any{&student, &user}, func() error { do(student, user); return nil }); err != nil {
		return fmt.Errorf("people: reading whose own children they are: %w", err)
	}
	return nil
}
