package onsite

import (
	"context"
	"fmt"
	"time"
)

// PlannedAt is a site and a level where somebody works; no level is the whole site.
type PlannedAt struct{ SiteID, LevelID string }

// PlacesOf are the places of the week that holds for an account on the day (REQ-CUST-GOV-055). It answers to whose team she belongs, so it reads the week
// alone, which only the office enters: a single day she may enter herself.
func PlacesOf(ctx context.Context, db Querier, day time.Time, userID string) ([]PlannedAt, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT coalesce(coalesce(x.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, ''), coalesce(x.level_id::text, '')
		FROM staff_members m JOIN staff_plan_parts x USING (member_id)
		WHERE m.user_id = $1::uuid AND x.valid_from = (SELECT max(p.valid_from) FROM staff_plans p WHERE p.member_id = m.member_id AND p.valid_from <= $2::date)`,
		userID, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("onsite: reading where somebody is planned: %w", err)
	}
	var out []PlannedAt
	var x PlannedAt
	if err := each(rows, []any{&x.SiteID, &x.LevelID}, func() { out = append(out, x) }); err != nil {
		return nil, fmt.Errorf("onsite: reading where somebody is planned: %w", err)
	}
	return out, nil
}
