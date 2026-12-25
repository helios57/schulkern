package weekplans

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// ReleaseWeekPlan releases a draft. See the contract in weekplans.proto.
func (s *Service) ReleaseWeekPlan(ctx context.Context, req *weekplansv1.ReleaseWeekPlanRequest) (*weekplansv1.ReleaseWeekPlanResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetPlanId()) {
		return nil, command.Invalid("plan_id")
	}
	out := &weekplansv1.ReleaseWeekPlanResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "ReleaseWeekPlan", out, func(tx pgx.Tx, now time.Time) error {
		x, h, err := s.held(ctx, tx, now, p, req.GetPlanId(), makes)
		if err != nil || h.released {
			return err
		}
		if h.version != req.GetRowVersion() {
			return command.Stale()
		}
		if err := release(ctx, tx, now, p, h.id); err != nil {
			return err
		}
		return s.changed(ctx, tx, now, p, x, h.id, true, false)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteWeekPlan removes a draft. See the contract in weekplans.proto.
func (s *Service) DeleteWeekPlan(ctx context.Context, req *weekplansv1.DeleteWeekPlanRequest) (*weekplansv1.DeleteWeekPlanResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetPlanId()) {
		return nil, command.Invalid("plan_id")
	}
	out := &weekplansv1.DeleteWeekPlanResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "DeleteWeekPlan", out, func(tx pgx.Tx, now time.Time) error {
		x, h, err := s.held(ctx, tx, now, p, req.GetPlanId(), makes)
		switch {
		case err != nil:
			return err
		case h.released:
			return command.Refused("released")
		case h.version != req.GetRowVersion():
			return command.Stale()
		}
		// The tasks first: they name the areas, which go with the plan.
		for _, table := range []string{"week_plan_tasks", "week_plans"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE plan_id = $1::uuid`, h.id); err != nil {
				return fmt.Errorf("weekplans: removing a draft: %w", err)
			}
		}
		return s.changed(ctx, tx, now, p, x, h.id, false, false)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// AddTaskToWeekPlans adds one task to the plans of several children. See the contract in weekplans.proto.
func (s *Service) AddTaskToWeekPlans(ctx context.Context, req *weekplansv1.AddTaskToWeekPlansRequest) (*weekplansv1.AddTaskToWeekPlansResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	ids := slices.Clone(req.GetPlanIds())
	slices.Sort(ids)
	if len(ids) == 0 || len(ids) > maxPlans || len(slices.Compact(slices.Clone(ids))) != len(ids) || slices.ContainsFunc(ids, func(id string) bool { return !command.IsUUID(id) }) {
		return nil, command.Invalid("plan_ids")
	}
	name, err := command.Name("area", req.GetArea(), maxName)
	if err != nil {
		return nil, err
	}
	task, err := checkTask(req.GetTask())
	if err != nil {
		return nil, err
	}
	if task.Id != "" || task.TakenFrom != "" || slices.ContainsFunc(task.Steps, func(x *weekplansv1.NewWeekPlanStep) bool { return x.Id != "" }) {
		return nil, command.Invalid("tasks")
	}
	out := &weekplansv1.AddTaskToWeekPlansResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "AddTaskToWeekPlans", out, func(tx pgx.Tx, now time.Time) error {
		// The children in the order of their ids, before any plan: every change holds them in this order.
		rows, err := tx.Query(ctx, `SELECT DISTINCT student_id::text FROM week_plans WHERE plan_id = ANY($1::uuid[])`, ids)
		if err != nil {
			return err
		}
		students, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if err := people.LockStudents(ctx, tx, students); err != nil {
			return err
		}
		for _, id := range ids {
			x, h, err := s.held(ctx, tx, now, p, id, makes)
			if err != nil {
				return err
			}
			if err := addTask(ctx, tx, p, x.ID, h.id, name, task); err != nil {
				return err
			}
			if err := s.changed(ctx, tx, now, p, x, h.id, h.released, false); err != nil {
				return err
			}
		}
		out.Plans = int32(len(ids))
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// addTask adds a task at the end of the area of the name, or of a new one.
func addTask(ctx context.Context, tx pgx.Tx, p session.Principal, studentID, planID, area string, t *weekplansv1.NewWeekPlanTask) error {
	fail := func(err error) error { return fmt.Errorf("weekplans: adding a task: %w", err) }
	var areaID string
	var areas, tasks, place int
	if err := tx.QueryRow(ctx, `
		SELECT coalesce((SELECT area_id::text FROM week_plan_areas WHERE plan_id = $1::uuid AND lower(name) = lower($2) ORDER BY place LIMIT 1), ''),
		       (SELECT count(*) FROM week_plan_areas WHERE plan_id = $1::uuid)`, planID, area).Scan(&areaID, &areas); err != nil {
		return fail(err)
	}
	if areaID == "" {
		if areas >= MaxAreas {
			return command.Refused("full")
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO week_plan_areas (plan_id, name, place) SELECT $1::uuid, $2, coalesce(max(place), 0) + 1 FROM week_plan_areas WHERE plan_id = $1::uuid
			RETURNING area_id::text`, planID, area).Scan(&areaID); err != nil {
			return fail(err)
		}
	}
	if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(max(place), 0) + 1 FROM week_plan_tasks WHERE area_id = $1::uuid AND NOT own`, areaID).Scan(&tasks, &place); err != nil {
		return fail(err)
	}
	if tasks >= MaxTasks {
		return command.Refused("full")
	}
	if err := writeTask(ctx, tx, p, studentID, planID, areaID, place, t); err != nil {
		return err
	}
	// A form that is open for the plan does not have the task: it is stale.
	if _, err := tx.Exec(ctx, `UPDATE week_plans SET row_version = row_version + 1 WHERE plan_id = $1::uuid`, planID); err != nil {
		return fail(err)
	}
	return nil
}
