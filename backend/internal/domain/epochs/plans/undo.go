package plans

// Several enrolments at once (REQ-CUST-ACAD-008; UJ-15.S63, E63, E64): RemoveEnrolments takes a set out of a plan and RestoreEnrolments
// undoes one removal or swap, each in one transaction, so the planner never has to put a plan together from single calls.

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

// undoMemory is what one action that takes enrolments out of a plan remembers for its undo (a removal). Its undo names the removal, never single enrolments, so nothing can come
// back that the same action did not take.
type undoMemory struct {
	id string
	// beside holds, by enrolment, the choices and self modules it overlapped before anything was taken out.
	beside map[string][]string
	// undoing: the replacement goes because its swap is undone; the workload is judged by the plan after the undo, so no warning.
	undoing bool
}

// newMemory reads what the undo of a removal compares with, before the first enrolment goes.
func newMemory(ctx context.Context, tx pgx.Tx, planID string) (*undoMemory, error) {
	active, err := readChoices(ctx, tx, planID, false)
	if err != nil {
		return nil, err
	}
	busy, err := selfBusy(ctx, tx, planID)
	if err != nil {
		return nil, err
	}
	rm := &undoMemory{beside: map[string][]string{}}
	for _, m := range active {
		for _, c := range slices.Concat(active, busy) {
			if c.id != m.id && c.takes(m) {
				rm.beside[m.id] = append(rm.beside[m.id], bareID(c))
			}
		}
	}
	return rm, tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&rm.id)
}

// bareID is the ID of a choice, of a self module without its prefix.
func bareID(c choice) string { return strings.TrimPrefix(c.id, "self:") }

// cancel ends an enrolment by a command of the plan and remembers it under the removal.
func (rm *undoMemory) cancel(ctx context.Context, tx pgx.Tx, now time.Time, by, enrolment, cause string) error {
	_, err := tx.Exec(ctx, `
		UPDATE enrolments en SET undo_id = $5::uuid, undo_by = $4::uuid, undo_version = en.row_version + 1,
		       undo_status = CASE WHEN en.status <> 'REJECTED' THEN en.status END, undo_beside = $6::uuid[], undo_instead = NULL,
		       undo_others = (SELECT count(*) FROM enrolments x WHERE x.offering_id = en.offering_id AND x.enrolment_id <> en.enrolment_id AND x.status = 'CONFIRMED' AND NOT x.trial),
		       undo_max = (SELECT coalesce(max_participants, 0) FROM module_offerings o WHERE o.offering_id = en.offering_id),
		       status = 'CANCELLED', cancelled_at = $2, cancel_reason = $3, updated_at = $2, row_version = en.row_version + 1
		WHERE en.enrolment_id = $1::uuid`, enrolment, now, cause, by, rm.id, append([]string{}, rm.beside[enrolment]...))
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
func (s *Service) takeOut(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, enrolments []string, rm *undoMemory) (*epochsv1.WithdrawResponse, error) {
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
		if err := s.withdrawIn(ctx, tx, now, p, who, staff, req, nil, rm, last); err != nil {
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
	var held *epochsv1.RemoveEnrolmentsResponse
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemoveEnrolments", out, func(tx pgx.Tx, now time.Time) error {
		held = nil
		student, _, err := actorOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		planID, _, err := lockSet(ctx, tx, student, ids)
		if err != nil {
			return err
		}
		rm, err := newMemory(ctx, tx, planID)
		if err != nil {
			return err
		}
		got, err := s.takeOut(ctx, tx, now, p, student, ids, rm)
		if errors.Is(err, errWarned) {
			held = &epochsv1.RemoveEnrolmentsResponse{Warnings: got.Warnings, TotalTenths: got.TotalTenths, MinTenths: got.MinTenths}
			return err
		}
		if err != nil {
			return err
		}
		out.Plan, out.RemovedEnrolmentIds, out.RemovalId = got.Plan, ids, rm.id
		// The coach's removal below the minimum is done and said (WORKLOAD_LOW), as by Withdraw.
		out.Warnings, out.TotalTenths, out.MinTenths = got.Warnings, got.TotalTenths, got.MinTenths
		return nil
	})
	if errors.Is(err, errWarned) {
		// Held back as a whole: what the transaction took out before the warning is there again.
		return held, nil
	}
	if err != nil {
		return nil, s.done("removing enrolments", err)
	}
	return out, nil
}

// errNothingBack ends a RestoreEnrolments that could restore nothing: what replaced the enrolments stays.
var errNothingBack = errors.New("plans: nothing could be restored")

