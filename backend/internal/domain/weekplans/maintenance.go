package weekplans

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// MaxKeepYears is the longest time a school keeps the plans of a child who has left.
const MaxKeepYears = 10

// KeepField is the field of the audit row of a changed time (action SETTINGS_CHANGED).
const KeepField = "week_plan_keep_years"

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
