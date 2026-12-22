package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The coaching settings of a time grid (slice 2F.9c; REQ-CUST-ACAD-054; UJ-17.S90, E74; ADR-27, DATA-MODEL §4): whether coaches
// enter coaching appointments in the grid (default off), the windows that take offerings in which coaching may lie, the most
// appointments a student has per week and whether the guardians are told. A grid without a row reads as off. Saving changes
// nothing that exists: appointments, the windows and the offerings stay; a later appointment follows the new settings.

// CoachingAuditField is the field of the audit row of a change (action SETTINGS_CHANGED, subject the school, related the grid):
// the settings before and after as coachingAudit.
const CoachingAuditField = "coaching_settings"

// CoachingEventType is the live event of a change (scope school).
const CoachingEventType = "schulkern.epochs.v1.CoachingSettingsChanged"

// MaxCoachingPerWeek is the highest maximum of appointments per student and week.
const MaxCoachingPerWeek = 10

// coachingAudit is a grid's settings as an audit row shows them.
type coachingAudit struct {
	Grid    string `json:"grid"`
	Enabled bool   `json:"enabled"`
	Windows int    `json:"windows"`
	Max     int32  `json:"max"`
	Notify  bool   `json:"notify"`
}

// CoachingOf reads the settings of one grid, or of every grid for an empty gridID: the default grid first, then by name. A grid
// without a row is off with the guardians told; the marked windows are those of kind MODULE, by weekday and position.
func CoachingOf(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, gridID string) ([]*epochsv1.CoachingSettings, error) {
	rows, err := db.Query(ctx, `
		SELECT g.time_grid_id::text, coalesce(s.enabled, false), coalesce(s.max_per_week, 0)::int, coalesce(s.notify_guardians, true)
		FROM time_grids g LEFT JOIN coaching_grid_settings s ON s.grid_id = g.time_grid_id
		WHERE $1 = '' OR g.time_grid_id::text = $1
		ORDER BY g.is_default DESC, g.name COLLATE "und-x-icu", g.time_grid_id`, gridID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.CoachingSettings, error) {
		var c epochsv1.CoachingSettings
		return &c, r.Scan(&c.GridId, &c.Enabled, &c.MaxPerWeek, &c.NotifyGuardians)
	})
	if err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT w.grid_id::text, w.time_window_id::text FROM coaching_windows c JOIN time_windows w ON w.time_window_id = c.window_id
		WHERE w.kind = 'MODULE' AND ($1 = '' OR w.grid_id::text = $1) ORDER BY w.weekday, w.position`, gridID)
	if err != nil {
		return nil, err
	}
	type mark struct{ grid, window string }
	marks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (mark, error) {
		var m mark
		return m, r.Scan(&m.grid, &m.window)
	})
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		for _, m := range marks {
			if m.grid == c.GridId {
				c.WindowIds = append(c.WindowIds, m.window)
			}
		}
	}
	return list, nil
}

// ListCoachingSettings returns the settings of one grid or of every grid. Every signed-in role reads them.
func (s *Service) ListCoachingSettings(ctx context.Context, req *epochsv1.ListCoachingSettingsRequest) (*epochsv1.ListCoachingSettingsResponse, error) {
	if _, ok := session.PrincipalFrom(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if _, err := uuid.Parse(req.GetGridId()); req.GetGridId() != "" && err != nil {
		return nil, status.Error(codes.InvalidArgument, "grid")
	}
	list, err := CoachingOf(ctx, s.pool, req.GetGridId())
	if err != nil {
		return nil, s.internal("listing the coaching settings")
	}
	if req.GetGridId() != "" && len(list) == 0 {
		return nil, status.Error(codes.NotFound, "grid")
	}
	return &epochsv1.ListCoachingSettingsResponse{Settings: list}, nil
}

// SaveCoachingSettings saves the settings of one grid, once per idempotency key: one audit row and a live event when they
// changed, no notice.
func (s *Service) SaveCoachingSettings(ctx context.Context, req *epochsv1.SaveCoachingSettingsRequest) (*epochsv1.SaveCoachingSettingsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	key := req.GetIdempotencyKey()
	if _, err := uuid.Parse(key); err != nil {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	want := req.GetSettings()
	grid := want.GetGridId()
	if _, err := uuid.Parse(grid); err != nil {
		return nil, status.Error(codes.InvalidArgument, "grid")
	}
	if want.GetMaxPerWeek() < 0 || want.GetMaxPerWeek() > MaxCoachingPerWeek {
		return nil, status.Error(codes.InvalidArgument, "max_per_week")
	}
	marked := slices.Clone(want.GetWindowIds())
	slices.Sort(marked)
	marked = slices.Compact(marked)
	for _, w := range marked {
		if _, err := uuid.Parse(w); err != nil {
			return nil, status.Error(codes.InvalidArgument, "window")
		}
	}
	now := s.clock.Now()
	out := &epochsv1.SaveCoachingSettingsResponse{SavedAt: timestamppb.New(now)}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, method string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &method)
		if err == nil {
			if owner != p.UserID || method != "SaveCoachingSettings" {
				return errKeyReused
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// The grid row is locked, so two saves of one grid run one after the other.
		var name string
		err = tx.QueryRow(ctx, `SELECT name FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, grid).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "grid")
		}
		if err != nil {
			return err
		}
		prev, err := CoachingOf(ctx, tx, grid)
		if err != nil {
			return err
		}
		before := prev[0]
		if req.GetOpened() != nil && !sameCoaching(before, req.GetOpened()) && !sameCoaching(before, want) {
			return ErrStale
		}
		kinds, err := windowKinds(ctx, tx, grid)
		if err != nil {
			return err
		}
		for _, w := range marked {
			switch kinds[w] {
			case "":
				return status.Error(codes.InvalidArgument, "window")
			case "FIXED":
				return status.Error(codes.InvalidArgument, "coaching_fixed_block")
			}
		}
		after := &epochsv1.CoachingSettings{GridId: grid, Enabled: want.GetEnabled(), WindowIds: marked, MaxPerWeek: want.GetMaxPerWeek(), NotifyGuardians: want.GetNotifyGuardians()}
		ordered, err := orderedWindows(ctx, tx, grid, marked)
		if err != nil {
			return err
		}
		after.WindowIds = ordered
		if !sameCoaching(before, after) {
			if _, err := tx.Exec(ctx, `
				INSERT INTO coaching_grid_settings (grid_id, enabled, max_per_week, notify_guardians, updated_by, updated_at)
				VALUES ($1::uuid, $2, nullif($3, 0), $4, $5::uuid, $6)
				ON CONFLICT (grid_id) DO UPDATE SET enabled = $2, max_per_week = nullif($3, 0), notify_guardians = $4,
					updated_by = $5::uuid, updated_at = $6`,
				grid, after.Enabled, after.MaxPerWeek, after.NotifyGuardians, p.UserID, now); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM coaching_windows WHERE window_id IN (SELECT time_window_id FROM time_windows WHERE grid_id = $1::uuid)`, grid); err != nil {
				return err
			}
			for _, w := range marked {
				if _, err := tx.Exec(ctx, `INSERT INTO coaching_windows (window_id) VALUES ($1::uuid)`, w); err != nil {
					return err
				}
			}
			was, _ := json.Marshal(coachingAuditOf(name, before))
			is, _ := json.Marshal(coachingAuditOf(name, after))
			if err := audit.Append(ctx, tx, now, audit.Entry{
				ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
				SubjectID: audit.SchoolID, RelatedID: grid, Field: CoachingAuditField, Before: string(was), After: string(is),
			}); err != nil {
				return err
			}
			// A message of one string always marshals.
			payload, _ := proto.Marshal(&epochsv1.CoachingSettingsChanged{GridId: grid})
			if err := events.Append(ctx, tx, now, events.New{
				Scopes: []string{events.ScopeSchool}, Type: CoachingEventType, EntityID: grid, RowVersion: now.UnixMicro(), Payload: payload,
			}); err != nil {
				return err
			}
		}
		out.Settings = after
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, 'SaveCoachingSettings', $3, $4)`, key, p.UserID, response, now)
		return err
	})
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, errKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	if _, isStatus := status.FromError(err); isStatus && status.Code(err) != codes.Unknown {
		return nil, err
	}
	return nil, s.internal("saving the coaching settings")
}

