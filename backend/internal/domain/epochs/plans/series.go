package plans

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// EnrolSeries enrols the student in the offerings of the series of an offering from an epoch on (slice 2D.22; REQ-CUST-ACAD-046;
// UJ-15.S41; ADR-27): one Enrol per epoch in the order of the epochs, each under the rules of its own epoch, in one
// transaction, so one refusal ends the whole action. A plan the coach confirmed refuses it for the student and her guardians
// before anything else, whichever of the epochs it is.
func (s *Service) EnrolSeries(ctx context.Context, req *epochsv1.EnrolSeriesRequest) (*epochsv1.EnrolSeriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	if req.GetFromEpochNumber() < 1 {
		return nil, status.Error(codes.InvalidArgument, "from_epoch_number")
	}
	out := &epochsv1.EnrolSeriesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "EnrolSeries", out, func(tx pgx.Tx, now time.Time) error {
		student, staff, err := actorOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		day := catalog.Day(now).Format(time.DateOnly)
		var seriesID string
		if err := tx.QueryRow(ctx, `
			SELECT coalesce(series_id::text, '') FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'
			  AND (personal_for_student_id IS NULL OR personal_for_student_id = $2::uuid)
			  AND student_sees_offering($2::uuid, offering_id, $3::date)`, req.GetOfferingId(), student, day).Scan(&seriesID); errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "offering")
		} else if err != nil {
			return err
		}
		if seriesID == "" {
			return status.Error(codes.InvalidArgument, "series")
		}
		// The offerings of the series the student sees from the epoch on, by epoch.
		rows, err := tx.Query(ctx, `
			SELECT o.offering_id::text, o.epoch_id::text, e.number::integer
			FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
			WHERE o.series_id = $1::uuid AND o.status = 'RELEASED' AND e.number >= $4
			  AND (o.personal_for_student_id IS NULL OR o.personal_for_student_id = $2::uuid)
			  AND student_sees_offering($2::uuid, o.offering_id, $3::date)
			ORDER BY e.number`, seriesID, student, day, req.GetFromEpochNumber())
		if err != nil {
			return err
		}
		type pick struct {
			offering, epoch string
			number          int32
		}
		picks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m pick, err error) {
			err = r.Scan(&m.offering, &m.epoch, &m.number)
			return m, err
		})
		if err != nil {
			return err
		}
		if len(picks) == 0 {
			return status.Error(codes.InvalidArgument, "from_epoch_number")
		}
		// A confirmed plan is binding for the student and her guardians (slice 2D.6): the plans are locked in the order of the
		// epochs, and the first confirmed one refuses the whole action before any other answer.
		if !staff {
			for _, m := range picks {
				if err := notBound(ctx, tx, `SELECT state FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid FOR UPDATE`, student, m.epoch); err != nil {
					return err
				}
			}
		}
		for _, m := range picks {
			one := &epochsv1.EnrolResponse{}
			if err := s.enrolIn(ctx, tx, now, p, &epochsv1.EnrolRequest{StudentId: req.GetStudentId(), OfferingId: m.offering}, one); err != nil {
				return err
			}
			out.Enrolments = append(out.Enrolments, one.Enrolment)
			out.EpochNumbers = append(out.EpochNumbers, m.number)
		}
		return nil
	})
	if err != nil {
		return nil, s.done("enrolling in a series", err)
	}
	return out, nil
}
