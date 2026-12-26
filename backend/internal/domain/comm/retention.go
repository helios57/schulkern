package comm

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/attending"
)

// yearOver is whether the school year of a day is over on the day $1: the latest one that had begun by then has ended.
func yearOver(day string) string {
	return `coalesce((SELECT upper(y.period) <= $1::date FROM released_years y WHERE lower(y.period) <= ` + day + ` ORDER BY lower(y.period) DESC LIMIT 1), false)`
}

const slotDay = `(lower(s.period) AT TIME ZONE 'Europe/Zurich')::date`

// Retention is the nightly maintenance of the conferences (REQ-CUST-COMM-027, DATA-MODEL §7): with the end of the school year goes what was written about them, the
// remarks of the parents, the internal ones and why a child was not invited. That a conference took place, when and with whom, its notes and the short talks stay while the child is at the
// school. A time somebody blocked goes when it is over.
func Retention(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	today := iso(dayOf(now))
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// The rounds, then the slots, each in the order of every other command: whoever books or looks at a round at this moment comes before or after.
		for _, sql := range []string{`SELECT 1 FROM conference_rounds ORDER BY round_id FOR UPDATE`, `SELECT 1 FROM conference_slots ORDER BY slot_id FOR UPDATE`} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		for _, sql := range []string{
			`UPDATE conference_bookings b SET note = NULL, cancel_message = NULL FROM conference_slots s
			 WHERE s.slot_id = b.slot_id AND (b.note IS NOT NULL OR b.cancel_message IS NOT NULL) AND ` + yearOver(slotDay),
			`UPDATE conference_round_students x SET remark = NULL, exclude_reason = NULL FROM conference_round_groups g
			 WHERE g.group_id = x.group_id AND (x.remark IS NOT NULL OR x.exclude_reason IS NOT NULL) AND ` + yearOver("g.day"),
			`DELETE FROM conference_answers a USING conference_series c WHERE c.series_id = a.series_id AND ` + yearOver("c.day"),
			`DELETE FROM conference_busy WHERE slot_id IS NULL AND (upper(period) AT TIME ZONE 'Europe/Zurich')::date < $1::date`,
		} {
			if _, err := tx.Exec(ctx, sql, today); err != nil {
				return err
			}
		}
		// A conference that is still to come waits for the look of the morning (followBooked), which ends it and tells everybody; the next night it goes.
		about, err := column(ctx, tx, `
			(SELECT student_id::text FROM conference_bookings UNION SELECT student_id::text FROM conference_round_students UNION SELECT student_id::text FROM conference_series_students
			 UNION SELECT student_id::text FROM conference_talks)
			EXCEPT SELECT b.student_id::text FROM conference_bookings b JOIN conference_slots s USING (slot_id) WHERE b.status = 'CONFIRMED' AND upper(s.period) > $1`, now)
		if err != nil || len(about) == 0 {
			return err
		}
		_, left, err := attending.At(ctx, tx, dayOf(now), about...)
		if err != nil || len(left) == 0 {
			return err
		}
		gone := slices.DeleteFunc(about, func(id string) bool { _, ok := left[id]; return !ok })
		for _, sql := range []string{
			`DELETE FROM conference_bookings WHERE student_id = ANY($1::uuid[])`, // with their notes
			`DELETE FROM conference_talks WHERE student_id = ANY($1::uuid[])`,
			`DELETE FROM conference_series c WHERE c.group_id IS NOT NULL AND EXISTS (SELECT 1 FROM conference_series_students x WHERE x.series_id = c.series_id AND x.student_id = ANY($1::uuid[]))`,
			`DELETE FROM conference_series_students WHERE student_id = ANY($1::uuid[])`,
			`DELETE FROM conference_round_students WHERE student_id = ANY($1::uuid[])`,
		} {
			if _, err := tx.Exec(ctx, sql, gone); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("comm: retention: %w", err)
	}
	return nil
}
