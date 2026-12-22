package people

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Pickup restrictions (REQ-CUST-SAFE-012; DATA-MODEL §2): a person whom a court or the KESB forbids to collect a child is told nothing
// about where the child is or will be, and what she reports about the child waits for the office. Every notice and every read about bus,
// care, pickup and absences asks here.

// Days are the days from From on, up to To (exclusive); To zero: without an end.
type Days struct{ From, To time.Time }

// On is one day.
func On(day time.Time) Days { return Days{From: day, To: day.AddDate(0, 0, 1)} }

func (d Days) args() (from string, to any) {
	if !d.To.IsZero() {
		to = d.To.Format(time.DateOnly)
	}
	return d.From.Format(time.DateOnly), to
}

// RestrictedFor returns the children of the person whom a pickup restriction keeps from her on one of the days.
func RestrictedFor(ctx context.Context, db Querier, days Days, userID string) (map[string]bool, error) {
	out := map[string]bool{}
	from, to := days.args()
	rows, err := db.Query(ctx, `
		SELECT DISTINCT r.student_id::text FROM pickup_restrictions r WHERE pickup_restricted(r.student_id, $1::uuid, daterange($2::date, $3::date))`, userID, from, to)
	if err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	var id string
	if _, err := pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = true; return nil }); err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	return out, nil
}

// Informed is an account that is told about a student.
type Informed struct {
	UserID, Name string
	Custody      bool
}

// InformedGuardians are the guardians who may learn today where the student is on the days: with custody or the academic view, not linked
// for information only, and never one whom a pickup restriction names on one of these days, also one that begins later; by name.
func InformedGuardians(ctx context.Context, db Querier, today time.Time, days Days, studentID string) ([]Informed, error) {
	from, to := days.args()
	rows, err := db.Query(ctx, `
		SELECT g.user_id::text, u.first_name || ' ' || u.last_name, sg.custody
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.academic_view)
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($3::date, $4::date))
		ORDER BY u.first_name, u.last_name, g.user_id`, studentID, today.Format(time.DateOnly), from, to)
	if err != nil {
		return nil, fmt.Errorf("people: reading the guardians: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Informed])
	if err != nil {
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
