package plans

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// ConvertTrial turns a trial enrolment into a regular one (slice 2B.8; UJ-15.S29; REQ-CUST-ACAD-021,
// DATA-MODEL §4, "Trial"): the flag is cleared and the normal rules run again as for a new pick (the
// module's rules, a clash, places, the enrolment window). Without a warning the enrolment is REQUESTED
// in a limited offering and CONFIRMED in an unlimited one, so it counts its WS from now on; with one
// it waits as PENDING. The student's own change while the window is open tells nobody (PROFILES §3);
// the lists of the coach and the teachers follow live.
func (s *Service) ConvertTrial(ctx context.Context, req *epochsv1.ConvertTrialRequest) (*epochsv1.ConvertTrialResponse, error) {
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
	out := &epochsv1.ConvertTrialResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ConvertTrial", out, func(tx pgx.Tx, now time.Time) error {
		student, err := studentOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		var planID, epochID, offeringID, moduleID, state string
		var trial bool
		var max int
		if err := lockForEnrolment(ctx, tx, req.GetEnrolmentId(), student); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			SELECT pl.plan_id::text, pl.epoch_id::text, en.offering_id::text, o.module_id::text, en.status, en.trial,
			       coalesce(o.max_participants, 0)
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			JOIN module_offerings o ON o.offering_id = en.offering_id
			WHERE en.enrolment_id = $1::uuid AND pl.student_id = $2::uuid AND en.status <> 'CANCELLED'
			FOR UPDATE OF en`, req.GetEnrolmentId(), student).Scan(&planID, &epochID, &offeringID, &moduleID, &state, &trial, &max)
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
		if !trial || (state != Pending && state != Confirmed) {
			return status.Error(codes.FailedPrecondition, "not_trial")
		}
		e, err := epochOf(ctx, tx, now, epochID)
		if err != nil {
			return err
		}
		closed, err := openWindow(e, now)
		if err != nil {
			return err
		}
		active, err := activeChoices(ctx, tx, planID)
		if err != nil {
			return err
		}
		me, err := choiceOf(ctx, tx, offeringID)
		if err != nil {
			return err
		}
		clash := false
		for _, m := range active {
			if m.id != req.GetEnrolmentId() && m.takes(me) && (m.status == Pending || m.status == Requested || m.status == Confirmed) {
				clash = true
			}
		}
		busy, err := selfBusy(ctx, tx, planID)
		if err != nil {
			return err
		}
		clash = clash || slices.ContainsFunc(busy, me.takes)
		rules, err := rulesFor(ctx, tx, student, moduleID, e, catalog.Day(now))
		if err != nil {
			return err
		}
		warnings := warningsOf(rules, clash, closed)
		next := stateOfPick(warnings, max)
		position := 0
		if next == Requested {
			if next, position, err = afterDraw(ctx, tx, offeringID, student, max, now); err != nil {
				return err
			}
		}
		alternative := ""
		if next == Requested || next == Waitlisted {
			if alternative = req.GetAlternativeOfferingId(); alternative != "" {
				if err := checkAlternative(ctx, tx, catalog.Day(now), student, offeringID, alternative); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET trial = false, status = $2, warnings = $3, alternative_offering_id = NULLIF($4, '')::uuid,
			       draw_position = NULLIF($5, 0), student_note = CASE WHEN $2 = 'PENDING' THEN student_note END,
			       decided_by = NULL, decided_at = NULL, decision_comment = NULL, updated_at = $6, row_version = row_version + 1
			WHERE enrolment_id = $1::uuid`, req.GetEnrolmentId(), next, append([]string{}, warnings...), alternative, position, now); err != nil {
			return err
		}
		if err := s.changed(ctx, tx, p, now, planID, student, offeringID); err != nil {
			return err
		}
		if out.Plan, err = planOf(ctx, tx, now, student, epochID); err != nil {
			return err
		}
		for _, en := range out.Plan.Enrolments {
			if en.Id == req.GetEnrolmentId() {
				out.Enrolment = en
			}
		}
		return nil
	})
	if err != nil {
		return nil, s.done("converting a trial", err)
	}
	return out, nil
}
