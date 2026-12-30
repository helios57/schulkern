package people

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Sorted is a name as a list sorts it: without case, accents and umlauts, so Élodie stands among the names with E.
func Sorted(name string) string { return plainLetters.Replace(strings.ToLower(name)) }

var plainLetters = strings.NewReplacer(foldings()...)

// Informed is an account that is told about a student.
type Informed struct {
	UserID, Name string
	Custody      bool
}

// InformedGuardians are the guardians who may learn today where the student is: with custody or the academic view, not linked for information only; by name.
func InformedGuardians(ctx context.Context, db Querier, today time.Time, studentID string) ([]Informed, error) {
	rows, err := db.Query(ctx, `
		SELECT g.user_id::text, u.first_name || ' ' || u.last_name, sg.custody
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.academic_view)
		ORDER BY u.first_name, u.last_name, g.user_id`, studentID, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the guardians: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Informed])
	if err != nil {
		return nil, fmt.Errorf("people: reading the guardians: %w", err)
	}
	return out, nil
}

// InformedCustodian is a guardian with custody who is told about a child; SignedIn says that her account is in use, so she reads it.
type InformedCustodian struct {
	UserID, Name string
	SignedIn     bool
}

// InformedCustodians are the guardians with custody of the children who hear of them from today on, by the child: WithCustody(InformedGuardians) for many at once.
func InformedCustodians(ctx context.Context, db Querier, today time.Time, students []string) (map[string][]InformedCustodian, error) {
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, g.user_id::text, u.first_name || ' ' || u.last_name, u.status = 'ACTIVE'
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND NOT sg.info_only AND sg.custody
		ORDER BY u.first_name, u.last_name, g.user_id`, students, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the guardians: %w", err)
	}
	out := map[string][]InformedCustodian{}
	var student string
	var c InformedCustodian
	if _, err := pgx.ForEachRow(rows, []any{&student, &c.UserID, &c.Name, &c.SignedIn}, func() error {
		out[student] = append(out[student], c)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the guardians: %w", err)
	}
	return out, nil
}

// WithCustody are the guardians of the list who have custody.
func WithCustody(list []Informed) []Informed {
	return slices.DeleteFunc(slices.Clone(list), func(g Informed) bool { return !g.Custody })
}

// UserIDs are the accounts of the list.
func UserIDs(list []Informed) []string {
	out := make([]string, 0, len(list))
	for _, g := range list {
		out = append(out, g.UserID)
	}
	return out
}
