package weekplans

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// AuditField is the field of the audit row of a changed level (action SETTINGS_CHANGED): "<level>: true · <areas>".
const AuditField = "week_plan_level"

// Settings implements WeekPlanSettingsService: the school admin alone (authz).
type Settings struct {
	weekplansv1.UnimplementedWeekPlanSettingsServiceServer
	run command.Runner
}

// Settings returns the service of the settings.
func (s *Service) Settings() *Settings { return &Settings{run: s.run} }

// readLevels is every level in the order of its grades with its setting.
func readLevels(ctx context.Context, tx pgx.Tx) ([]*weekplansv1.WeekPlanLevel, error) {
	levels, err := settings.ReadLevels(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT level_id::text, enabled, areas, row_version FROM week_plan_levels`)
	if err != nil {
		return nil, fmt.Errorf("weekplans: reading the levels: %w", err)
	}
	stored, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*weekplansv1.WeekPlanLevel, error) {
		x := &weekplansv1.WeekPlanLevel{}
		return x, r.Scan(&x.LevelId, &x.Enabled, &x.Areas, &x.RowVersion)
	})
	if err != nil {
		return nil, fmt.Errorf("weekplans: reading the levels: %w", err)
	}
	var out []*weekplansv1.WeekPlanLevel
	for _, l := range levels {
		x := &weekplansv1.WeekPlanLevel{LevelId: l.ID}
		if at := slices.IndexFunc(stored, func(s *weekplansv1.WeekPlanLevel) bool { return s.LevelId == l.ID }); at >= 0 {
			x = stored[at]
		}
		x.Name = l.Name
		out = append(out, x)
	}
	return out, nil
}

// ListWeekPlanLevels lists the levels. See the contract in weekplans.proto.
func (s *Settings) ListWeekPlanLevels(ctx context.Context, _ *weekplansv1.ListWeekPlanLevelsRequest) (*weekplansv1.ListWeekPlanLevelsResponse, error) {
	out := &weekplansv1.ListWeekPlanLevelsResponse{}
	if err := s.run.Read(ctx, "reading the levels with week plans", func(tx pgx.Tx, _ time.Time) (err error) {
		out.Levels, err = readLevels(ctx, tx)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// checkTemplate reads the typed areas of a level.
func checkTemplate(list []string, enabled bool) ([]string, error) {
	areas, seen := []string{}, map[string]bool{}
	for _, text := range list {
		name, err := command.Name("areas", text, maxName)
		if err != nil || seen[strings.ToLower(name)] {
			return nil, command.Invalid("areas")
		}
		seen[strings.ToLower(name)] = true
		areas = append(areas, name)
	}
	if len(areas) > MaxAreas || enabled && len(areas) == 0 {
		return nil, command.Invalid("areas")
	}
	return areas, nil
}

// SaveWeekPlanLevel changes a level. See the contract in weekplans.proto.
func (s *Settings) SaveWeekPlanLevel(ctx context.Context, req *weekplansv1.SaveWeekPlanLevelRequest) (*weekplansv1.SaveWeekPlanLevelResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetLevelId()) {
		return nil, command.Invalid("level_id")
	}
	areas, err := checkTemplate(req.GetAreas(), req.GetEnabled())
	if err != nil {
		return nil, err
	}
	out := &weekplansv1.SaveWeekPlanLevelResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveWeekPlanLevel", out, func(tx pgx.Tx, now time.Time) error {
		// Two saves run one after the other, so the audit row names the true value before.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('week_plan_levels'))`); err != nil {
			return err
		}
		levels, err := readLevels(ctx, tx)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(levels, func(l *weekplansv1.WeekPlanLevel) bool { return strings.EqualFold(l.LevelId, req.GetLevelId()) })
		if at < 0 {
			return command.Missing("level")
		}
		l := levels[at]
		if l.RowVersion != req.GetRowVersion() {
			return command.Stale()
		}
		if out.RowVersion = l.RowVersion; l.Enabled == req.GetEnabled() && slices.Equal(l.Areas, areas) {
			return nil
		}
		text := func(on bool, areas []string) string {
			return l.Name + ": " + strconv.FormatBool(on) + " · " + strings.Join(areas, ", ")
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
			Field: AuditField, Before: text(l.Enabled, l.Areas), After: text(req.GetEnabled(), areas)}); err != nil {
			return err
		}
		if out.RowVersion, err = SetLevel(ctx, tx, l.LevelId, req.GetEnabled(), areas); err != nil {
			return err
		}
		return tell(ctx, tx, now, &weekplansv1.WeekPlansChanged{}, l.LevelId, events.ScopeSchool)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// SetLevel writes whether a level works with week plans and its areas, and returns the version; also for the fixtures and the demo (internal/seed).
func SetLevel(ctx context.Context, tx pgx.Tx, levelID string, enabled bool, areas []string) (version int64, err error) {
	if err := tx.QueryRow(ctx, `
		INSERT INTO week_plan_levels (level_id, enabled, areas) VALUES ($1::uuid, $2, $3)
		ON CONFLICT (level_id) DO UPDATE SET enabled = EXCLUDED.enabled, areas = EXCLUDED.areas, row_version = week_plan_levels.row_version + 1 RETURNING row_version`,
		levelID, enabled, areas).Scan(&version); err != nil {
		return 0, fmt.Errorf("weekplans: saving a level: %w", err)
	}
	return version, nil
}
