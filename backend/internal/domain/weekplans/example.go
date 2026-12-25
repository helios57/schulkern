package weekplans

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/crypto"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// Fixture is a plan for the demo (internal/seed): made up, and written without an event.
type Fixture struct {
	StudentID, CoachID string
	First, Last        time.Time
	Draft, Hidden      bool
	Areas              []FixtureArea
	// Insights, Progress and Challenges are the look back; all empty for none.
	Insights, Progress, Challenges string
}

// FixtureArea is an area of a Fixture.
type FixtureArea struct {
	Name  string
	Tasks []FixtureTask
}

// FixtureTask is a task of a FixtureArea; its first DoneSteps steps are ticked off.
type FixtureTask struct {
	Text, Goal, Material, Link string
	Steps                      []string
	DoneSteps                  int
	Important, Own, Done       bool
	// PictureID is a picture (StorePicture); Columns are the headings of a table and Cells its texts line by line.
	PictureID      string
	Columns, Cells []string
}

// Write writes a fixture. Without keys it leaves out the look back.
func Write(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, now time.Time, x Fixture) error {
	released := &now
	if x.Draft {
		released = nil
	}
	var planID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO week_plans (student_id, first_day, last_day, released_at, released_by, reflection_hidden, created_by, created_at)
		VALUES ($1::uuid, $2::date, $3::date, $4, CASE WHEN $4::timestamptz IS NOT NULL THEN NULLIF($5, '')::uuid END, $6, NULLIF($5, '')::uuid, $7) RETURNING plan_id::text`,
		x.StudentID, command.ISO(x.First), command.ISO(x.Last), released, x.CoachID, x.Hidden, now).Scan(&planID); err != nil {
		return err
	}
	for i, a := range x.Areas {
		var areaID string
		if err := tx.QueryRow(ctx, `INSERT INTO week_plan_areas (plan_id, name, place) VALUES ($1::uuid, $2, $3) RETURNING area_id::text`, planID, a.Name, i+1).Scan(&areaID); err != nil {
			return err
		}
		for j, t := range a.Tasks {
			var taskID string
			if err := tx.QueryRow(ctx, `
				INSERT INTO week_plan_tasks (plan_id, area_id, place, text, important, goal, material, link, own, done_at, picture_id, table_columns, table_rows)
				VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, CASE WHEN $10 THEN $11::timestamptz END, NULLIF($12, '')::uuid, $13, $14) RETURNING task_id::text`,
				planID, areaID, j+1, t.Text, t.Important, t.Goal, t.Material, t.Link, t.Own, t.Done, now, t.PictureID, append([]string{}, t.Columns...), len(t.Cells)/max(1, len(t.Columns))).Scan(&taskID); err != nil {
				return err
			}
			for k, text := range t.Cells {
				if text == "" {
					continue
				}
				if _, err := tx.Exec(ctx, `INSERT INTO week_plan_cells (task_id, line, position, text) VALUES ($1::uuid, $2, $3, $4)`, taskID, k/len(t.Columns)+1, k%len(t.Columns)+1, text); err != nil {
					return err
				}
			}
			for k, text := range t.Steps {
				if _, err := tx.Exec(ctx, `INSERT INTO week_plan_steps (task_id, place, text, done) VALUES ($1::uuid, $2, $3, $4)`, taskID, k+1, text, k < t.DoneSteps); err != nil {
					return err
				}
			}
		}
	}
	if keys == nil || x.Insights+x.Progress+x.Challenges == "" {
		return nil
	}
	plain, err := proto.Marshal(&weekplansv1.StoredReflection{Insights: x.Insights, Progress: x.Progress, Challenges: x.Challenges})
	if err != nil {
		return err
	}
	value, err := keys.Seal(plain, aad(x.StudentID, planID))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO week_plan_reflections (plan_id, student_id, value_sealed) VALUES ($1::uuid, $2::uuid, $3)`, planID, x.StudentID, value)
	return err
}
