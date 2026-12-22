package evaluation

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The evaluation of each level as a setting of the school (slice 2F.12; REQ-CUST-ACAD-051; UJ-17.S89, E73; board SettingsSchool).

// LevelsAuditField is the field of the audit row of a change (action SETTINGS_CHANGED, subject the school): the changed levels before and
// after as [{"level":"Mittelstufe","mode":"FEEDBACK"}], in the order of the levels.
const LevelsAuditField = "level_evaluations"

// LevelsEventType is the live event of a change (scope school).
const LevelsEventType = "schulkern.epochs.v1.LevelEvaluationsChanged"

var modeNames = map[epochsv1.LevelEvaluationMode]string{
	epochsv1.LevelEvaluationMode_LEVEL_EVALUATION_MODE_COMPLETION_SHEET:     ModeSheet,
	epochsv1.LevelEvaluationMode_LEVEL_EVALUATION_MODE_FEEDBACK:             ModeFeedback,
	epochsv1.LevelEvaluationMode_LEVEL_EVALUATION_MODE_FEEDBACK_YEAR_REPORT: ModeYearReport,
}

func modeProto(name string) epochsv1.LevelEvaluationMode {
	for k, v := range modeNames {
		if v == name {
			return k
		}
	}
	return epochsv1.LevelEvaluationMode_LEVEL_EVALUATION_MODE_COMPLETION_SHEET
}

// levelList is every level in the order of its grades with its evaluation.
func levelList(ctx context.Context, db catalog.DB) ([]*epochsv1.LevelEvaluation, error) {
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return nil, err
	}
	modes, err := levelModes(ctx, db)
	if err != nil {
		return nil, err
	}
	out := make([]*epochsv1.LevelEvaluation, 0, len(levels))
	shown, err := ShowsExcluded(ctx, db)
	if err != nil {
		return nil, err
	}
	for _, l := range levels {
		excluded := shown[l.ID]
		out = append(out, &epochsv1.LevelEvaluation{LevelId: l.ID, Name: l.Name, Mode: modeProto(modes[l.ID]), ShowsExcludedModules: &excluded})
	}
	return out, nil
}

// ShowsExcluded are the IDs of the levels whose reports list the modules that do not count (slice 2G.6; UJ-17.S108).
func ShowsExcluded(ctx context.Context, db catalog.DB) (map[string]bool, error) {
	rows, err := db.Query(ctx, `SELECT level_id::text FROM level_evaluations WHERE shows_excluded_modules`)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	var id string
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = true; return nil })
	return out, err
}

// ListLevelEvaluations lists the levels with their evaluation. See the contract in evaluation.proto.
func (s *Service) ListLevelEvaluations(ctx context.Context, _ *epochsv1.ListLevelEvaluationsRequest) (*epochsv1.ListLevelEvaluationsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionSettings); err != nil {
		return nil, err
	}
	levels, err := levelList(ctx, s.pool)
	if err != nil {
		return nil, s.done("listing the evaluations of the levels", err)
	}
	return &epochsv1.ListLevelEvaluationsResponse{Levels: levels}, nil
}

type auditedLevel struct {
	Level string `json:"level"`
	Mode  string `json:"mode,omitempty"`
	// Excluded: the reports list the modules that do not count (slice 2G.6); only in a row that changes it.
	Excluded *bool `json:"shows_excluded_modules,omitempty"`
}

func auditJSON(list []auditedLevel) string {
	b, _ := json.Marshal(list) // names and modes always marshal
	return string(b)
}

// SaveLevelEvaluation saves the evaluation of some levels. See the contract in evaluation.proto.
func (s *Service) SaveLevelEvaluation(ctx context.Context, req *epochsv1.SaveLevelEvaluationRequest) (*epochsv1.SaveLevelEvaluationResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionSettings); err != nil {
		return nil, err
	}
	type change struct {
		mode     string // "" leaves it
		excluded *bool  // nil leaves it
	}
	want := map[string]change{}
	for _, e := range req.GetLevels() {
		if _, twice := want[e.GetLevelId()]; twice || !isUUID(e.GetLevelId()) {
			return nil, status.Error(codes.InvalidArgument, "level_id")
		}
		mode, ok := modeNames[e.GetMode()]
		if !ok && (e.GetMode() != epochsv1.LevelEvaluationMode_LEVEL_EVALUATION_MODE_UNSPECIFIED || e.ShowsExcludedModules == nil) {
			return nil, status.Error(codes.InvalidArgument, "mode")
		}
		want[e.GetLevelId()] = change{mode, e.ShowsExcludedModules}
	}
	if len(want) == 0 {
		return nil, status.Error(codes.InvalidArgument, "level_id")
	}
	opened := map[string]*epochsv1.LevelEvaluation{}
	for _, e := range req.GetOpened() {
		opened[e.GetLevelId()] = e
	}
	out := &epochsv1.SaveLevelEvaluationResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveLevelEvaluation", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('level_evaluations'))`); err != nil {
			return err
		}
		levels, err := levelList(ctx, tx)
		if err != nil {
			return err
		}
		var before, after []auditedLevel
		known := 0
		for _, l := range levels {
			c, ok := want[l.LevelId]
			if !ok {
				continue
			}
			known++
			was, then := auditedLevel{Level: l.Name}, auditedLevel{Level: l.Name}
			m := modeNames[l.Mode]
			newMode, newMark := c.mode != "" && c.mode != m, c.excluded != nil && *c.excluded != l.GetShowsExcludedModules()
			// Two cards change one of the two each: only what this save changes is compared with what she saw.
			if seen, ok := opened[l.LevelId]; ok &&
				(newMode && seen.GetMode() != l.Mode || newMark && seen.ShowsExcludedModules != nil && seen.GetShowsExcludedModules() != l.GetShowsExcludedModules()) {
				return catalog.ErrStale
			}
			if newMode {
				was.Mode, then.Mode = m, c.mode
				if err := SetLevel(ctx, tx, now, p.UserID, l.LevelId, c.mode); err != nil {
					return err
				}
			}
			if newMark {
				was.Excluded, then.Excluded = l.ShowsExcludedModules, c.excluded
				if err := setShowsExcluded(ctx, tx, now, p.UserID, l.LevelId, *c.excluded); err != nil {
					return err
				}
			}
			if was != then {
				before, after = append(before, was), append(after, then)
			}
		}
		if known != len(want) {
			return status.Error(codes.NotFound, "level")
		}
		if len(after) > 0 {
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
				SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: LevelsAuditField, Before: auditJSON(before), After: auditJSON(after)}); err != nil {
				return err
			}
			payload, err := proto.Marshal(&epochsv1.LevelEvaluationsChanged{})
			if err != nil {
				return err
			}
			if err := events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: LevelsEventType, EntityID: audit.SchoolID,
				RowVersion: now.UnixMicro(), Payload: payload}); err != nil {
				return err
			}
		}
		out.SavedAt = timestamppb.New(now)
		out.Levels, err = levelList(ctx, tx)
		return err
	})
	if err != nil {
		return nil, s.done("saving the evaluation of a level", err)
	}
	return out, nil
}

