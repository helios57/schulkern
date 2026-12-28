package onsite

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// What the view *Team* of the day sheet reads of the staff plan (REQ-CUST-GOV-100). What is entered on that view changes nothing here.

// Planned are the people who have a week in the staff plan on the day, by Person.ID: of everybody else nobody knows when she works.
func Planned(ctx context.Context, db Querier, day time.Time) (map[string]bool, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT coalesce(m.user_id, m.member_id)::text FROM staff_members m JOIN staff_plan_parts x USING (member_id)
		WHERE x.valid_from = (SELECT max(p.valid_from) FROM staff_plans p WHERE p.member_id = m.member_id AND p.valid_from <= $1::date)`, day)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading who has a week: %w", err)
	}
	out := map[string]bool{}
	var id string
	if err := each(rows, []any{&id}, func() { out[id] = true }); err != nil {
		return nil, fmt.Errorf("onsite: reading who has a week: %w", err)
	}
	return out, nil
}

// Stays are her times of the day, without those of an absence.
func (a Adult) Stays(day time.Time, p settings.SchoolDay) []Stay { return grownup(a, day, p).Stays }

// Member finds somebody who can be planned for a change of a feature, and gives a member of the staff her row in the plan at her first entry; NOT_FOUND
// "person" for nobody.
func Member(ctx context.Context, tx pgx.Tx, id string, now time.Time) (Person, error) {
	return lock(ctx, tx, id, now)
}