// RestoreEnrolments undoes one removal or swap of the caller. The rule: a module comes back exactly as it was while nothing that matters to
// it changed since (nothing new beside it, the same places held by others); else it is a new pick of today, which the ordinary checks of
// Enrol decide, and the answer says what is different. So an undo never gives more than a pick would, nor less than what still holds.
func (s *Service) RestoreEnrolments(ctx context.Context, req *epochsv1.RestoreEnrolmentsRequest) (*epochsv1.RestoreEnrolmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetRemovalId()) {
		return nil, status.Error(codes.InvalidArgument, "removal_id")
	}
	out := &epochsv1.RestoreEnrolmentsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RestoreEnrolments", out, func(tx pgx.Tx, now time.Time) error {
		student, staff, err := actorOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		var ids []string
		var instead string
		if err := tx.QueryRow(ctx, `
			SELECT coalesce(array_agg(en.enrolment_id::text), '{}'), coalesce(max(en.undo_instead::text), '')
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			WHERE en.undo_id = $1::uuid AND en.undo_by = $2::uuid AND pl.student_id = $3::uuid AND en.status = 'CANCELLED'`,
			req.GetRemovalId(), p.UserID, student).Scan(&ids, &instead); err != nil {
			return err
		}
		if len(ids) == 0 {
			return status.Error(codes.NotFound, "removal")
		}
		all := ids
		if instead != "" {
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
		if instead != "" {
			var there bool
			// One that was rejected meanwhile holds nothing and its rejection stands; it does not keep the old ones out.
			if err := tx.QueryRow(ctx, `SELECT status NOT IN ('CANCELLED', 'REJECTED') FROM enrolments WHERE enrolment_id = $1::uuid`, instead).Scan(&there); err != nil {
				return err
			}
			if there {
				rm, err := newMemory(ctx, tx, planID)
				if err != nil {
					return err
				}
				rm.undoing = true
				if _, err := s.takeOut(ctx, tx, now, p, student, []string{instead}, rm); err != nil {
					return err
				}
			}
		}
		if err := s.bringBack(ctx, tx, now, p, staff, planID, student, req.GetRemovalId(), out); err != nil {
			return err
		}
		if !slices.ContainsFunc(out.Modules, func(m *epochsv1.RestoredModule) bool { return m.Back }) {
			return errNothingBack
		}
		out.Plan, err = planOf(ctx, tx, now, student, epochID)
		return err
	})
	if errors.Is(err, errNothingBack) {
		return &epochsv1.RestoreEnrolmentsResponse{Modules: out.GetModules()}, nil
	}
	if err != nil {
		return nil, s.done("restoring enrolments", err)
	}
	return out, nil
}

// gone is a removed enrolment with what its undo compares with today.
type gone struct {
	choice
	title       string
	warnings    []string
	trial       bool
	note        string
	alternative string
	position    int
	max         int // the maximum of today; 0 without one
	// was is the state the removal ended; others and wasMax are the places others held and the maximum then.
	was    string
	others int
	wasMax int
	beside []string
	// available: nobody changed the row since, it is young enough, and the student still sees the released offering.
	available bool
}

// bringBack restores the modules of a removal by the rule of RestoreEnrolments and lists each in the answer.
func (s *Service) bringBack(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, staff bool, planID, student, removalID string,
	out *epochsv1.RestoreEnrolmentsResponse) error {
	rows, err := tx.Query(ctx, `
		SELECT en.enrolment_id::text, en.offering_id::text, m.title || coalesce(' · ' || o.group_label, ''), en.warnings, en.trial, coalesce(en.student_note, ''),
		       coalesce(en.alternative_offering_id::text, ''), coalesce(en.draw_position, 0), coalesce(o.max_participants, 0),
		       coalesce(en.undo_status, ''), coalesce(en.undo_others, 0), coalesce(en.undo_max, 0), coalesce(en.undo_beside::text[], '{}'),
		       en.undo_status IS NOT NULL AND en.undo_version = en.row_version AND en.cancelled_at > $3
		         AND o.status = 'RELEASED' AND student_sees_offering($4::uuid, o.offering_id, $5::date)
		         AND NOT EXISTS (SELECT 1 FROM offering_series se WHERE se.series_id = o.series_id AND se.whole_year)
		FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		WHERE en.undo_id = $1::uuid AND en.undo_by = $2::uuid AND en.plan_id = $6::uuid AND en.status = 'CANCELLED'
		ORDER BY en.undo_status, en.enrolment_id FOR UPDATE OF en`,
		removalID, p.UserID, now.Add(-undoFor), student, catalog.Day(now).Format(time.DateOnly), planID)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*gone, error) {
		var g gone
		return &g, r.Scan(&g.id, &g.offeringID, &g.title, &g.warnings, &g.trial, &g.note, &g.alternative, &g.position, &g.max, &g.was, &g.others, &g.wasMax,
			&g.beside, &g.available)
	})
	if err != nil {
		return err
	}
	for _, g := range list {
		told := &epochsv1.RestoredModule{Title: g.title}
		out.Modules = append(out.Modules, told)
		if !g.available {
			continue
		}
		clash, err := newBeside(ctx, tx, planID, g)
		if err != nil {
			return err
		}
		same, err := s.placeHolds(ctx, tx, now, student, g)
		if err != nil {
			return err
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
		state := g.was
		if g.trial || (same && !clash) {
			err = s.asItWas(ctx, tx, now, p, staff, planID, student, g, clash)
		} else {
			state, err = s.pickAgain(ctx, tx, now, p, staff, student, g)
		}
		if err != nil {
			return err
		}
		told.Back, told.Status, told.Changed = true, enrolmentStatuses[state], clash || state != g.was
	}
	return nil
}

