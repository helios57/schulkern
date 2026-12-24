package catalog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The workload bands of a level (slice 2D.25; REQ-CUST-ACAD-048; ADR-27): up to three bands of weekly hours per level in
// level_workload_bands. A level without rows, also one created after the migration, uses the defaults 16-18, 22-24 and 28 WS.

// LevelBandsAuditField is the field of the audit row of a change (action SETTINGS_CHANGED, subject the school, related the
// level): the bands before and after as settings.BandsJSON writes them.
const LevelBandsAuditField = "level_workload_bands"

// LevelBandsEventType is the live event of a change (scope school).
const LevelBandsEventType = "schulkern.epochs.v1.LevelBandsChanged"

// MaxLevelBands is the number of bands a level has at most.
const MaxLevelBands = 3

// maxBandTenths is the highest value numeric(3,1) holds: 99.9 WS.
const maxBandTenths = 999

// DefaultBands returns the bands a level has without its own: 16-18, 22-24 and 28 WS, in tenths of a WS.
func DefaultBands() []settings.Band { return append([]settings.Band(nil), settings.DefaultBands...) }

// LevelBands reads the bands of a level in tenths of a WS and whether they are its own; the defaults for a level without
// rows and for an empty level ID (a grade no level holds).
func LevelBands(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, levelID string) ([]settings.Band, bool, error) {
	if levelID == "" {
		return DefaultBands(), false, nil
	}
	rows, err := db.Query(ctx, `SELECT round(from_ws * 10)::integer, round(to_ws * 10)::integer FROM level_workload_bands
		WHERE level_id = $1::uuid ORDER BY position`, levelID)
	if err != nil {
		return nil, false, fmt.Errorf("epochs: reading the bands of a level: %w", err)
	}
	bands, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (settings.Band, error) {
		var b settings.Band
		return b, r.Scan(&b.From, &b.To)
	})
	if err != nil {
		return nil, false, fmt.Errorf("epochs: reading the bands of a level: %w", err)
	}
	if len(bands) == 0 {
		return DefaultBands(), false, nil
	}
	return bands, true, nil
}

// CleanLevelBands checks the bands of a level: none to three, each from above 0, not above its to and at most 99.9 WS.
func CleanLevelBands(bands []*epochsv1.LevelBand) ([]settings.Band, error) {
	if len(bands) > MaxLevelBands {
		return nil, status.Error(codes.InvalidArgument, "band")
	}
	out := make([]settings.Band, 0, len(bands))
	for _, b := range bands {
		from, to := int(b.GetFromTenths()), int(b.GetToTenths())
		if from <= 0 || to < from || to > maxBandTenths {
			return nil, status.Error(codes.InvalidArgument, "band")
		}
		out = append(out, settings.Band{From: from, To: to})
	}
	return out, nil
}

func levelBandsProto(id, name string, bands []settings.Band, own bool) *epochsv1.LevelBands {
	out := &epochsv1.LevelBands{LevelId: id, Name: name, Own: own}
	for _, b := range bands {
		out.Bands = append(out.Bands, &epochsv1.LevelBand{FromTenths: int32(b.From), ToTenths: int32(b.To)})
	}
	return out
}

// ListLevelWorkloadBands lists the bands of every level in the order of the levels' grades.
func (s *Service) ListLevelWorkloadBands(ctx context.Context, _ *epochsv1.ListLevelWorkloadBandsRequest) (*epochsv1.ListLevelWorkloadBandsResponse, error) {
	levels, err := settings.ReadLevels(ctx, s.pool)
	if err != nil {
		return nil, s.internal("listing the levels", err)
	}
	out := &epochsv1.ListLevelWorkloadBandsResponse{}
	for _, l := range levels {
		bands, own, err := LevelBands(ctx, s.pool, l.ID)
		if err != nil {
			return nil, s.internal("reading the bands of a level", err)
		}
		out.Levels = append(out.Levels, levelBandsProto(l.ID, l.Name, bands, own))
	}
	return out, nil
}

