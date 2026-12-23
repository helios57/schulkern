package settings

import (
	"context"
	"fmt"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// placeUsed reports whether a member of the staff of today works at the site or on the level (column site_id or level_id of staff_places): without it she
// would see other dates. The dates of the school years that are over let go of it: they keep its name (school_date_places.gone), so an old date never
// stands in the way, and it never seems to have been for the whole school. A date of a year that is not over keeps the site or level (its foreign key).
func placeUsed(ctx context.Context, tx Querier, today time.Time, column, id string) (bool, error) {
	var used bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM staff_places p JOIN users u USING (user_id) WHERE p.`+column+` = $1::uuid AND roles_at(u.user_id, u.roles, $2) & $3 <> 0)`,
		id, today, int32(authz.StaffRoles)).Scan(&used); err != nil {
		return false, fmt.Errorf("settings: reading who works at a place: %w", err)
	}
	if used {
		return true, nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE school_date_places p SET site_id = NULL, level_id = NULL, gone = concat_ws(' · ',
		       (SELECT name FROM sites s WHERE s.site_id = p.site_id), (SELECT name FROM school_levels l WHERE l.level_id = p.level_id))
		FROM school_dates d JOIN academic_years y USING (academic_year_id)
		WHERE p.`+column+` = $1::uuid AND d.date_id = p.date_id AND upper(y.period) <= $2::date`, id, today.Format(time.DateOnly)); err != nil {
		return false, fmt.Errorf("settings: letting old dates go of a place: %w", err)
	}
	return false, nil
}
