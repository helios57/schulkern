package plans

// Several enrolments at once (REQ-CUST-ACAD-008; UJ-15.S63, E63, E64): RemoveEnrolments takes a set out of a plan and RestoreEnrolments
// brings back exactly what a removal or a swap took, each in one transaction, so the planner never has to put a plan together from single calls.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

const (
	// maxSet is the most enrolments of one call: a window never holds near as many.
	maxSet = 20
	// undoFor is how long a removal can be undone: the page that offers it is long gone after a day.
	undoFor = 24 * time.Hour
)

// cancelEnrolment ends an enrolment by a command of the plan and remembers the state it had for *Rückgängig*.
func cancelEnrolment(ctx context.Context, tx pgx.Tx, now time.Time, by, enrolment, cause string) error {
	_, err := tx.Exec(ctx, `
		UPDATE enrolments en SET undo_beside = ARRAY(
		           SELECT b.enrolment_id FROM enrolments b WHERE b.plan_id = en.plan_id AND b.status <> 'CANCELLED'
		           UNION SELECT sm.self_module_id FROM epoch_plans pl JOIN self_modules sm ON sm.student_id = pl.student_id AND sm.epoch_id = pl.epoch_id
		           WHERE pl.plan_id = en.plan_id AND sm.state = 'APPROVED'),
		       undo_status = CASE WHEN status <> 'REJECTED' THEN status END, undo_version = row_version + 1, undo_by = $4::uuid,
		       status = 'CANCELLED', cancelled_at = $2, cancel_reason = $3, updated_at = $2, row_version = row_version + 1
		WHERE enrolment_id = $1::uuid`, enrolment, now, cause, by)
	return err
}

