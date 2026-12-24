package catalog

// The level and the site that *Alle Module der Schule* and the offerings of an epoch are narrowed to (slice 2E.8;
// REQ-CUST-ACAD-049; UJ-16.S43, S44, E35, E36; ADR-27). A teacher and the school admin keep one choice each in
// catalog_scopes (a level and a site, either all); without a row it follows from the class she is class teacher of.
// The choice stands for the time grids that students of that level at that site use, so an offering matches by the
// grid it sits on.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Scope is the level and the site of a catalog view; LevelID and SiteID are "" for all. Chosen is true for a saved choice.
type Scope struct {
	LevelID, SiteID string
	Chosen          bool
}

// Narrows reports whether the scope limits anything.
func (s Scope) Narrows() bool { return s.LevelID != "" || s.SiteID != "" }

// Proto is the scope as the lists answer it.
func (s Scope) Proto() *epochsv1.CatalogScope {
	return &epochsv1.CatalogScope{LevelId: s.LevelID, SiteId: s.SiteID, Chosen: s.Chosen}
}

// Reader is what the scope reads from: the pool or a transaction.
type Reader interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// HasScope reports whether the caller has a catalog scope at all: every teacher and the school admin; the secretary has none.
func HasScope(p session.Principal) bool {
	return authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionCatalogScope)
}

// ScopeOf is the scope of a teacher or the school admin on a day: her saved choice, else the one her class gives. The
// second result is false for a caller without a scope (the secretary): her lists are not narrowed.
func ScopeOf(ctx context.Context, db Reader, p session.Principal, today time.Time) (Scope, bool, error) {
	if !HasScope(p) {
		return Scope{}, false, nil
	}
	var level, site *string
	err := db.QueryRow(ctx, `SELECT level_id::text, site_id::text FROM catalog_scopes WHERE user_id = $1::uuid`, p.UserID).Scan(&level, &site)
	switch {
	case err == nil:
		return Scope{LevelID: deref(level), SiteID: deref(site), Chosen: true}, true, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return Scope{}, false, fmt.Errorf("catalog: reading the scope: %w", err)
	}
	def, err := classScope(ctx, db, p.UserID, today)
	return def, err == nil, err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// classScope is the scope that follows from the classes of the school year that holds the day of which the person is
// class teacher: the site of the class and the level of its students' grades (or the level set by hand); several
// classes that differ in one of them give all for that one, and no class gives all and all.
func classScope(ctx context.Context, db Reader, userID string, today time.Time) (Scope, error) {
	rows, err := db.Query(ctx, `
		SELECT c.class_id::text, coalesce(coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, ''),
		       coalesce((SELECT array_agg(DISTINCT e.grade::int ORDER BY e.grade::int) FROM student_enrollments e
		                 WHERE e.class_id = c.class_id AND e.active_period @> $2::date), '{}')
		FROM classes c JOIN academic_years y USING (academic_year_id)
		WHERE c.class_teacher_user_id = $1::uuid AND y.period @> $2::date AND c.archived_at IS NULL
		ORDER BY c.class_id`, userID, today.Format(time.DateOnly))
	if err != nil {
		return Scope{}, fmt.Errorf("catalog: reading the classes of a teacher: %w", err)
	}
	type class struct {
		ID, Site string
		Grades   []int32
	}
	classes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (class, error) {
		var c class
		return c, r.Scan(&c.ID, &c.Site, &c.Grades)
	})
	if err != nil {
		return Scope{}, fmt.Errorf("catalog: reading the classes of a teacher: %w", err)
	}
	if len(classes) == 0 {
		return Scope{}, nil
	}
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return Scope{}, err
	}
	hand, err := settings.HandOfClasses(ctx, db, today)
	if err != nil {
		return Scope{}, err
	}
	var sites, held []string
	for _, c := range classes {
		sites = append(sites, c.Site)
		grades := c.Grades
		var byHand []string
		if h, ok := hand[c.ID]; ok {
			grades, byHand = h.Grades, h.Levels
		}
		for _, g := range grades {
			held = append(held, settings.LevelIDOf(levels, int(g)))
		}
		held = append(held, byHand...)
	}
	return Scope{LevelID: only(held), SiteID: only(sites)}, nil
}

// only is the one value every entry has, or "" for none, an empty entry or two different ones.
func only(values []string) string {
	if len(values) == 0 || values[0] == "" {
		return ""
	}
	for _, v := range values {
		if v != values[0] {
			return ""
		}
	}
	return values[0]
}

