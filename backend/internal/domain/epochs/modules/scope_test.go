package modules_test

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func titles(ms []*epochsv1.Module) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Title)
	}
	slices.Sort(out)
	return out
}

// UJ-16.S43, S44, E35, E36 (REQ-CUST-ACAD-049): *Alle Module der Schule* of a teacher and the school admin is narrowed to the modules
// with an offering that is not cancelled on the grids of the chosen level and site, and her own modules stay; Lukas Meier's class
// gives him Primarschule until he chooses; the secretary has no scope and no narrowing.
func TestListAllModules_narrowedToALevelAndSite(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	primary := s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`)
	secondary := s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Orientierungsschule'`)
	gPrimary := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Primar', $1::uuid) RETURNING time_grid_id::text`, primary)
	gSecondary := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Ober', $1::uuid) RETURNING time_grid_id::text`, secondary)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	offer := func(title, grid, state string) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at, grid_id)
			SELECT module_id, $2::uuid, $3, CASE WHEN $3 = 'DRAFT' THEN NULL ELSE now() END, now(), now(), $4::uuid FROM modules WHERE title = $1`,
			title, epoch, state, grid); err != nil {
			t.Fatal(err)
		}
	}
	offer("Zeichnen", gPrimary, "RELEASED")
	offer("Theater", gSecondary, "RELEASED")
	offer("Englisch A2", gSecondary, "CANCELLED")
	offer("Töpfern", s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`), "RELEASED")

	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas, karin := s.as(lukasID), s.as(s.only(authz.RoleSchoolAdmin, 0))
	andrea := s.as(s.only(authz.RoleSecretary, authz.RoleSchoolAdmin))
	own := []string{"Geometrie: Dreiecke", "Holzwerkstatt I", "Holzwerkstatt II", "Holzwerkstatt III", "Mathematik: Prozentrechnen"}
	with := func(extra ...string) []string {
		out := append(slices.Clone(own), extra...)
		slices.Sort(out)
		return out
	}
	list := func(c context.Context, archived bool) *epochsv1.ListAllModulesResponse {
		t.Helper()
		out, err := s.svc.ListAllModules(c, &epochsv1.ListAllModulesRequest{Archived: archived, ApplyScope: true})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	choose := func(level string) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO catalog_scopes (user_id, level_id, updated_at) VALUES ($1::uuid, nullif($2, '')::uuid, now())
			ON CONFLICT (user_id) DO UPDATE SET level_id = EXCLUDED.level_id`, lukasID, level); err != nil {
			t.Fatal(err)
		}
	}

	// Without a choice the class decides: grades 5 and 6 are Primarschule, which resolves to its own grid.
	got := list(lukas, false)
	if !slices.Equal(titles(got.Modules), with("Zeichnen")) || got.Scope.GetLevelId() != primary || got.Scope.GetChosen() || got.Scope.GetSiteId() != "" {
		t.Fatalf("by the class: %v %v", titles(got.Modules), got.Scope)
	}
	// Another level: the cancelled offering of Englisch A2 does not count.
	choose(secondary)
	got = list(lukas, false)
	if !slices.Equal(titles(got.Modules), with("Theater")) || !got.Scope.Chosen || got.Scope.LevelId != secondary {
		t.Fatalf("chosen: %v %v", titles(got.Modules), got.Scope)
	}
	// All levels and all sites narrow nothing: the whole school, with the choice kept as made.
	choose("")
	got = list(lukas, false)
	if len(got.Modules) != 16 || !got.Scope.Chosen || got.Scope.LevelId != "" {
		t.Fatalf("all and all: %d %v", len(got.Modules), got.Scope)
	}
	// A site that no grid names with all levels reaches every grid of the school: nothing is narrowed (the whole school).
	site := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	if _, err := s.pool.Exec(ctx, `UPDATE catalog_scopes SET site_id = $1::uuid WHERE user_id = $2::uuid`, site, lukasID); err != nil {
		t.Fatal(err)
	}
	got = list(lukas, false)
	if len(got.Modules) != 16 || got.Scope.SiteId != site {
		t.Fatalf("a site, all levels reaches every grid: %d %v", len(got.Modules), got.Scope)
	}
	// Meine Module and the archived list: the first is not narrowed, the second is narrowed like the list.
	choose(secondary)
	mine, err := s.svc.ListMyModules(lukas, &epochsv1.ListMyModulesRequest{})
	if err != nil || len(mine.Modules) != 5 {
		t.Fatalf("my modules: %v %v", mine, err)
	}
	if got = list(lukas, true); len(got.Modules) != 0 || got.Scope == nil {
		t.Fatalf("archived: %v %v", got.Modules, got.Scope)
	}
	// The school admin starts with all and all, the secretary has no scope and sees every module.
	if got = list(karin, false); len(got.Modules) != 16 || got.Scope == nil || got.Scope.Chosen || got.Scope.LevelId != "" {
		t.Fatalf("the school admin: %d %v", len(got.Modules), got.Scope)
	}
	if got = list(andrea, false); len(got.Modules) != 16 || got.Scope != nil {
		t.Fatalf("the secretary: %d %v", len(got.Modules), got.Scope)
	}
	// Without apply_scope (an API or MCP call) the whole school comes back, whatever the saved choice; a module she teaches stays.
	if all, err := s.svc.ListAllModules(lukas, &epochsv1.ListAllModulesRequest{}); err != nil || len(all.Modules) != 16 || all.Scope == nil {
		t.Fatalf("without apply_scope: %v %v", all, err)
	}
	ruthID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`)
	ruth := s.as(ruthID)
	if _, err := s.pool.Exec(ctx, `INSERT INTO catalog_scopes (user_id, level_id, updated_at) VALUES ($1::uuid, $2::uuid, now())`, ruthID, secondary); err != nil {
		t.Fatal(err)
	}
	got = list(ruth, false)
	if !slices.Contains(titles(got.Modules), "Zeichnen") || !slices.Contains(titles(got.Modules), "Theater") {
		t.Fatalf("Ruth owns Töpfern and Zeichnen: %v", titles(got.Modules))
	}
	// A module she only teaches (Naturlehre: Wasser of Simon Hunziker, offered on the primary grid) stays beside the own ones.
	if slices.Contains(titles(got.Modules), "Naturlehre: Wasser") {
		t.Fatal("not yet teaching it")
	}
	offering := s.id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at, grid_id)
		SELECT module_id, $1::uuid, 'RELEASED', now(), now(), now(), $2::uuid FROM modules WHERE title = 'Naturlehre: Wasser' RETURNING offering_id::text`, epoch, gPrimary)
	if _, err := s.pool.Exec(ctx, `INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, offering, ruthID); err != nil {
		t.Fatal(err)
	}
	if got = list(ruth, false); !slices.Contains(titles(got.Modules), "Naturlehre: Wasser") {
		t.Fatalf("a module she teaches stays: %v", titles(got.Modules))
	}
	// An offering of another school year does not count: Englisch A2 moves to an epoch of a year that does not hold today.
	if _, err := s.pool.Exec(ctx, `UPDATE academic_years SET period = daterange('2025-08-18', '2026-07-04')`); err != nil {
		t.Fatal(err)
	}
	if got = list(ruth, false); slices.Contains(titles(got.Modules), "Theater") {
		t.Fatalf("offerings of no school year of today do not count: %v", titles(got.Modules))
	}
	// A scope or a grid that cannot be read is an INTERNAL answer, not a list of the wrong modules.
	for _, table := range []string{"catalog_scopes", "time_grids"} {
		if _, err := s.pool.Exec(ctx, `ALTER TABLE `+table+` RENAME TO `+table+`_x`); err != nil {
			t.Fatal(err)
		}
		if _, err := s.svc.ListAllModules(lukas, &epochsv1.ListAllModulesRequest{ApplyScope: true}); code(err) != codes.Internal {
			t.Fatalf("without %s: %v", table, err)
		}
		if _, err := s.pool.Exec(ctx, `ALTER TABLE `+table+`_x RENAME TO `+table); err != nil {
			t.Fatal(err)
		}
	}
	// A broken database is an INTERNAL answer, not a list of the wrong modules.
	s.pool.Close()
	if _, err := s.svc.ListAllModules(lukas, &epochsv1.ListAllModulesRequest{ApplyScope: true}); code(err) != codes.Internal {
		t.Fatalf("a closed pool: %v", err)
	}
}
