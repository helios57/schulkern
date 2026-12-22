package offerings_test

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func moduleTitles(os []*epochsv1.Offering) []string {
	var out []string
	for _, o := range os {
		out = append(out, o.ModuleTitle)
	}
	slices.Sort(out)
	return out
}

// UJ-16.S43, S44, E35 (REQ-CUST-ACAD-049): the offerings of an epoch of a teacher and the school admin are narrowed to the grids of
// the chosen level and site, by the class until she chooses; the secretary has no scope and sees every offering of the epoch.
func TestListEpochOfferings_narrowedToALevelAndSite(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	primary := s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`)
	secondary := s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Orientierungsschule'`)
	gPrimary := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Primar', $1::uuid) RETURNING time_grid_id::text`, primary)
	gSecondary := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Ober', $1::uuid) RETURNING time_grid_id::text`, secondary)
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	for title, grid := range map[string]string{"Zeichnen": gPrimary, "Theater": gSecondary, "Töpfern": def} {
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at, grid_id)
			SELECT module_id, $2::uuid, 'RELEASED', now(), now(), now(), $3::uuid FROM modules WHERE title = $1`, title, epoch, grid); err != nil {
			t.Fatal(err)
		}
	}
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas, karin := s.as(lukasID), s.as(s.only(authz.RoleSchoolAdmin, 0))
	andrea := s.as(s.only(authz.RoleSecretary, authz.RoleSchoolAdmin))
	list := func(c context.Context) *epochsv1.ListEpochOfferingsResponse {
		t.Helper()
		out, err := s.svc.ListEpochOfferings(c, &epochsv1.ListEpochOfferingsRequest{EpochId: epoch, ApplyScope: true})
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

	if got := list(lukas); !slices.Equal(moduleTitles(got.Offerings), []string{"Zeichnen"}) || got.Scope.GetLevelId() != primary || got.Scope.GetChosen() {
		t.Fatalf("by the class: %v %v", moduleTitles(got.Offerings), got.Scope)
	}
	choose(secondary)
	if got := list(lukas); !slices.Equal(moduleTitles(got.Offerings), []string{"Theater"}) || !got.Scope.Chosen || len(got.Epochs) == 0 || got.EpochId != epoch {
		t.Fatalf("chosen: %v %v", moduleTitles(got.Offerings), got.Scope)
	}
	choose("")
	if got := list(lukas); len(got.Offerings) != 3 || got.Scope.GetLevelId() != "" || !got.Scope.Chosen {
		t.Fatalf("all and all: %v", moduleTitles(got.Offerings))
	}
	if got := list(karin); len(got.Offerings) != 3 || got.Scope == nil || got.Scope.Chosen {
		t.Fatalf("the school admin: %d %v", len(got.Offerings), got.Scope)
	}
	if got := list(andrea); len(got.Offerings) != 3 || got.Scope != nil {
		t.Fatalf("the secretary: %d %v", len(got.Offerings), got.Scope)
	}
	// Without apply_scope (an API or MCP call) every offering comes back, whatever the saved choice.
	choose(secondary)
	if got, err := s.svc.ListEpochOfferings(lukas, &epochsv1.ListEpochOfferingsRequest{EpochId: epoch}); err != nil || len(got.Offerings) != 3 || !got.Scope.GetChosen() || len(got.ScopeGridIds) != 1 {
		t.Fatalf("without apply_scope: %v %v", got, err)
	}
	// An epoch that is not asked for still carries the scope, so the page can draw its choice before an epoch exists.
	if got, err := s.svc.ListEpochOfferings(lukas, &epochsv1.ListEpochOfferingsRequest{EpochId: "00000000-0000-4000-8000-000000000999", ApplyScope: true}); err != nil || got.Scope == nil || len(got.Offerings) != 0 {
		t.Fatalf("an unknown epoch: %v %v", got, err)
	}
	s.pool.Close()
	if _, err := s.svc.ListEpochOfferings(lukas, &epochsv1.ListEpochOfferingsRequest{EpochId: epoch, ApplyScope: true}); code(err) != codes.Internal {
		t.Fatalf("a closed pool: %v", err)
	}
}
