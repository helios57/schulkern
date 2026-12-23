package plans

import (
	"context"
	"errors"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The alternative of a place asked for (slice 2B.5; UJ-15.S10, E4): the offering the draw moves a
// student to when it leaves her on the waitlist. It stands in for the same time: a released offering of
// the epoch on the same weekday whose real times overlap, which the student may see and is not in yet.

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// alternativesFor lists the offerings at the same time the student may be in instead. For a limited offering they are what she may name
// for the draw; after she gave an offering up, what she may enrol in for it (issue #429).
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
		  AND NOT EXISTS (SELECT 1 FROM offering_series s WHERE s.series_id = a.series_id AND s.whole_year)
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

// checkAlternative is INVALID_ARGUMENT unless the offering is one of the alternatives of the other, a limited one: without a maximum
// there is no draw to name one for.
func checkAlternative(ctx context.Context, db querier, today time.Time, studentID, offeringID, alternative string) error {
	if !isUUID(alternative) {
		return status.Error(codes.InvalidArgument, "alternative_offering_id")
	}
	list, err := alternativesFor(ctx, db, today, studentID, offeringID)
	if err != nil {
		return err
	}
	var limited bool
	if err := db.QueryRow(ctx, `SELECT coalesce(max_participants, 0) > 0 FROM module_offerings WHERE offering_id = $1::uuid`, offeringID).Scan(&limited); err != nil {
		return err
	}
	if !limited || !slices.ContainsFunc(list, func(a *epochsv1.Alternative) bool { return a.OfferingId == alternative }) {
		return status.Error(codes.InvalidArgument, "alternative_offering_id")
	}
	return nil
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
// place it is: a whole-year series does not count her own places against her.
func afterDraw(ctx context.Context, db querier, offeringID, student string, max int, now time.Time) (string, int, error) {
	// Before anybody stands on its waitlist an offering keeps who has priority there.
	if _, err := offerings.SettlePriority(ctx, db, now, offeringID); err != nil {
		return "", 0, err
	}
	// The places of an offering of a whole-year series with a maximum are the series' places (slice 2D.24).
	if id, err := limitedSeries(ctx, db, offeringID); err != nil || id != "" {
		if err != nil {
			return "", 0, err
		}
		return afterDrawSeries(ctx, db, now, id, student)
	}
	ran, err := decided(ctx, db, offeringID, now)
	if err != nil {
		return "", 0, err
	}
	var confirmed, last int
	err = db.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND NOT trial)::integer,
		       coalesce((SELECT max(draw_position) FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED'), 0)`,
		offeringID).Scan(&confirmed, &last)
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

// SetAlternative names, changes or clears the alternative of a REQUESTED enrolment inside the window.
func (s *Service) SetAlternative(ctx context.Context, req *epochsv1.SetAlternativeRequest) (*epochsv1.SetAlternativeResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetEnrolmentId()) {
		return nil, status.Error(codes.InvalidArgument, "enrolment_id")
	}
	if a := req.GetAlternativeOfferingId(); a != "" && !isUUID(a) {
		return nil, status.Error(codes.InvalidArgument, "alternative_offering_id")
	}
	out := &epochsv1.SetAlternativeResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetAlternative", out, func(tx pgx.Tx, now time.Time) error {
		student, err := studentOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		var planID, epochID, offeringID, state string
		if err := lockForEnrolment(ctx, tx, req.GetEnrolmentId(), student); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			SELECT pl.plan_id::text, pl.epoch_id::text, en.offering_id::text, en.status FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			WHERE en.enrolment_id = $1::uuid AND pl.student_id = $2::uuid AND en.status <> 'CANCELLED' FOR UPDATE OF en`,
			req.GetEnrolmentId(), student).Scan(&planID, &epochID, &offeringID, &state)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "enrolment")
		}
		if err != nil {
			return err
		}
		// A confirmed plan is binding: this answer comes before every other business refusal (slice 2D.6).
		if err := notBound(ctx, tx, `SELECT state FROM epoch_plans WHERE plan_id = $1::uuid FOR UPDATE`, planID); err != nil {
			return err
		}
		if err := refuseWholeYear(ctx, tx, offeringID); err != nil {
			return err
		}
		if state != Requested {
			return status.Error(codes.FailedPrecondition, "not_requested")
		}
		e, err := epochOf(ctx, tx, now, epochID)
		if err != nil {
			return err
		}
		if closed, err := openWindow(e, now); err != nil {
			return err
		} else if closed {
			return status.Error(codes.FailedPrecondition, "window_closed")
		}
		if a := req.GetAlternativeOfferingId(); a != "" {
			if err := checkAlternative(ctx, tx, catalog.Day(now), student, offeringID, a); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET alternative_offering_id = NULLIF($2, '')::uuid, updated_at = $3, row_version = row_version + 1
			WHERE enrolment_id = $1::uuid`, req.GetEnrolmentId(), req.GetAlternativeOfferingId(), now); err != nil {
			return err
		}
		if err := s.changed(ctx, tx, p, now, planID, student); err != nil {
			return err
		}
		out.Plan, err = s.answer(ctx, tx, now, p.UserID, student, epochID)
		return err
	})
	if err != nil {
		return nil, s.done("naming the alternative", err)
	}
	return out, nil
}
