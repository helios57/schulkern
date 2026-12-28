package plans

// Several enrolments at once (REQ-CUST-ACAD-008; UJ-15.S63, E63, E64): RemoveEnrolments takes a set out of a plan and RestoreEnrolments
// undoes one removal or swap, each in one transaction, so the planner never has to put a plan together from single calls.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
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

// undoMemory is what one action that takes enrolments out of a plan remembers for its undo (a removal). The undo names the removal, never
// single enrolments, so nothing can come back that the same action did not take.
type undoMemory struct {
	id string
	// reasons are, by enrolment, the causes that stood against it and were allowed, and slots its day, time and room, before anything went.
	reasons map[string]causes
	slots   map[string]string
	// undoing: the replacement goes because its swap is undone; the workload is judged by the plan after the undo, so no warning.
	undoing bool
}

// newMemory reads what the undo of a removal compares with, before the first enrolment goes.
func newMemory(ctx context.Context, tx pgx.Tx, now time.Time, student, planID string, enrolments ...string) (*undoMemory, error) {
	plan, err := planChoices(ctx, tx, planID)
	if err != nil {
		return nil, err
	}
	rm := &undoMemory{reasons: map[string]causes{}, slots: map[string]string{}}
	for _, m := range plan {
		if !slices.Contains(enrolments, m.id) {
			continue
		}
		if rm.reasons[m.id], err = causesNow(ctx, tx, now, student, m.offeringID, plan, false); err != nil {
			return nil, err
		}
		if m.status == Confirmed && !m.trial {
			over, _, err := placesOver(ctx, tx, m.offeringID, m.id, 0)
			if err != nil {
				return nil, err
			}
			// Only an exception of her own for the maximum puts her over it: somebody else's gives her nothing, nor does one for a clash.
			var hers bool
			if err := tx.QueryRow(ctx, `SELECT override_reason IS NOT NULL AND $2 = ANY(warnings) FROM enrolments WHERE enrolment_id = $1::uuid`, m.id, WarnCapacity).Scan(&hers); err != nil {
				return nil, err
			}
			if hers && over > 0 {
				rm.reasons[m.id][causeCapacity] = over
			}
		}
		if rm.slots[m.id], err = slotOf(ctx, tx, m.offeringID); err != nil {
			return nil, err
		}
	}
	return rm, tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&rm.id)
}

