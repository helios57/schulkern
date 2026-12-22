package plans

// The past of a time window whose start or end changes (REQ-CUST-ACAD-006, REQ-CUST-ACAD-054): an appointment reads the time of its
// window, so what has taken place must stop reading it.

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// KeepPast gives the ended appointments of each window its old time as their own. One that still takes place follows the window from
// its next day on (today's included); when it has begun, its weeks before go on as a copy that ends the day before, with the old time.
func (CoachingEffects) KeepPast(ctx context.Context, tx settings.Querier, old []settings.OldTime, now time.Time) error {
	today := catalog.Day(now)
	day := today.Format(time.DateOnly)
	ids := make([]string, len(old))
	for i, w := range old {
		ids[i] = w.WindowID
	}
	// The appointments that still take place, in the order a coach move locks them.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM coaching_appointments a WHERE a.window_id = ANY($2::uuid[]) AND `+running+` ORDER BY a.appointment_id FOR UPDATE`, day, ids); err != nil {
		return err
	}
	for _, w := range old {
		if _, err := tx.Exec(ctx, `
			UPDATE coaching_appointments a SET window_id = NULL, starts_at = $3::time, ends_at = $4::time
			WHERE a.window_id = $2::uuid AND NOT (`+running+`)`, day, w.WindowID, w.Start, w.End); err != nil {
			return err
		}
		list, err := loadAppts(ctx, tx, running+` AND a.window_id = $2::uuid`, true, day, w.WindowID)
		if err != nil {
			return err
		}
		for _, a := range list {
			next := a.from(today).first
			if !next.After(a.first) {
				continue // not begun, or today is its first day
			}
			past, err := splitOff(ctx, tx, now, a, a.students, next)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE coaching_appointments SET window_id = NULL, starts_at = $2::time, ends_at = $3::time WHERE appointment_id = $1::uuid`,
				past, w.Start, w.End); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE coaching_appointments SET first_day = $2, updated_at = $3, row_version = $4 WHERE appointment_id = $1::uuid`,
				a.id, next, now, now.UnixMicro()); err != nil {
				return err
			}
		}
	}
	return nil
}
