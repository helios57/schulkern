package weekplans

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// MaxKeepYears is the longest time a school keeps the plans of a child who has left.
const MaxKeepYears = 10

// KeepField is the field of the audit row of a changed time (action SETTINGS_CHANGED).
const KeepField = "week_plan_keep_years"

// keepYears reads how many years the plans stay after a child has left, and the version.
func keepYears(ctx context.Context, db command.Querier) (years int, version int64, err error) {
	if err = db.QueryRow(ctx, `SELECT keep_years, row_version FROM week_plan_settings`).Scan(&years, &version); err != nil {
		err = fmt.Errorf("weekplans: reading how long the plans stay: %w", err)
	}
	return years, version, err
}

// goneOn is the day on which the plans of a child who left on her last day are deleted.
func goneOn(last time.Time, years int) time.Time { return last.AddDate(years, 0, 1) }

// GetWeekPlanSettings reads the settings. See the contract in weekplans.proto.
func (s *Settings) GetWeekPlanSettings(ctx context.Context, _ *weekplansv1.GetWeekPlanSettingsRequest) (*weekplansv1.GetWeekPlanSettingsResponse, error) {
	out := &weekplansv1.GetWeekPlanSettingsResponse{}
	if err := s.run.Read(ctx, "reading the settings of the week plans", func(tx pgx.Tx, _ time.Time) error {
		years, version, err := keepYears(ctx, tx)
		out.KeepYears, out.RowVersion = int32(years), version
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveWeekPlanSettings changes them. See the contract in weekplans.proto.
func (s *Settings) SaveWeekPlanSettings(ctx context.Context, req *weekplansv1.SaveWeekPlanSettingsRequest) (*weekplansv1.SaveWeekPlanSettingsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	want := int(req.GetKeepYears())
	if want < 1 || want > MaxKeepYears {
		return nil, command.Invalid("keep_years")
	}
	out := &weekplansv1.SaveWeekPlanSettingsResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveWeekPlanSettings", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM week_plan_settings FOR UPDATE`); err != nil {
			return err
		}
		was, version, err := keepYears(ctx, tx)
		if err != nil {
			return err
		}
		if version != req.GetRowVersion() {
			return command.Stale()
		}
		if was == want {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE week_plan_settings SET keep_years = $1, row_version = row_version + 1`, want); err != nil {
			return err
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
			Field: KeepField, Before: strconv.Itoa(was), After: strconv.Itoa(want)})
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// Maintain deletes the week plans of the children who left longer ago than the school keeps them, with everything in them, and the pictures that no task and no
// collection has any more. It is the feature's nightly maintenance, whether the feature is on or off. One child is one transaction, so a run that is interrupted
// goes on the next night. Only who has left for certain counts (attending.At): between two school years nothing runs out.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	fail := func(err error) error { return fmt.Errorf("weekplans: maintenance: %w", err) }
	years, _, err := keepYears(ctx, pool)
	if err != nil {
		return err
	}
	today := command.Today(now)
	_, left, err := attending.At(ctx, pool, today)
	if err != nil {
		return fail(err)
	}
	var due []string
	for id, x := range left {
		if !goneOn(x.Last, years).After(today) {
			due = append(due, id)
		}
	}
	rows, err := pool.Query(ctx, `SELECT DISTINCT student_id::text FROM week_plans WHERE student_id = ANY($1::uuid[]) ORDER BY 1`, due)
	if err != nil {
		return fail(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fail(err)
	}
	for _, id := range ids {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
				return err
			}
			// The tasks first: they name the areas, which go with the plans.
			if _, err := tx.Exec(ctx, `DELETE FROM week_plan_tasks WHERE plan_id IN (SELECT plan_id FROM week_plans WHERE student_id = $1::uuid)`, id); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM week_plans WHERE student_id = $1::uuid`, id)
			return err
		}); err != nil {
			return fail(err)
		}
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return forgetPictures(ctx, tx, now) }); err != nil {
		return fail(err)
	}
	return nil
}

// forgetPictures removes the pictures that nothing has any more. They are held before it looks a second time: a save that takes one meanwhile holds it too.
func forgetPictures(ctx context.Context, tx pgx.Tx, now time.Time) error {
	const unused = `NOT x.school AND x.uploaded_at <= $1 AND NOT EXISTS (SELECT 1 FROM week_plan_tasks t WHERE t.picture_id = x.picture_id)`
	before := now.Add(-waitingFor)
	rows, err := tx.Query(ctx, `SELECT x.picture_id::text FROM week_plan_pictures x WHERE `+unused+` ORDER BY 1 FOR UPDATE SKIP LOCKED`, before)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(ids) == 0 {
		return err
	}
	if rows, err = tx.Query(ctx, `DELETE FROM week_plan_pictures x WHERE `+unused+` AND x.picture_id = ANY($2::uuid[]) RETURNING x.file_sha256`, before, ids); err != nil {
		return err
	}
	files, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	return blob.MarkUnused(ctx, tx, now, files)
}