// placesOver is how many places over the maximum the offering would be with one more confirmed student (0 or less: the place is free, or there
// is no maximum), leaving the enrolment out, and whether somebody else has the position on its waitlist.
func placesOver(ctx context.Context, tx pgx.Tx, offeringID, enrolment string, position int) (over int, taken bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT CASE WHEN o.max_participants IS NULL THEN 0
		            ELSE places_taken(o.offering_id, (SELECT pl.student_id FROM enrolments me JOIN epoch_plans pl ON pl.plan_id = me.plan_id WHERE me.enrolment_id = $2::uuid))
		                 + 1 - o.max_participants END,
		       EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = o.offering_id AND en.enrolment_id <> $2::uuid AND en.status = 'WAITLISTED' AND en.draw_position = $3)
		FROM module_offerings o WHERE o.offering_id = $1::uuid`, offeringID, enrolment, position).Scan(&over, &taken)
	return over, taken, err
}

// rankSQL is the place on the waitlist of the enrolment en as every screen shows it, counted from 1; 0 when it waits for none. Those of the
// grades with priority stand before the others (REQ-CUST-ACAD-090).
const rankSQL = `CASE WHEN en.status = 'WAITLISTED' THEN (SELECT count(*) FROM enrolments w WHERE w.offering_id = en.offering_id
		            AND w.status = 'WAITLISTED' AND (stands_behind(w.offering_id, w.plan_id), w.draw_position) <= (stands_behind(en.offering_id, en.plan_id), en.draw_position))::integer ELSE 0 END`

// slotOf is the day, the time and the room of an offering: "1 13:30–14:30|<room>".
func slotOf(ctx context.Context, tx pgx.Tx, offeringID string) (slot string, err error) {
	me, err := choiceOf(ctx, tx, offeringID)
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `SELECT $2::text || '|' || coalesce(room_id::text, '') FROM module_offerings WHERE offering_id = $1::uuid`,
		offeringID, fmt.Sprintf("%d %s–%s", me.weekday, me.starts, me.ends)).Scan(&slot)
	return slot, err
}

// JobForgetRemovals clears what expired removals remembered (undo_*), in the night after their undo is over.
const JobForgetRemovals = "epochs.forget_removals"

// ForgetRemovalsJob clears the memory of every removal whose undo is over.
func (s *Service) ForgetRemovalsJob(ctx context.Context, _ jobs.Job) error {
	if _, err := s.pool.Exec(ctx, `
		UPDATE enrolments SET undo_id = NULL, undo_by = NULL, undo_version = NULL, undo_status = NULL, undo_causes = NULL, undo_slot = NULL, undo_rank = NULL, undo_instead = NULL
		WHERE undo_id IS NOT NULL AND cancelled_at <= $1`, s.clock.Now().Add(-undoFor)); err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// forgetLater queues the job for the first night after the undo of a removal of now is over: one job for all removals of a day.
func forgetLater(ctx context.Context, tx pgx.Tx, now time.Time) error {
	day := now.Add(undoFor).In(clock.Zurich)
	at := time.Date(day.Year(), day.Month(), day.Day()+1, 3, 0, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: "epochs", Kind: JobForgetRemovals, RunAt: at, IdempotencyKey: JobForgetRemovals + ":" + at.Format(time.DateOnly)})
}

// cancel ends an enrolment by a command of the plan and remembers it under the removal.
func (rm *undoMemory) cancel(ctx context.Context, tx pgx.Tx, now time.Time, by, enrolment, cause string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE enrolments en SET undo_id = $5::uuid, undo_by = $4::uuid, undo_version = row_version + 1,
		       undo_status = CASE WHEN status <> 'REJECTED' THEN status END, undo_causes = $6, undo_slot = $7, undo_rank = `+rankSQL+`, undo_instead = NULL,
		       status = 'CANCELLED', cancelled_at = $2, cancel_reason = $3, updated_at = $2, row_version = row_version + 1
		WHERE enrolment_id = $1::uuid`, enrolment, now, cause, by, rm.id, rm.reasons[enrolment].stored(), rm.slots[enrolment]); err != nil {
		return err
	}
	return forgetLater(ctx, tx, now)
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
		rm, err := newMemory(ctx, tx, now, student, planID, ids...)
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