// SaveLevelWorkloadBands saves the whole list of the bands of one level, once per idempotency key; an empty list returns the
// level to the defaults. A change is one audit row and a live event; nobody is told and the plans keep their targets.
func (s *Service) SaveLevelWorkloadBands(ctx context.Context, req *epochsv1.SaveLevelWorkloadBandsRequest) (*epochsv1.SaveLevelWorkloadBandsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	key := req.GetIdempotencyKey()
	if _, err := uuid.Parse(key); err != nil {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	if _, err := uuid.Parse(req.GetLevelId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "level_id")
	}
	bands, err := CleanLevelBands(req.GetBands())
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := &epochsv1.SaveLevelWorkloadBandsResponse{}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, method string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &method)
		if err == nil {
			if owner != p.UserID || method != "SaveLevelWorkloadBands" {
				return errKeyReused
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// The level row is locked, so two saves of one level run one after the other.
		var name string
		err = tx.QueryRow(ctx, `SELECT name FROM school_levels WHERE level_id = $1::uuid FOR UPDATE`, req.GetLevelId()).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "level")
		}
		if err != nil {
			return err
		}
		before, own, err := LevelBands(ctx, tx, req.GetLevelId())
		if err != nil {
			return err
		}
		after := bands
		if len(after) == 0 {
			after = DefaultBands()
		}
		current := levelBandsProto("", "", before, own)
		if o := req.GetOpened(); o != nil && !proto.Equal(current, &epochsv1.LevelBands{Bands: o.GetBands(), Own: o.GetOwn()}) &&
			!proto.Equal(current, levelBandsProto("", "", after, len(bands) > 0)) {
			return ErrStale
		}
		if _, err := tx.Exec(ctx, `DELETE FROM level_workload_bands WHERE level_id = $1::uuid`, req.GetLevelId()); err != nil {
			return err
		}
		for i, b := range bands {
			if _, err := tx.Exec(ctx, `INSERT INTO level_workload_bands (level_id, position, from_ws, to_ws)
				VALUES ($1::uuid, $2, $3::numeric(3,1), $4::numeric(3,1))`, req.GetLevelId(), i+1, tenthsText(b.From), tenthsText(b.To)); err != nil {
				return err
			}
		}
		if settings.BandsJSON(before) != settings.BandsJSON(after) {
			if err := audit.Append(ctx, tx, now, audit.Entry{
				ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
				SubjectID: audit.SchoolID, RelatedID: req.GetLevelId(), Field: LevelBandsAuditField,
				Before: settings.BandsJSON(before), After: settings.BandsJSON(after),
			}); err != nil {
				return err
			}
			// A message of one string always marshals.
			payload, _ := proto.Marshal(&epochsv1.LevelBandsChanged{LevelId: req.GetLevelId()})
			if err := events.Append(ctx, tx, now, events.New{
				Scopes: []string{events.ScopeSchool}, Type: LevelBandsEventType, EntityID: req.GetLevelId(), RowVersion: now.UnixMicro(), Payload: payload,
			}); err != nil {
				return err
			}
		}
		out.Level, out.SavedAt = levelBandsProto(req.GetLevelId(), name, after, len(bands) > 0), timestamppb.New(now)
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, 'SaveLevelWorkloadBands', $3, $4)`, key, p.UserID, response, now)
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
	return nil, s.internal("saving the bands of a level", err)
}

// tenthsText is a value in tenths as a decimal ("15.5").
func tenthsText(n int) string {
	return strconv.Itoa(n/10) + "." + strconv.Itoa(int(math.Abs(float64(n%10))))
}

// AllLevelBands reads the own bands of every level that has some, by level ID, in tenths of a WS; a level missing from the map
// uses the defaults.
func AllLevelBands(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}) (map[string][]settings.Band, error) {
	rows, err := db.Query(ctx, `SELECT level_id::text, round(from_ws * 10)::integer, round(to_ws * 10)::integer FROM level_workload_bands
		ORDER BY level_id, position`)
	if err != nil {
		return nil, fmt.Errorf("epochs: reading the bands of the levels: %w", err)
	}
	defer rows.Close()
	out := map[string][]settings.Band{}
	for rows.Next() {
		var id string
		var b settings.Band
		if err := rows.Scan(&id, &b.From, &b.To); err != nil {
			return nil, fmt.Errorf("epochs: reading the bands of the levels: %w", err)
		}
		out[id] = append(out[id], b)
	}
	return out, rows.Err()
}
