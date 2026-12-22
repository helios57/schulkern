package plans

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
)

// Hours reads the plans that count the weekly hours of an offering, by name (offerings.Places; REQ-CUST-ACAD-088); none for a module that
// does not count in the evaluation, because its hours are in no total.
func (s *Service) Hours(ctx context.Context, tx pgx.Tx, now time.Time, offeringID string) ([]offerings.PlanHours, error) {
	rows, err := tx.Query(ctx, `
		SELECT st.student_id::text, st.first_name || ' ' || st.last_name, pl.epoch_id::text
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN students st ON st.student_id = pl.student_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id AND NOT m.excluded_from_evaluation
		WHERE en.offering_id = $1::uuid AND en.status IN ('REQUESTED', 'CONFIRMED') AND NOT en.trial
		ORDER BY st.last_name COLLATE "und-x-icu", st.first_name COLLATE "und-x-icu", st.student_id`, offeringID)
	if err != nil {
		return nil, err
	}
	var epoch string
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (offerings.PlanHours, error) {
		var h offerings.PlanHours
		return h, r.Scan(&h.Student, &h.Name, &epoch)
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		plan, err := planOf(ctx, tx, now, out[i].Student, epoch)
		if err != nil {
			return nil, err
		}
		_, lowest, err := bandsOf(ctx, tx, now, out[i].Student, epoch)
		if err != nil {
			return nil, err
		}
		out[i].Total, out[i].Target, out[i].Minimum = plan.TotalTenths, plan.TargetMinTenths, minimumOf(plan, lowest)
	}
	return out, nil
}
