package weekplans

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// The limits of a table (migration 0561).
const maxColumns, maxLines, maxHeading, maxCell = 4, 15, 40, 100

// checkTable reads a typed table; nil for none.
func checkTable(in *weekplansv1.WeekPlanTable) (*weekplansv1.WeekPlanTable, error) {
	if in == nil || len(in.GetColumns()) == 0 && in.GetRows() == 0 {
		return nil, nil
	}
	if len(in.GetColumns()) == 0 || len(in.GetColumns()) > maxColumns || in.GetRows() < 1 || in.GetRows() > maxLines {
		return nil, command.Invalid("table")
	}
	out := &weekplansv1.WeekPlanTable{Rows: in.GetRows()}
	for _, text := range in.GetColumns() {
		name, err := command.Name("table", text, maxHeading)
		if err != nil {
			return nil, err
		}
		out.Columns = append(out.Columns, name)
	}
	return out, nil
}

// wireTable is a stored table; nil for none. cells are its texts line by line.
func wireTable(columns []string, rows int32, cells []string) *weekplansv1.WeekPlanTable {
	if len(columns) == 0 {
		return nil
	}
	return &weekplansv1.WeekPlanTable{Columns: columns, Rows: rows, Cells: cells}
}

// cellsOf reads what stands in the table of the task t, line by line.
const cellsOf = `ARRAY(SELECT coalesce(c.text, '') FROM generate_series(1, t.table_rows) l CROSS JOIN generate_series(1, cardinality(t.table_columns)) k
	LEFT JOIN week_plan_cells c ON c.task_id = t.task_id AND c.line = l AND c.position = k ORDER BY l, k)`

// fits refuses a table of a task that is smaller than what is filled in.
func fits(ctx context.Context, tx pgx.Tx, taskID string, x *weekplansv1.WeekPlanTable) error {
	var more bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM week_plan_cells WHERE task_id = $1::uuid AND (line > $2 OR position > $3))`, taskID, x.GetRows(), len(x.GetColumns())).Scan(&more); err != nil {
		return fmt.Errorf("weekplans: reading a table: %w", err)
	}
	if more {
		return command.Refused("table_filled")
	}
	return nil
}

// SaveWeekPlanCell fills in a cell. See the contract in weekplans.proto.
func (s *Service) SaveWeekPlanCell(ctx context.Context, req *weekplansv1.SaveWeekPlanCellRequest) (*weekplansv1.SaveWeekPlanCellResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetTaskId()) {
		return nil, command.Invalid("task_id")
	}
	text, err := command.Text("text", req.GetText(), maxCell)
	if err != nil {
		return nil, err
	}
	before, err := command.Text("before", req.GetBefore(), maxCell)
	if err != nil {
		return nil, err
	}
	out := &weekplansv1.SaveWeekPlanCellResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveWeekPlanCell", out, func(tx pgx.Tx, now time.Time) error {
		x, h, _, err := s.task(ctx, tx, now, p, req.GetTaskId())
		if err != nil {
			return err
		}
		var inside bool
		if err := tx.QueryRow(ctx, `SELECT $2::int BETWEEN 1 AND table_rows AND $3::int BETWEEN 1 AND cardinality(table_columns) FROM week_plan_tasks WHERE task_id = $1::uuid`,
			req.GetTaskId(), req.GetLine(), req.GetPosition()).Scan(&inside); err != nil {
			return fmt.Errorf("weekplans: finding a cell: %w", err)
		}
		if !inside {
			return command.Invalid("cell")
		}
		// The plan is held, so nobody writes between this and the save. What stands there already was saved, only the answer was lost.
		var stands string
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT text FROM week_plan_cells WHERE task_id = $1::uuid AND line = $2 AND position = $3), '')`,
			req.GetTaskId(), req.GetLine(), req.GetPosition()).Scan(&stands); err != nil {
			return fmt.Errorf("weekplans: reading a cell: %w", err)
		}
		if stands != before && stands != text {
			return command.Stale()
		}
		if text == "" {
			_, err = tx.Exec(ctx, `DELETE FROM week_plan_cells WHERE task_id = $1::uuid AND line = $2 AND position = $3`, req.GetTaskId(), req.GetLine(), req.GetPosition())
		} else {
			_, err = tx.Exec(ctx, `
				INSERT INTO week_plan_cells (task_id, line, position, text) VALUES ($1::uuid, $2, $3, $4) ON CONFLICT (task_id, line, position) DO UPDATE SET text = EXCLUDED.text`,
				req.GetTaskId(), req.GetLine(), req.GetPosition(), text)
		}
		if err != nil {
			return fmt.Errorf("weekplans: filling in a cell: %w", err)
		}
		return s.changed(ctx, tx, now, p, x, h.id, h.released, false)
	}); err != nil {
		return nil, err
	}
	return out, nil
}
