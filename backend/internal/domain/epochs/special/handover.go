package special

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
)

// Handover is the people.Lifecycle of the special days (REQ-CUST-GOV-013): a teacher who leaves hands her offerings that take place after her last day to
// her successor, each by itself. As after any change of the teachers its families read on their page who holds it, without a notice; the two get the one of the
// exit.
type Handover struct{}

const unitSpecial = "special_offerings"

// Units lists her offerings of special days with a day after the last one.
func (Handover) Units(ctx context.Context, db people.Querier, userID string, lastDay time.Time) ([]people.HandoverUnit, error) {
	rows, err := db.Query(ctx, `
		SELECT $3::text, o.offering_id::text, '', '{}'::text[], true FROM special_offerings o JOIN special_offering_teachers t ON t.offering_id = o.offering_id
		WHERE t.user_id = $1::uuid AND EXISTS (SELECT 1 FROM special_offering_days x WHERE x.offering_id = o.offering_id AND x.day > $2::date)
		ORDER BY o.title COLLATE "und-x-icu", o.offering_id`, userID, lastDay.Format(time.DateOnly), unitSpecial)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[people.HandoverUnit])
}

// HandOver gives one of them to the successor; what it clashes with is another thing with her, so decisions that no longer fit go.
func (Handover) HandOver(ctx context.Context, tx pgx.Tx, now time.Time, h people.Handover, u people.HandoverUnit, batch *notify.Batch) error {
	o, d, err := lockOffering(ctx, tx, u.ID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `WITH gone AS (DELETE FROM special_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid)
		INSERT INTO special_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $3::uuid) ON CONFLICT DO NOTHING`, o.id, h.From, h.To.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE special_offerings SET row_version = row_version + 1 WHERE offering_id = $1::uuid`, o.id); err != nil {
		return err
	}
	if _, err := covers.Settle(ctx, tx, now, batch, d.covers()); err != nil {
		return err
	}
	return changed(ctx, tx, now, d)
}

var _ people.Lifecycle = Handover{}
