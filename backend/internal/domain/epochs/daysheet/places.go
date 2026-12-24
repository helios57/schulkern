package daysheet

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/onsite"
)

// Places tells core at which other site a child has a module and from when to when (onsite.Places, slice 7B.3; REQ-CUST-SAFE-013): the confirmed
// enrolments of the epoch that holds the day, a trial included, in offerings with a fixed time. A module without one leaves her with her class.
type Places struct{}

// Elsewhere implements onsite.Places.
func (Places) Elsewhere(ctx context.Context, db onsite.Querier, day time.Time, students []string) ([]onsite.Elsewhere, error) {
	rows, err := db.Query(ctx, `
		SELECT x.student_id::text, x.site::text, to_char(x.starts, 'HH24:MI'), to_char(x.ends, 'HH24:MI') FROM (
		    SELECT pl.student_id, offering_site_id(o.grid_id, o.room_id) AS site, coalesce(o.starts_at, fw.starts_at) AS starts, coalesce(o.ends_at, lw.ends_at) AS ends
		    FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN epochs ep ON ep.epoch_id = pl.epoch_id
		    JOIN module_offerings o ON o.offering_id = en.offering_id
		    LEFT JOIN time_windows fw ON fw.grid_id = o.grid_id AND fw.weekday = o.weekday AND fw.position = o.first_window
		    LEFT JOIN time_windows lw ON lw.grid_id = o.grid_id AND lw.weekday = o.weekday AND lw.position = o.last_window
		    WHERE ep.active_period @> $1::date AND en.status = 'CONFIRMED' AND o.status = 'RELEASED' AND o.weekday = extract(isodow FROM $1::date)
		      AND pl.student_id = ANY($2::uuid[])) x
		WHERE x.site IS NOT NULL AND x.starts < x.ends AND x.site <> student_site_id(x.student_id, $1::date)
		ORDER BY 1, 3, 4, 2`, day.Format(time.DateOnly), students)
	if err != nil {
		return nil, fmt.Errorf("daysheet: reading who is at another site: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[onsite.Elsewhere])
	if err != nil {
		return nil, fmt.Errorf("daysheet: reading who is at another site: %w", err)
	}
	return out, nil
}
