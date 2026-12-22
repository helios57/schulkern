package daysheet

import (
	"context"
	"fmt"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/duty"
)

// Teaching tells core whom a teacher teaches (duty.Teaching, slice 6A.1; REQ-CUST-GOV-004): the students confirmed in one of her offerings of the
// epoch that holds the day, a trial included. With it every teacher of a student sees the student's allergies.
type Teaching struct{}

// Teaches implements duty.Teaching.
func (Teaching) Teaches(ctx context.Context, db duty.Querier, day time.Time, userID, studentID string) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN epochs ep ON ep.epoch_id = pl.epoch_id
			JOIN module_offering_teachers t ON t.offering_id = en.offering_id
			WHERE ep.active_period @> $1::date AND en.status = 'CONFIRMED' AND t.user_id = $2::uuid AND pl.student_id = $3::uuid)`,
		day.Format(time.DateOnly), userID, studentID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("daysheet: reading whom a teacher teaches: %w", err)
	}
	return ok, nil
}
