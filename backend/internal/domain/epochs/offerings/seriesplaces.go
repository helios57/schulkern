package offerings

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// The places of a whole-year series (slice 2D.24; REQ-CUST-ACAD-047; UJ-15.S43, UJ-14.E28; ADR-27): one maximum for every
// offering of it, and one draw for the series, which the draw job of plans runs at the close of the earliest enrolment window of
// its epochs after the series got the maximum (offering_series.max_set_at); settled_at tells that its places are settled.

// setSeriesMax writes the maximum (0 for none) to every offering of the series that has another one and keeps the series' own
// bookkeeping: a series that gets its maximum is settled at once when no enrolment window of its epochs is still to close, else its
// draw is due; a series that loses it forgets both, and its draw run goes (the enrolments keep their state). reset starts the
// bookkeeping again for a series that is marked just now. It returns the offerings it wrote.
func setSeriesMax(ctx context.Context, tx pgx.Tx, now time.Time, seriesID string, max int32, reset bool) ([]string, error) {
	// Lock order of every series command and of the draw job: the offerings by ID, then the series row.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM module_offerings WHERE series_id = $1::uuid ORDER BY offering_id FOR UPDATE`, seriesID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		UPDATE module_offerings SET max_participants = NULLIF($3::integer, 0), updated_at = $2, row_version = row_version + 1
		WHERE series_id = $1::uuid AND max_participants IS DISTINCT FROM NULLIF($3::integer, 0) RETURNING offering_id::text`, seriesID, now, max)
	if err != nil {
		return nil, err
	}
	wrote, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	// A series without a maximum, or one whose draw is still to come, keeps no priority from before.
	if _, err := tx.Exec(ctx, `UPDATE module_offerings SET settled_priority = NULL WHERE series_id = $1::uuid AND settled_priority IS NOT NULL
		AND ($2 OR $3 OR (SELECT s.max_set_at IS NULL FROM offering_series s WHERE s.series_id = $1::uuid))`, seriesID, max == 0, reset); err != nil {
		return nil, err
	}
	if max == 0 {
		if _, err := tx.Exec(ctx, `UPDATE offering_series SET max_set_at = NULL, settled_at = NULL, updated_at = $2 WHERE series_id = $1::uuid`, seriesID, now); err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `DELETE FROM draw_runs WHERE series_id = $1::uuid`, seriesID)
		return wrote, err
	}
	// A series that has its maximum already keeps its draw (its due epoch and its places); a new maximum value changes neither.
	_, err = tx.Exec(ctx, `
		UPDATE offering_series s SET max_set_at = $2, updated_at = $2,
		       settled_at = CASE WHEN EXISTS (SELECT 1 FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
		                                     WHERE o.series_id = s.series_id AND (upper(e.enrolment_window) IS NULL OR upper(e.enrolment_window) > $2))
		                         THEN NULL ELSE $2 END
		WHERE s.series_id = $1::uuid AND ($3 OR s.max_set_at IS NULL)`, seriesID, now, reset)
	return wrote, err
}

// seriesConfirmed is the most confirmed students (not trials) any offering of the series holds: a maximum below it is a capacity
// override as for an offering alone.
func seriesConfirmed(ctx context.Context, db querier, seriesID string, without []string) (n int, err error) {
	err = db.QueryRow(ctx, `
		SELECT coalesce(max(c), 0)::integer FROM (
		    SELECT count(*) FILTER (WHERE en.status = 'CONFIRMED' AND NOT en.trial AND pl.student_id <> ALL($2::uuid[])) AS c
		    FROM module_offerings o LEFT JOIN enrolments en ON en.offering_id = o.offering_id LEFT JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		    WHERE o.series_id = $1::uuid GROUP BY o.offering_id) x`, seriesID, append([]string{}, without...)).Scan(&n)
	return n, err
}

// redraw queues the draw of the epoch again, due now, for each of the offerings that has requests waiting for a draw whose
// window has closed: an offering that left a whole-year series before its draw is drawn with its own epoch (REQ-CUST-ACAD-047).
func redraw(ctx context.Context, tx pgx.Tx, now time.Time, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT o.epoch_id::text FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE o.offering_id = ANY($1::uuid[]) AND o.status = 'RELEASED' AND o.max_participants > 0 AND upper(e.enrolment_window) <= $2
		  AND EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = o.offering_id AND en.status = 'REQUESTED')
		ORDER BY 1`, ids, now)
	if err != nil {
		return err
	}
	epochs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range epochs {
		e, err := catalog.Get(ctx, tx, id)
		if err != nil {
			return err
		}
		_, closes := e.Window()
		if err := catalog.ScheduleDrawNow(ctx, tx, now, id, closes); err != nil {
			return err
		}
	}
	return nil
}

// announce tells open clients of each offering that its series or places changed (the school admin's view reads drafts too).
func announce(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, ids []string) error {
	view := p
	view.Roles |= authz.RoleSchoolAdmin
	done := map[string]bool{}
	for _, id := range ids {
		if done[id] {
			continue
		}
		done[id] = true
		o, err := one(ctx, tx, view, now, id)
		if err != nil {
			return err
		}
		if err := changed(ctx, tx, now, o.offering); err != nil {
			return err
		}
	}
	return nil
}
