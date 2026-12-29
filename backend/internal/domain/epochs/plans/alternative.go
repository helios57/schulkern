package plans

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// What else is at the time of an offering (issue #429; UJ-02.S107): a released offering of the epoch on the same weekday whose real times
// overlap, which the student may see and is not in yet.

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// alternativesFor lists the offerings at the same time the student may be in instead: what she may enrol in after
// she gave this one up.
func alternativesFor(ctx context.Context, db querier, today time.Time, studentID, offeringID string) ([]*epochsv1.Alternative, error) {
	rows, err := db.Query(ctx, `
		SELECT a.offering_id::text, m.title || coalesce(' · ' || a.group_label, ''), coalesce((a.workload_ws * 10)::integer, 0),
		       coalesce(a.max_participants, 0)
		FROM module_offerings o
		LEFT JOIN time_windows ofw ON ofw.weekday = o.weekday AND ofw.grid_id = o.grid_id AND ofw.position = o.first_window
		LEFT JOIN time_windows olw ON olw.weekday = o.weekday AND olw.grid_id = o.grid_id AND olw.position = o.last_window
		JOIN module_offerings a ON a.epoch_id = o.epoch_id AND a.offering_id <> o.offering_id AND a.status = 'RELEASED' AND a.weekday = o.weekday
		LEFT JOIN time_windows afw ON afw.weekday = a.weekday AND afw.grid_id = a.grid_id AND afw.position = a.first_window
		LEFT JOIN time_windows alw ON alw.weekday = a.weekday AND alw.grid_id = a.grid_id AND alw.position = a.last_window
		JOIN modules m ON m.module_id = a.module_id
		WHERE o.offering_id = $1::uuid AND o.status = 'RELEASED'
		  AND coalesce(o.starts_at, ofw.starts_at) < coalesce(a.ends_at, alw.ends_at)
		  AND coalesce(a.starts_at, afw.starts_at) < coalesce(o.ends_at, olw.ends_at)
		  AND (a.personal_for_student_id IS NULL OR a.personal_for_student_id = $2::uuid)
		  AND student_sees_offering($2::uuid, a.offering_id, $3::date)
		  AND NOT EXISTS (SELECT 1 FROM enrolments x JOIN epoch_plans pl ON pl.plan_id = x.plan_id
		                  WHERE pl.student_id = $2::uuid AND x.offering_id = a.offering_id AND x.status <> 'CANCELLED')
		ORDER BY m.title, a.group_label, a.offering_id`, offeringID, studentID, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.Alternative, error) {
		var a epochsv1.Alternative
		return &a, r.Scan(&a.OfferingId, &a.Title, &a.WorkloadTenths, &a.MaxParticipants)
	})
}

// decided reports whether the places of a limited offering are settled: its draw has run, or its window
// has closed and nothing is left to draw (a limited offering that is not oversubscribed is confirmed
// without a draw run, ADR-27). Free places are then taken directly.
func decided(ctx context.Context, db querier, offeringID string, now time.Time) (bool, error) {
	var ran bool
	err := db.QueryRow(ctx, `SELECT `+offerings.SettledSQL("$1::uuid", "$2"), offeringID, now).Scan(&ran)
	return ran, err
}

// afterDraw is the state of a place asked for in a limited offering whose places are settled already
// (the draw has run, or the window was extended): a free place is CONFIRMED, a full offering WAITLISTED at
// the end of its list (the position is returned); before that the place is REQUESTED until the draw. The student is the one whose
// place it is.
func afterDraw(ctx context.Context, db querier, offeringID, student string, max int, now time.Time) (string, int, error) {
	ran, err := decided(ctx, db, offeringID, now)
	if err != nil {
		return "", 0, err
	}
	var confirmed, last int
	err = db.QueryRow(ctx, `
		SELECT places_taken($1::uuid, $2::uuid), waitlist_end($1::uuid, $2::uuid)`, offeringID, student).Scan(&confirmed, &last)
	switch {
	case err != nil:
		return "", 0, err
	case !ran:
		return Requested, 0, nil
	case confirmed < max:
		return Confirmed, 0, nil
	default:
		return Waitlisted, last + 1, nil
	}
}