// RestoreEnrolments undoes one removal or swap of the caller. The rule: what stood against each module when it was removed is compared with
// what stands against it today, in the plan as it will be after the undo. The same or less, and its place is free: it comes back in its old
// state. Else it is a new pick of today with the ordinary checks of Enrol, and no old acceptance covers a cause it did not know. The answer
// names every difference. So an undo never gives more than a pick would, nor less than what still holds.
func (s *Service) RestoreEnrolments(ctx context.Context, req *epochsv1.RestoreEnrolmentsRequest) (*epochsv1.RestoreEnrolmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetRemovalId()) {
		return nil, status.Error(codes.InvalidArgument, "removal_id")
	}
	if id := req.GetInsteadEnrolmentId(); id != "" && !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "instead_enrolment_id")
	}
	out := &epochsv1.RestoreEnrolmentsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RestoreEnrolments", out, func(tx pgx.Tx, now time.Time) error {
		ctx := ctx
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
		// What she chose in a second step goes like the pick of a swap: in this transaction, or nothing changes at all.
		if chosen := req.GetInsteadEnrolmentId(); chosen != "" {
			if instead != "" && instead != chosen || slices.Contains(ids, chosen) {
				return status.Error(codes.InvalidArgument, "instead_enrolment_id")
			}
			instead = chosen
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
		var swap struct {
			offering, title string
			to              []string // who hears of the undo as one swap
		}
		if instead != "" {
			var there bool
			// One that was rejected meanwhile holds nothing and its rejection stands; it does not keep the old ones out.
			if err := tx.QueryRow(ctx, `SELECT status NOT IN ('CANCELLED', 'REJECTED') FROM enrolments WHERE enrolment_id = $1::uuid`, instead).Scan(&there); err != nil {
				return err
			}
			if there {
				// The family of a student whom only the coach enrols hears of the undo of a swap once, as of the swap itself.
				if staff {
					if err := tx.QueryRow(ctx, `SELECT o.offering_id::text, m.title || coalesce(' · ' || o.group_label, '') FROM enrolments en
						JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id WHERE en.enrolment_id = $1::uuid`,
						instead).Scan(&swap.offering, &swap.title); err != nil {
						return err
					}
					if swap.to, err = s.hearsSwap(ctx, tx, now, student, swap.offering); err != nil {
						return err
					}
					if len(swap.to) > 0 {
						ctx = asOneSwap(ctx)
					}
				}
				rm, err := newMemory(ctx, tx, now, student, planID, instead)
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
		if len(swap.to) > 0 {
			var came []string
			waits := false
			for _, m := range out.Modules {
				if m.Back {
					came = append(came, m.Title)
					waits = waits || m.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING
				}
			}
			if err := s.tellSwap(ctx, tx, p, now, student, swap.offering, []string{swap.title}, came, waits, swap.to); err != nil {
				return err
			}
		}
		out.Plan, err = s.answer(ctx, tx, now, p.UserID, student, epochID)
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
	note        string
	alternative string
	position    int
	rank        int32
	limited     bool
	// was is the state the removal ended, reasons the causes that were allowed then, slot its day, time and room.
	was     string
	reasons causes
	slot    string
	missing epochsv1.RestoreObstacle
	// through: the draw gave her the alternative for this enrolment, and she still has it.
	through bool
}

// bringBack restores the modules of a removal by the rule of RestoreEnrolments and lists each in the answer.
func (s *Service) bringBack(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, staff bool, planID, student, removalID string,
	out *epochsv1.RestoreEnrolmentsResponse) error {
	list, err := goneOf(ctx, tx, now, p.UserID, student, planID, removalID)
	if err != nil {
		return err
	}
	// The plan as it will be: what is in it now and every module that can come back, as it was.
	plan, err := planChoices(ctx, tx, planID)
	if err != nil {
		return err
	}
	for _, g := range list {
		if g.missing == 0 {
			plan = append(plan, g.choice)
		}
	}
	// Those that come back as they were go first, so the ordinary checks of the others see them.
	var anew []*gone
	told := map[*gone]*epochsv1.RestoredModule{}
	for _, g := range list {
		m := &epochsv1.RestoredModule{Title: g.title, Trial: g.trial, Missing: g.missing}
		told[g], out.Modules = m, append(out.Modules, m)
		if g.missing != 0 {
			continue
		}
		today, err := causesNow(ctx, tx, now, student, g.offeringID, plan, false)
		if err != nil {
			return err
		}
		fresh := today.beyond(g.reasons)
		free, err := placeFree(ctx, tx, now, g)
		if err != nil {
			return err
		}
		if err := differences(ctx, tx, now, planID, student, g, m); err != nil {
			return err
		}
		m.Back, m.OldStatus, m.NewWarnings = true, enrolmentStatuses[g.was], fresh
		// A trial takes effect whatever it meets: it is a trial again, with the warnings it has today.
		if !g.trial && (len(fresh) > 0 || !free) {
			anew = append(anew, g)
			continue
		}
		if err := s.asItWas(ctx, tx, now, p, staff, planID, student, g, fresh); err != nil {
			return err
		}
	}
	for _, g := range anew {
		if err := s.pickAgain(ctx, tx, now, p, student, g); err != nil {
			return err
		}
	}
	// A place that became free while she was away goes to the waitlist in its order, as at any other time; the alternative that the draw gave
	// goes back with it.
	for _, g := range list {
		if g.missing == 0 && g.was == Waitlisted {
			if err := s.promoteBy(ctx, tx, now, p.UserID, g.offeringID); err != nil {
				return err
			}
		}
	}
	for _, g := range list {
		if m := told[g]; m.Back {
			if err := nowIs(ctx, tx, g, m); err != nil {
				return err
			}
		}
	}
	return nil
}

// goneOf reads the modules of a removal of the caller that are still out of the plan, each with why it cannot come back, if so.
func goneOf(ctx context.Context, tx pgx.Tx, now time.Time, by, student, planID, removalID string) ([]*gone, error) {
	rows, err := tx.Query(ctx, `
		SELECT en.enrolment_id::text, en.offering_id::text, m.title || coalesce(' · ' || o.group_label, ''), en.warnings, en.trial, coalesce(en.student_note, ''),
		       coalesce(en.alternative_offering_id::text, ''), coalesce(en.draw_position, 0), o.max_participants IS NOT NULL,
		       coalesce(en.undo_status, ''), coalesce(en.undo_causes, '{}'), coalesce(en.undo_slot, ''), coalesce(en.undo_rank, 0),
		       en.cancelled_at <= $3,
		       o.status <> 'RELEASED' OR NOT student_sees_offering($4::uuid, o.offering_id, $5::date)
		         OR EXISTS (SELECT 1 FROM offering_series se WHERE se.series_id = o.series_id AND se.whole_year),
		       en.undo_status IS NULL OR en.undo_version <> en.row_version
		FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		WHERE en.undo_id = $1::uuid AND en.undo_by = $2::uuid AND en.plan_id = $6::uuid AND en.status = 'CANCELLED'
		ORDER BY en.undo_status, en.enrolment_id FOR UPDATE OF en`,
		removalID, by, now.Add(-undoFor), student, catalog.Day(now).Format(time.DateOnly), planID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*gone, error) {
		var g gone
		var reasons []string
		var expired, lost, changed bool
		err := r.Scan(&g.id, &g.offeringID, &g.title, &g.warnings, &g.trial, &g.note, &g.alternative, &g.position, &g.limited, &g.was, &reasons, &g.slot, &g.rank,
			&expired, &lost, &changed)
		g.reasons = storedCauses(reasons)
		switch {
		case expired:
			g.missing = epochsv1.RestoreObstacle_RESTORE_OBSTACLE_EXPIRED
		case lost:
			g.missing = epochsv1.RestoreObstacle_RESTORE_OBSTACLE_OFFERING_GONE
		case changed:
			g.missing = epochsv1.RestoreObstacle_RESTORE_OBSTACLE_CHANGED
		}
		return &g, err
	})
	if err != nil {
		return nil, err
	}
	for _, g := range list {
		me, err := choiceOf(ctx, tx, g.offeringID)
		if err != nil {
			return nil, err
		}
		me.id, me.offeringID, me.status, me.trial = g.id, g.offeringID, g.was, g.trial
		if err := withTravel(ctx, tx, &me); err != nil {
			return nil, err
		}
		g.choice = me
	}
	return list, nil
}

// placeFree tells whether a removed enrolment can have its old place: a confirmed one while the maximum is not passed further than was allowed
// then, a request while the draw is still to come, a position on the waitlist while nobody took it (a place that
// is free by now comes to her with the next promotion) and the places are settled: before the draw she asks for a place, so that the draw takes
// her. A trial and a pending enrolment hold no place.
func placeFree(ctx context.Context, tx pgx.Tx, now time.Time, g *gone) (bool, error) {
	if g.trial || g.was == Pending {
		return true, nil
	}
	if !g.limited && g.was != Waitlisted {
		return g.was == Confirmed, nil
	}
	over, taken, err := placesOver(ctx, tx, g.offeringID, g.id, g.position)
	if err != nil {
		return false, err
	}
	settled, err := decided(ctx, tx, g.offeringID, now)
	if err != nil {
		return false, err
	}
	switch g.was {
	case Confirmed:
		return over <= g.reasons[causeCapacity], nil
	case Waitlisted:
		return settled && !taken, nil
	}
	return !settled, nil
}

// differences names what is not as it was although the module comes back: its day or time, its room, its old position, and an alternative that is
// released no more or that she is in by now, which is left out.
func differences(ctx context.Context, tx pgx.Tx, now time.Time, planID, student string, g *gone, m *epochsv1.RestoredModule) error {
	slot, err := slotOf(ctx, tx, g.offeringID)
	if err != nil {
		return err
	}
	when, room, _ := strings.Cut(slot, "|")
	oldWhen, oldRoom, _ := strings.Cut(g.slot, "|")
	m.TimeChanged, m.RoomChanged = when != oldWhen, room != oldRoom
	m.OldPosition = g.rank
	if g.alternative == "" {
		return nil
	}
	// The place in the alternative that the draw gave her for this very enrolment is no other choice: the link stays, so that a promotion takes
	// it back.
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM enrolments x JOIN draw_runs d ON d.draw_run_id = x.draw_run_id
		               WHERE x.plan_id = $1::uuid AND x.offering_id = $2::uuid AND x.status = 'CONFIRMED' AND d.offering_id = $3::uuid)`,
		planID, g.alternative, g.offeringID).Scan(&g.through); err != nil || g.through {
		return err
	}
	switch err := checkAlternative(ctx, tx, catalog.Day(now), student, g.offeringID, g.alternative); {
	case status.Code(err) == codes.InvalidArgument:
		g.alternative, m.AlternativeGone = "", true
	case err != nil:
		return err
	}
	return nil
}

// asItWas puts a removed enrolment back; fresh are the warnings a trial has gained.
func (s *Service) asItWas(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, staff bool, planID, student string, g *gone, fresh []string) error {
	for _, w := range fresh {
		if !slices.Contains(g.warnings, w) {
			g.warnings = append(g.warnings, w)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE enrolments SET status = $2, warnings = $3, alternative_offering_id = NULLIF($4, '')::uuid, cancelled_at = NULL, cancel_reason = NULL,
		       quiet = quiet AND `+planOpen+`, updated_at = $5, row_version = row_version + 1 WHERE enrolment_id = $1::uuid`,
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

// pickAgain picks a removed module anew, with the checks, notices and rights of Enrol. It takes nothing else out for it, and nobody accepts a
// warning she has not seen: with a new cause it waits for a decision, also when staff undo; a cause that was allowed before is none.
func (s *Service) pickAgain(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, g *gone) error {
	req := &epochsv1.EnrolRequest{StudentId: student, OfferingId: g.offeringID, StudentNote: g.note, AlternativeOfferingId: g.alternative}
	allowed := g.reasons
	if g.was == Pending {
		allowed = causes{} // it waited: nobody has allowed anything yet
	}
	return s.enrolOne(ctx, tx, now, p, req, &epochsv1.EnrolResponse{}, nil, allowed)
}

// nowIs reads how the module stands at the end of the undo: its state, its place on the waitlist, and why it waits.
func nowIs(ctx context.Context, tx pgx.Tx, g *gone, m *epochsv1.RestoredModule) error {
	var state, alternative string
	var warnings []string
	var accepted bool
	if err := tx.QueryRow(ctx, `SELECT en.status, `+rankSQL+`, en.warnings, coalesce(en.alternative_offering_id::text, ''), en.decided_by IS NOT NULL FROM enrolments en
		WHERE en.enrolment_id = $1::uuid`, g.id).Scan(&state, &m.Position, &warnings, &alternative, &accepted); err != nil {
		return err
	}
	// The decision stays on the row only while it covers everything against it.
	m.Accepted = accepted && !g.trial && len(m.NewWarnings) > 0
	if g.through && state == Confirmed {
		// Promoted: the place in the alternative went back, unless she has one there by other means.
		err := tx.QueryRow(ctx, `
			SELECT m.title || coalesce(' · ' || o.group_label, '') FROM enrolments x JOIN enrolments en ON en.plan_id = x.plan_id AND en.enrolment_id = $1::uuid
			JOIN module_offerings o ON o.offering_id = x.offering_id JOIN modules m ON m.module_id = o.module_id
			WHERE x.offering_id = $2::uuid AND x.status = 'CANCELLED' AND x.cancel_reason = 'PROMOTED'`, g.id, g.alternative).Scan(&m.AlternativeReturned)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	m.Status = enrolmentStatuses[state]
	if state == Pending {
		// It waits because of a module that came back with it.
		if g.was != Pending && len(m.NewWarnings) == 0 {
			m.NewWarnings = warnings
		}
		m.AlternativeGone = m.AlternativeGone || (g.alternative != "" && alternative == "")
	}
	return nil
}