// ScopeGrids are the IDs of the time grids that the students of the scope's levels at its sites use (the rule of
// student_grid_id: the most specific match), or nil when the scope narrows nothing: all levels and all sites, or a choice that
// reaches every grid of the school (a school with one grid). A level or site of all stands for every level or site of the school
// (and a grade no level holds).
func ScopeGrids(ctx context.Context, db Reader, sc Scope) ([]string, error) {
	if !sc.Narrows() {
		return nil, nil
	}
	rows, err := db.Query(ctx, `
		SELECT time_grid_id::text, coalesce(site_id::text, ''), coalesce(level_id::text, ''), is_default FROM time_grids`)
	if err != nil {
		return nil, fmt.Errorf("catalog: reading the time grids: %w", err)
	}
	grids, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (settings.Grid, error) {
		var g settings.Grid
		return g, r.Scan(&g.ID, &g.SiteID, &g.LevelID, &g.Default)
	})
	if err != nil {
		return nil, fmt.Errorf("catalog: reading the time grids: %w", err)
	}
	levels, err := ids(ctx, db, `SELECT level_id::text FROM school_levels`, sc.LevelID, true)
	if err != nil {
		return nil, err
	}
	sites, err := ids(ctx, db, `SELECT site_id::text FROM sites`, sc.SiteID, false)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, site := range sites {
		for _, level := range levels {
			if id := settings.GridFor(grids, site, level); id != "" && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	if len(out) >= len(grids) {
		return nil, nil
	}
	return out, nil
}

// ids is the one value given, or every ID the query reads; all of them also stand for "" when noValue (a grade no level holds)
// or when the school has none.
func ids(ctx context.Context, db Reader, query, one string, noValue bool) ([]string, error) {
	if one != "" {
		return []string{one}, nil
	}
	rows, err := db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("catalog: reading the levels and sites: %w", err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("catalog: reading the levels and sites: %w", err)
	}
	if noValue || len(all) == 0 {
		all = append(all, "")
	}
	return all, nil
}

// SetCatalogScope saves the caller's level and site once per idempotency key; a level or site that does not exist is NOT_FOUND.
func (s *Service) SetCatalogScope(ctx context.Context, req *epochsv1.SetCatalogScopeRequest) (*epochsv1.SetCatalogScopeResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if !HasScope(p) {
		return nil, status.Error(codes.PermissionDenied, "catalog_scope")
	}
	key := req.GetIdempotencyKey()
	if _, err := uuid.Parse(key); err != nil {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	for field, id := range map[string]string{"level_id": req.GetLevelId(), "site_id": req.GetSiteId()} {
		if _, err := uuid.Parse(id); id != "" && err != nil {
			return nil, status.Error(codes.InvalidArgument, field)
		}
	}
	now := s.clock.Now()
	out := &epochsv1.SetCatalogScopeResponse{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, method string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &method)
		if err == nil {
			if owner != p.UserID || method != "SetCatalogScope" {
				return errKeyReused
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// The rows are locked while the choice is written, so a level or site removed at the same moment is not saved.
		for _, ref := range []struct{ table, key, id, name string }{
			{"school_levels", "level_id", req.GetLevelId(), "level"}, {"sites", "site_id", req.GetSiteId(), "site"},
		} {
			if ref.id == "" {
				continue
			}
			var found string
			err := tx.QueryRow(ctx, `SELECT `+ref.key+`::text FROM `+ref.table+` WHERE `+ref.key+` = $1::uuid FOR SHARE`, ref.id).Scan(&found)
			if errors.Is(err, pgx.ErrNoRows) {
				return status.Error(codes.NotFound, ref.name)
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO catalog_scopes (user_id, level_id, site_id, updated_at) VALUES ($1::uuid, $2::uuid, $3::uuid, $4)
			ON CONFLICT (user_id) DO UPDATE SET level_id = EXCLUDED.level_id, site_id = EXCLUDED.site_id, updated_at = EXCLUDED.updated_at`,
			p.UserID, nilIfEmpty(req.GetLevelId()), nilIfEmpty(req.GetSiteId()), now); err != nil {
			return err
		}
		out.Scope = Scope{LevelID: req.GetLevelId(), SiteID: req.GetSiteId(), Chosen: true}.Proto()
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, 'SetCatalogScope', $3, $4)`, key, p.UserID, response, now)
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
	return nil, s.internal("saving the catalog scope", err)
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