// SetLevel writes the evaluation of a level, by a person or "" for the demo's seed.
func SetLevel(ctx context.Context, tx pgx.Tx, now time.Time, by, level, mode string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO level_evaluations (level_id, mode, updated_by, updated_at) VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, $4)
		ON CONFLICT (level_id) DO UPDATE SET mode = EXCLUDED.mode, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`, level, mode, by, now)
	return err
}

// setShowsExcluded writes whether the reports of a level list the modules that do not count; a level without a row keeps completion sheets.
func setShowsExcluded(ctx context.Context, tx pgx.Tx, now time.Time, by, level string, shown bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO level_evaluations (level_id, mode, shows_excluded_modules, updated_by, updated_at) VALUES ($1::uuid, $2, $3, $4::uuid, $5)
		ON CONFLICT (level_id) DO UPDATE SET shows_excluded_modules = EXCLUDED.shows_excluded_modules, updated_by = EXCLUDED.updated_by,
		       updated_at = EXCLUDED.updated_at`, level, ModeSheet, shown, by, now)
	return err
}

// GetMyEvaluation tells the student and her guardians whether she has completions. See the contract in evaluation.proto.
func (s *Service) GetMyEvaluation(ctx context.Context, req *epochsv1.GetMyEvaluationRequest) (*epochsv1.GetMyEvaluationResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := allowed(p, authz.ActionPlanBuild); err != nil {
		return nil, err
	}
	student := req.GetStudentId()
	if student != "" && !isUUID(student) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	now := s.clock.Now()
	if student == "" {
		if err := s.pool.QueryRow(ctx, `SELECT coalesce((SELECT student_id::text FROM students WHERE user_id = $1::uuid), '')`, p.UserID).Scan(&student); err != nil {
			return nil, s.done("finding the student", err)
		}
	}
	if student == "" {
		return nil, status.Error(codes.PermissionDenied, "student")
	}
	circle, err := catalog.CircleOf(ctx, s.pool, catalog.Day(now), student)
	if err != nil {
		return nil, s.done("reading the circle", err)
	}
	if !slices.Contains(circle, p.UserID) {
		return nil, status.Error(codes.PermissionDenied, "student")
	}
	has, err := HasCompletions(ctx, s.pool, now, student)
	if err != nil {
		return nil, s.done("reading the evaluation of a student", err)
	}
	return &epochsv1.GetMyEvaluationResponse{Completions: has}, nil
}

// levelModes reads the evaluation of every level that has one of its own.
func levelModes(ctx context.Context, db catalog.DB) (map[string]string, error) {
	rows, err := db.Query(ctx, `SELECT level_id::text, mode FROM level_evaluations`)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var level, mode string
	_, err = pgx.ForEachRow(rows, []any{&level, &mode}, func() error {
		out[level] = mode
		return nil
	})
	return out, err
}

// HasCompletions tells whether the student has completion sheets today or in an epoch of the school year
// (in the summer the one that ended) that has started.
func HasCompletions(ctx context.Context, db catalog.DB, now time.Time, student string) (bool, error) {
	today := catalog.Day(now)
	day, err := catalog.SchoolDay(ctx, db, today)
	if err != nil {
		return false, err
	}
	m, err := modesOn(ctx, db, day, day, day, today, student)
	if err != nil || !m.Feedback(student) {
		return err == nil, err
	}
	year, ok, err := catalog.SchoolYearOf(ctx, db, today)
	if err != nil || !ok {
		return false, err
	}
	list, err := catalog.List(ctx, db, year.ID)
	if err != nil {
		return false, err
	}
	for _, e := range list {
		if e.First.After(today) {
			continue
		}
		m, err := ModesIn(ctx, db, now, e, student)
		if err != nil || !m.Feedback(student) {
			return err == nil, err
		}
	}
	return false, nil
}
