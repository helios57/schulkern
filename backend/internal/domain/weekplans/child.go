package weekplans

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/session"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// maxReflection is the longest text of each part of a look back.
const maxReflection = 2000

// task finds a task and holds its plan; own says whether the child wrote it.
func (s *Service) task(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, taskID string) (x sight, h header, own bool, err error) {
	var planID string
	err = tx.QueryRow(ctx, `SELECT plan_id::text FROM week_plan_tasks WHERE task_id = $1::uuid`, taskID).Scan(&planID)
	if err == nil {
		if x, h, err = s.held(ctx, tx, now, p, planID, sight.ticks); err != nil {
			return x, h, false, err
		}
		// Again, now that the plan is held: the coach may have removed the task meanwhile.
		err = tx.QueryRow(ctx, `SELECT own FROM week_plan_tasks WHERE task_id = $1::uuid`, taskID).Scan(&own)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return x, h, false, command.Missing("task")
	}
	if err != nil {
		return x, h, false, fmt.Errorf("weekplans: finding a task: %w", err)
	}
	return x, h, own, nil
}

// TickWeekPlanTask ticks off a task or a step. See the contract in weekplans.proto.
func (s *Service) TickWeekPlanTask(ctx context.Context, req *weekplansv1.TickWeekPlanTaskRequest) (*weekplansv1.TickWeekPlanTaskResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetTaskId()) {
		return nil, command.Invalid("task_id")
	}
	if id := req.GetStepId(); id != "" && !command.IsUUID(id) {
		return nil, command.Invalid("step_id")
	}
	out := &weekplansv1.TickWeekPlanTaskResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "TickWeekPlanTask", out, func(tx pgx.Tx, now time.Time) error {
		x, h, _, err := s.task(ctx, tx, now, p, req.GetTaskId())
		if err != nil {
			return err
		}
		if req.GetStepId() == "" {
			_, err = tx.Exec(ctx, `
				UPDATE week_plan_tasks SET done_at = CASE WHEN $2 THEN coalesce(done_at, $3) END, done_by = CASE WHEN $2 THEN coalesce(done_by, $4::uuid) END
				WHERE task_id = $1::uuid`, req.GetTaskId(), req.GetDone(), now, p.UserID)
		} else {
			tag, e := tx.Exec(ctx, `UPDATE week_plan_steps SET done = $3 WHERE step_id = $1::uuid AND task_id = $2::uuid`, req.GetStepId(), req.GetTaskId(), req.GetDone())
			if err = e; err == nil && tag.RowsAffected() == 0 {
				return command.Missing("task")
			}
		}
		if err != nil {
			return fmt.Errorf("weekplans: ticking off: %w", err)
		}
		return s.changed(ctx, tx, now, p, x, h.id, h.released, false)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveOwnWeekPlanTask saves a task of the child's own. See the contract in weekplans.proto.
func (s *Service) SaveOwnWeekPlanTask(ctx context.Context, req *weekplansv1.SaveOwnWeekPlanTaskRequest) (*weekplansv1.SaveOwnWeekPlanTaskResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	switch id := req.GetTaskId(); {
	case !command.IsUUID(req.GetPlanId()):
		return nil, command.Invalid("plan_id")
	case id != "" && !command.IsUUID(id):
		return nil, command.Invalid("task_id")
	case id == "" && !command.IsUUID(req.GetAreaId()):
		return nil, command.Invalid("area_id")
	}
	text, err := command.Name("text", req.GetText(), maxText)
	if err != nil {
		return nil, err
	}
	before, err := command.Text("before", req.GetBefore(), maxText)
	if err != nil {
		return nil, err
	}
	out := &weekplansv1.SaveOwnWeekPlanTaskResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveOwnWeekPlanTask", out, func(tx pgx.Tx, now time.Time) error {
		x, h, err := s.held(ctx, tx, now, p, req.GetPlanId(), func(x sight) bool { return x.own })
		if err != nil {
			return err
		}
		if out.TaskId, err = writeOwn(ctx, tx, h.id, req, before, text); err != nil {
			return err
		}
		return s.changed(ctx, tx, now, p, x, h.id, true, false)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// writeOwn saves a task of the child and returns its id.
func writeOwn(ctx context.Context, tx pgx.Tx, planID string, req *weekplansv1.SaveOwnWeekPlanTaskRequest, before, text string) (string, error) {
	fail := func(err error) (string, error) { return "", fmt.Errorf("weekplans: saving an own task: %w", err) }
	if id := req.GetTaskId(); id != "" {
		var own bool
		var stands string
		err := tx.QueryRow(ctx, `SELECT own, text FROM week_plan_tasks WHERE task_id = $1::uuid AND plan_id = $2::uuid`, id, planID).Scan(&own, &stands)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return "", command.Missing("task")
		case err != nil:
			return fail(err)
		case !own:
			return "", errDenied
		case stands != before && stands != text:
			return "", command.Stale() // she changed it on another device
		}
		if _, err := tx.Exec(ctx, `UPDATE week_plan_tasks SET text = $2 WHERE task_id = $1::uuid`, id, text); err != nil {
			return fail(err)
		}
		return id, nil
	}
	var tasks, place int
	var known bool
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM week_plan_tasks WHERE plan_id = $1::uuid AND own), (SELECT coalesce(max(place), 0) + 1 FROM week_plan_tasks WHERE plan_id = $1::uuid AND own),
		       EXISTS (SELECT 1 FROM week_plan_areas WHERE plan_id = $1::uuid AND area_id = $2::uuid)`, planID, req.GetAreaId()).Scan(&tasks, &place, &known); err != nil {
		return fail(err)
	}
	if !known {
		return "", command.Stale() // the coach removed the area meanwhile
	}
	if tasks >= MaxTasks {
		return "", command.Refused("full")
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO week_plan_tasks (plan_id, area_id, place, text, own) VALUES ($1::uuid, $2::uuid, $3, $4, true) RETURNING task_id::text`,
		planID, req.GetAreaId(), place, text).Scan(&id); err != nil {
		return fail(err)
	}
	return id, nil
}