// newBeside tells whether the module now overlaps a choice or self module it did not overlap when it was removed.
func newBeside(ctx context.Context, tx pgx.Tx, planID string, g *gone) (bool, error) {
	me, err := choiceOf(ctx, tx, g.offeringID)
	if err != nil {
		return false, err
	}
	active, err := activeChoices(ctx, tx, planID)
	if err != nil {
		return false, err
	}
	busy, err := selfBusy(ctx, tx, planID)
	return slices.ContainsFunc(slices.Concat(active, busy), func(c choice) bool {
		return c.status != Rejected && c.status != Waitlisted && !slices.Contains(g.beside, bareID(c)) && c.takes(me)
	}), err
}

// placeHolds tells whether the place of a removed enrolment is what it was: no more others hold a place than then, under the same maximum;
// a request still waits for the draw; a position on the waitlist is still hers. A trial and a pending enrolment hold no place.
func (s *Service) placeHolds(ctx context.Context, tx pgx.Tx, now time.Time, student string, g *gone) (bool, error) {
	if g.trial || g.was == Pending || (g.max == 0 && g.wasMax == 0) {
		return true, nil
	}
	if g.max != g.wasMax {
		return false, nil
	}
	var others int
	var taken bool
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status = 'CONFIRMED' AND NOT trial), coalesce(bool_or(status = 'WAITLISTED' AND draw_position = $2), false)
		FROM enrolments WHERE offering_id = $1::uuid`, g.offeringID, g.position).Scan(&others, &taken); err != nil {
		return false, err
	}
	switch g.was {
	case Confirmed:
		return others <= g.others, nil
	case Waitlisted:
		return others == g.others && !taken, nil
	}
	state, _, err := afterDraw(ctx, tx, g.offeringID, student, g.max, now)
	return state == Requested, err
}

// asItWas puts a removed enrolment back unchanged. A trial takes effect whatever it meets, so a new clash is only added to its warnings.
func (s *Service) asItWas(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, staff bool, planID, student string, g *gone, clash bool) error {
	if clash && !slices.Contains(g.warnings, WarnClash) {
		g.warnings = append(g.warnings, WarnClash)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE enrolments SET status = $2, warnings = $3, alternative_offering_id = NULLIF($4, '')::uuid, cancelled_at = NULL, cancel_reason = NULL,
		       undo_id = NULL, undo_by = NULL, undo_version = NULL, undo_status = NULL, undo_beside = NULL, undo_others = NULL, undo_max = NULL,
		       undo_instead = NULL, updated_at = $5, row_version = row_version + 1 WHERE enrolment_id = $1::uuid`,
		g.id, g.was, append([]string{}, g.warnings...), g.alternative, now); err != nil {
		return err
	}
	if !staff {
		return s.changed(ctx, tx, p, now, planID, student, g.offeringID)
	}
	if err := s.touched(ctx, tx, now, student, g.offeringID); err != nil {
		return err
	}
	if g.trial {
		return s.onTrialDecided(ctx, tx, p, now, student, g.offeringID, outcomeTrialBack, false)
	}
	return s.onBehalf(ctx, tx, p, now, student, g.offeringID, nil, behalfEntry{pending: g.was == Pending})
}

// pickAgain picks a removed module anew, with the checks, notices and rights of Enrol, and takes nothing else out for it.
func (s *Service) pickAgain(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, staff bool, student string, g *gone) (string, error) {
	req := &epochsv1.EnrolRequest{StudentId: student, OfferingId: g.offeringID}
	if !staff {
		req.StudentNote, req.AlternativeOfferingId = g.note, g.alternative
	}
	if err := s.enrolOne(ctx, tx, now, p, req, &epochsv1.EnrolResponse{}, nil, true); err != nil {
		return "", err
	}
	var state string
	return state, tx.QueryRow(ctx, `SELECT status FROM enrolments WHERE enrolment_id = $1::uuid`, g.id).Scan(&state)
}