// windowKinds maps the windows of a grid to their kind (MODULE or FIXED).
func windowKinds(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, grid string) (map[string]string, error) {
	rows, err := db.Query(ctx, `SELECT time_window_id::text, kind FROM time_windows WHERE grid_id = $1::uuid`, grid)
	if err != nil {
		return nil, err
	}
	type kind struct{ id, kind string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (kind, error) {
		var k kind
		return k, r.Scan(&k.id, &k.kind)
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(list))
	for _, k := range list {
		out[k.id] = k.kind
	}
	return out, nil
}

// orderedWindows returns the given windows of a grid by weekday and position, as CoachingOf lists them.
func orderedWindows(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, grid string, ids []string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT time_window_id::text FROM time_windows WHERE grid_id = $1::uuid AND time_window_id::text = ANY($2) ORDER BY weekday, position`, grid, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// sameCoaching reports whether two settings of a grid are the same.
func sameCoaching(a, b *epochsv1.CoachingSettings) bool {
	x, y := slices.Clone(a.GetWindowIds()), slices.Clone(b.GetWindowIds())
	slices.Sort(x)
	slices.Sort(y)
	return a.GetEnabled() == b.GetEnabled() && a.GetMaxPerWeek() == b.GetMaxPerWeek() &&
		a.GetNotifyGuardians() == b.GetNotifyGuardians() && slices.Equal(x, y)
}

func coachingAuditOf(name string, c *epochsv1.CoachingSettings) coachingAudit {
	return coachingAudit{Grid: name, Enabled: c.GetEnabled(), Windows: len(c.GetWindowIds()), Max: c.GetMaxPerWeek(), Notify: c.GetNotifyGuardians()}
}
