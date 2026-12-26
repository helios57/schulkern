package seed

// The check-in on the demo (REQ-CUST-SAFE-001, -002, -006): every level ticks, the parents of a missing child wait until somebody of the team or a school admin
// decides it, and the half-days of the last four weeks are finished, so the overview shows who was away and one child who is often late. The lists of today
// are open: whoever tries it ticks them.

import (
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

func (d *daily) checkIn() error {
	rolls := safety.NewRollCalls(d.run(safety.Name), onsite.NewHooks(&presence.Hooks{}), &duty.Hooks{}, nil)
	old, err := rolls.GetRollCallSettings(d.as(Karin), nil)
	if err != nil {
		return err
	}
	w := old.Settings
	w.School.Ticking, w.School.ParentsWait = true, true
	if _, err := rolls.SaveRollCallSettings(d.as(Karin), &safetyv1.SaveRollCallSettingsRequest{IdempotencyKey: d.key(), Settings: w}); err != nil {
		return err
	}
	_, err = d.tx.Exec(d.ctx, `
		WITH pupils AS (
			SELECT e.student_id, row_number() OVER (ORDER BY s.last_name, s.first_name, s.student_id) AS n, e.active_period
			FROM student_enrollments e JOIN students s USING (student_id) WHERE e.active_period @> $1::date),
		days AS (SELECT day::date AS day, row_number() OVER (ORDER BY day) AS k FROM school_days($1::date - 28, $1::date - 1) x (day))
		INSERT INTO roll_call_results (student_id, day, half, result)
		SELECT p.student_id, d.day, h.half, CASE
			WHEN p.n = 4 AND h.half = 1 AND d.k % 3 = 0 THEN 'LATE'
			WHEN (p.n * 7 + d.k) % 41 = 0 THEN 'REPORTED'
			WHEN (p.n * 11 + d.k * 2 + h.half) % 97 = 0 THEN 'LATE'
			WHEN (p.n * 5 + d.k + h.half) % 211 = 0 THEN 'UNREPORTED'
			ELSE 'PRESENT' END
		FROM pupils p CROSS JOIN days d CROSS JOIN (VALUES (1), (3)) h (half) WHERE p.active_period @> d.day
		ON CONFLICT DO NOTHING`, d.today)
	return err
}