// RemoveOwnWeekPlanTask removes a task of the child's own. See the contract in weekplans.proto.
func (s *Service) RemoveOwnWeekPlanTask(ctx context.Context, req *weekplansv1.RemoveOwnWeekPlanTaskRequest) (*weekplansv1.RemoveOwnWeekPlanTaskResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetTaskId()) {
		return nil, command.Invalid("task_id")
	}
	out := &weekplansv1.RemoveOwnWeekPlanTaskResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveOwnWeekPlanTask", out, func(tx pgx.Tx, now time.Time) error {
		x, h, own, err := s.task(ctx, tx, now, p, req.GetTaskId())
		if err != nil {
			return err
		}
		if !own {
			return errDenied
		}
		if _, err := tx.Exec(ctx, `DELETE FROM week_plan_tasks WHERE task_id = $1::uuid`, req.GetTaskId()); err != nil {
			return fmt.Errorf("weekplans: removing an own task: %w", err)
		}
		return s.changed(ctx, tx, now, p, x, h.id, h.released, false)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveWeekPlanReflection saves the look back of a plan. See the contract in weekplans.proto.
func (s *Service) SaveWeekPlanReflection(ctx context.Context, req *weekplansv1.SaveWeekPlanReflectionRequest) (*weekplansv1.SaveWeekPlanReflectionResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetPlanId()) {
		return nil, command.Invalid("plan_id")
	}
	next := &weekplansv1.StoredReflection{}
	for _, x := range []struct {
		to   *string
		text string
	}{{&next.Insights, req.GetInsights()}, {&next.Progress, req.GetProgress()}, {&next.Challenges, req.GetChallenges()}} {
		if *x.to, err = command.Text("text", x.text, maxReflection); err != nil {
			return nil, err
		}
	}
	plain, err := proto.Marshal(next)
	if err != nil {
		return nil, err
	}
	out := &weekplansv1.SaveWeekPlanReflectionResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveWeekPlanReflection", out, func(tx pgx.Tx, now time.Time) error {
		x, h, err := s.held(ctx, tx, now, p, req.GetPlanId(), sight.reflects)
		if err != nil {
			return err
		}
		if !h.released {
			return command.Refused("draft")
		}
		cur, err := s.reflection(ctx, tx, x, h)
		switch {
		case err != nil:
			return fmt.Errorf("weekplans: reading a look back: %w", err)
		case cur.Unreadable:
			return command.Refused("unreadable")
		case cur.RowVersion != req.GetRowVersion():
			return command.Stale()
		}
		value, err := s.keys.Seal(plain, aad(x.ID, h.id))
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO week_plan_reflections (plan_id, student_id, value_sealed) VALUES ($1::uuid, $2::uuid, $3)
			ON CONFLICT (plan_id) DO UPDATE SET value_sealed = EXCLUDED.value_sealed, row_version = week_plan_reflections.row_version + 1 RETURNING row_version`,
			h.id, x.ID, value).Scan(&out.RowVersion); err != nil {
			return fmt.Errorf("weekplans: saving a look back: %w", err)
		}
		return s.changed(ctx, tx, now, p, x, h.id, true, h.hidden)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// HideWeekPlanReflection hides the look back of a plan or shows it again. See the contract in weekplans.proto.
func (s *Service) HideWeekPlanReflection(ctx context.Context, req *weekplansv1.HideWeekPlanReflectionRequest) (*weekplansv1.HideWeekPlanReflectionResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetPlanId()) {
		return nil, command.Invalid("plan_id")
	}
	out := &weekplansv1.HideWeekPlanReflectionResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "HideWeekPlanReflection", out, func(tx pgx.Tx, now time.Time) error {
		x, h, err := s.held(ctx, tx, now, p, req.GetPlanId(), func(x sight) bool { return x.coach })
		if err != nil || h.hidden == req.GetHidden() {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE week_plans SET reflection_hidden = $2 WHERE plan_id = $1::uuid`, h.id, req.GetHidden()); err != nil {
			return fmt.Errorf("weekplans: hiding a look back: %w", err)
		}
		// Everybody's open page loads again: a look back that was there is gone, as in any other change of the plan.
		return s.changed(ctx, tx, now, p, x, h.id, h.released, false)
	}); err != nil {
		return nil, err
	}
	return out, nil
}