// setOf checks the IDs of a call and leaves each once, in the order given.
func setOf(field string, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if !isUUID(id) {
			return nil, status.Error(codes.InvalidArgument, field)
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 || len(out) > maxSet {
		return nil, status.Error(codes.InvalidArgument, field)
	}
	return out, nil
}

// lockSet takes the plan and then the offerings of the enrolments, in the order of lock.go. All of them belong to one plan of the
// student; else NOT_FOUND "enrolment" (nothing of another student is locked).
func lockSet(ctx context.Context, tx pgx.Tx, student string, enrolments []string) (planID, epochID string, err error) {
	var plans, offerings []string
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(array_agg(DISTINCT pl.plan_id::text), '{}'), coalesce(array_agg(en.offering_id::text), '{}')
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE en.enrolment_id = ANY($1::uuid[]) AND pl.student_id = $2::uuid`, enrolments, student).Scan(&plans, &offerings); err != nil {
		return "", "", err
	}
	if len(plans) != 1 || len(offerings) != len(enrolments) {
		return "", "", status.Error(codes.NotFound, "enrolment")
	}
	if err := tx.QueryRow(ctx, `SELECT epoch_id::text FROM epoch_plans WHERE plan_id = $1::uuid FOR UPDATE`, plans[0]).Scan(&epochID); err != nil {
		return "", "", err
	}
	return plans[0], epochID, lockOfferings(ctx, tx, offerings...)
}

// takeOut removes the enrolments one by one with the rules of Withdraw; the first refusal or warning ends the whole set.
func (s *Service) takeOut(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, enrolments []string) (*epochsv1.WithdrawResponse, error) {
	var last *epochsv1.WithdrawResponse
	for _, id := range enrolments {
		req := &epochsv1.WithdrawRequest{StudentId: student, EnrolmentId: id}
		if err := wholeYearFirst(ctx, tx, now, p, student, id); err != nil {
			return nil, err
		}
		who, staff, err := s.withdrawActor(ctx, tx, now, p, req)
		if err != nil {
			return nil, err
		}
		last = &epochsv1.WithdrawResponse{}
		if err := s.withdrawIn(ctx, tx, now, p, who, staff, req, nil, last); err != nil {
			return last, err
		}
	}
	return last, nil
}

// RemoveEnrolments removes several enrolments of one plan in one transaction: all of them or none.
func (s *Service) RemoveEnrolments(ctx context.Context, req *epochsv1.RemoveEnrolmentsRequest) (*epochsv1.RemoveEnrolmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := setOf("enrolment_ids", req.GetEnrolmentIds())
	if err != nil {
		return nil, err
	}
	out := &epochsv1.RemoveEnrolmentsResponse{}
	var held []string
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemoveEnrolments", out, func(tx pgx.Tx, now time.Time) error {
		held = nil
		student, _, err := actorOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if _, _, err := lockSet(ctx, tx, student, ids); err != nil {
			return err
		}
		got, err := s.takeOut(ctx, tx, now, p, student, ids)
		if errors.Is(err, errWarned) {
			held = got.GetWarnings()
			return err
		}
		if err != nil {
			return err
		}
		out.Plan, out.RemovedEnrolmentIds = got.GetPlan(), ids
		return nil
	})
	if errors.Is(err, errWarned) {
		// Held back as a whole: what the transaction took out before the warning is there again.
		return &epochsv1.RemoveEnrolmentsResponse{Warnings: held}, nil
	}
	if err != nil {
		return nil, s.done("removing enrolments", err)
	}
	return out, nil
}

// errNothingBack ends a RestoreEnrolments that could restore nothing: what replaced the enrolments stays.
var errNothingBack = errors.New("plans: nothing could be restored")

// RestoreEnrolments undoes a removal or a swap: it takes out what replaced the enrolments and restores each as it was.
func (s *Service) RestoreEnrolments(ctx context.Context, req *epochsv1.RestoreEnrolmentsRequest) (*epochsv1.RestoreEnrolmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := setOf("enrolment_ids", req.GetEnrolmentIds())
	if err != nil {
		return nil, err
	}
	instead := req.GetInsteadEnrolmentId()
	if instead != "" && !isUUID(instead) {
		return nil, status.Error(codes.InvalidArgument, "instead_enrolment_id")
	}
	out := &epochsv1.RestoreEnrolmentsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RestoreEnrolments", out, func(tx pgx.Tx, now time.Time) error {
		student, staff, err := actorOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		all := ids
		if instead != "" && !slices.Contains(ids, instead) {
			all = append(slices.Clone(ids), instead)
		}
		planID, epochID, err := lockSet(ctx, tx, student, all)
		if err != nil {
			return err
		}
		if !staff {
			if err := notBound(ctx, tx, `SELECT state FROM epoch_plans WHERE plan_id = $1::uuid FOR UPDATE`, planID); err != nil {
				return err
			}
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
		// The old ones first: a removal that leaves a confirmed plan low is judged by the plan as it will be.
		if err := s.bringBack(ctx, tx, now, p, staff, planID, student, instead, ids, out); err != nil {
			return err
		}
		if len(out.RestoredEnrolmentIds) == 0 {
			return errNothingBack
		}
		if instead != "" {
			var there bool
			if err := tx.QueryRow(ctx, `SELECT status <> 'CANCELLED' FROM enrolments WHERE enrolment_id = $1::uuid`, instead).Scan(&there); err != nil {
				return err
			}
			if there {
				if _, err := s.takeOut(ctx, tx, now, p, student, []string{instead}); err != nil {
					return err
				}
			}
		}
		out.Plan, err = planOf(ctx, tx, now, student, epochID)
		return err
	})
	if errors.Is(err, errNothingBack) {
		return &epochsv1.RestoreEnrolmentsResponse{NotRestoredTitles: out.GetNotRestoredTitles()}, nil
	}
	if errors.Is(err, errWarned) {
		return nil, status.Error(codes.FailedPrecondition, "workload_low")
	}
	if err != nil {
		return nil, s.done("restoring enrolments", err)
	}
	return out, nil
}

// gone is a removed enrolment with what its restoring needs.
type gone struct {
	choice
	title     string
	was       string
	warnings  []string
	trial     bool
	max       int
	position  int
	available bool // the memory holds, it is the caller's and young enough, and the student still sees the released offering
	active    bool // it is in the plan already
	// beside are the enrolments and self modules that were in the plan with it: what it overlapped then it may overlap again.
	beside      []string
	alternative string
}

// bringBack restores the enrolments of the plan that still can be: the state, the note, the warnings and a decision as they were. Only a
// place that others hold by now is asked for again: a free one, else the end of the waitlist. One that would now overlap a choice
// made since then (but instead, which goes) stays out, because restored as it was it would hide the clash.
func (s *Service) bringBack(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, staff bool, planID, student, instead string, ids []string,
	out *epochsv1.RestoreEnrolmentsResponse) error {
	rows, err := tx.Query(ctx, `
		SELECT en.enrolment_id::text, en.offering_id::text, m.title || coalesce(' · ' || o.group_label, ''), coalesce(en.undo_status, ''), en.warnings, en.trial,
		       coalesce(o.max_participants, 0), coalesce(en.draw_position, 0), en.status <> 'CANCELLED',
		       coalesce(en.undo_beside::text[], '{}'), coalesce(en.alternative_offering_id::text, ''),
		       en.undo_status IS NOT NULL AND en.undo_version = en.row_version AND en.undo_by = $2::uuid AND en.cancelled_at > $3
		         AND o.status = 'RELEASED' AND student_sees_offering($4::uuid, o.offering_id, $5::date)
		         AND NOT EXISTS (SELECT 1 FROM offering_series se WHERE se.series_id = o.series_id AND se.whole_year)
		FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		WHERE en.enrolment_id = ANY($1::uuid[]) ORDER BY array_position($1::uuid[], en.enrolment_id) FOR UPDATE OF en`,
		ids, p.UserID, now.Add(-undoFor), student, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*gone, error) {
		var g gone
		return &g, r.Scan(&g.id, &g.offeringID, &g.title, &g.was, &g.warnings, &g.trial, &g.max, &g.position, &g.active, &g.beside, &g.alternative, &g.available)
	})
	if err != nil {
		return err
	}
	for _, g := range list {
		me, err := choiceOf(ctx, tx, g.offeringID)
		if err != nil {
			return err
		}
		me.id, me.offeringID = g.id, g.offeringID
		g.choice = me
	}
	active, err := activeChoices(ctx, tx, planID)
	if err != nil {
		return err
	}
	busy, err := selfBusy(ctx, tx, planID)
	if err != nil {
		return err
	}
	for _, g := range list {
		if g.active {
			out.RestoredEnrolmentIds = append(out.RestoredEnrolmentIds, g.id)
			continue
		}
		clashes := !g.trial && slices.ContainsFunc(slices.Concat(active, busy), func(c choice) bool {
			return c.id != instead && !slices.Contains(ids, c.id) && !slices.Contains(g.beside, strings.TrimPrefix(c.id, "self:")) &&
				c.status != Rejected && c.status != Waitlisted && c.takes(g.choice)
		})
		if !g.available || clashes {
			out.NotRestoredTitles = append(out.NotRestoredTitles, g.title)
			continue
		}
		state, position := g.was, g.position
		if !g.trial && state != Pending {
			if state, position, err = s.placeAgain(ctx, tx, now, student, g); err != nil {
				return err
			}
		}
		// An alternative that is released no more, or that she is in by now, is left out.
		if g.alternative != "" {
			switch err := checkAlternative(ctx, tx, catalog.Day(now), student, g.offeringID, g.alternative); {
			case status.Code(err) == codes.InvalidArgument:
				g.alternative = ""
			case err != nil:
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET alternative_offering_id = NULLIF($5, '')::uuid, status = $2, draw_position = NULLIF($3, 0), cancelled_at = NULL, cancel_reason = NULL, undo_status = NULL,
			       undo_version = NULL, undo_by = NULL, undo_beside = NULL, updated_at = $4, row_version = row_version + 1 WHERE enrolment_id = $1::uuid`,
			g.id, state, position, now, g.alternative); err != nil {
			return err
		}
		out.RestoredEnrolmentIds = append(out.RestoredEnrolmentIds, g.id)
		if !staff {
			err = s.changed(ctx, tx, p, now, planID, student, g.offeringID)
		} else if err = s.touched(ctx, tx, now, student, g.offeringID); err == nil {
			err = s.onBehalf(ctx, tx, p, now, student, g.offeringID, nil, behalfEntry{pending: state == Pending})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// placeAgain is the state of a restored enrolment that held or asked for a place. Without a maximum it is as it was; before the draw
// too (a place the office gave stays given). After the draw the place may have gone to the waitlist: a free one, else the old position
// on the waitlist, else its end.
func (s *Service) placeAgain(ctx context.Context, tx pgx.Tx, now time.Time, student string, g *gone) (string, int, error) {
	if g.max == 0 {
		return Confirmed, 0, nil
	}
	state, position, err := afterDraw(ctx, tx, g.offeringID, student, g.max, now)
	switch {
	case err != nil:
		return "", 0, err
	case state == Requested:
		return g.was, g.position, nil
	case state == Waitlisted && g.was == Waitlisted:
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED' AND draw_position = $2)`,
			g.offeringID, g.position).Scan(&taken); err != nil || !taken {
			return Waitlisted, g.position, err
		}
	}
	return state, position, nil
}
