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
	// The site of an offering and that of a child are each worked out once.
	rows, err := db.Query(ctx, `
		WITH taken AS MATERIALIZED (
		    SELECT pl.student_id, en.offering_id FROM epochs ep JOIN epoch_plans pl ON pl.epoch_id = ep.epoch_id AND pl.student_id = ANY($2::uuid[])
		    JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status = 'CONFIRMED'
		    WHERE ep.active_period @> $1::date),
		offered AS MATERIALIZED (
		    SELECT o.offering_id, offering_site_id(o.grid_id, o.room_id) AS site, coalesce(o.starts_at, fw.starts_at) AS starts, coalesce(o.ends_at, lw.ends_at) AS ends
		    FROM (SELECT DISTINCT offering_id FROM taken) t JOIN module_offerings o ON o.offering_id = t.offering_id
		    LEFT JOIN time_windows fw ON fw.grid_id = o.grid_id AND fw.weekday = o.weekday AND fw.position = o.first_window
		    LEFT JOIN time_windows lw ON lw.grid_id = o.grid_id AND lw.weekday = o.weekday AND lw.position = o.last_window
		    WHERE o.status = 'RELEASED' AND o.weekday = extract(isodow FROM $1::date)),
		children AS MATERIALIZED (
		    SELECT t.student_id, student_site_id(t.student_id, $1::date) AS site FROM (SELECT DISTINCT taken.student_id FROM taken JOIN offered USING (offering_id)) t)
		SELECT t.student_id::text, o.site::text, to_char(o.starts, 'HH24:MI'), to_char(o.ends, 'HH24:MI')
		FROM taken t JOIN offered o ON o.offering_id = t.offering_id JOIN children c ON c.student_id = t.student_id
		WHERE o.site IS NOT NULL AND o.starts < o.ends AND o.site <> c.site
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
