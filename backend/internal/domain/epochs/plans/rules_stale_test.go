package plans_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.E117 (Go), issue 364: two admins add the first grade that also sees a grid; the second is refused until she has
// loaded the new state, and nothing of the first is lost.
func TestSaveGridGradeRules_twoAdmins(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	w := s.unlockWorld()
	second := s.id(`UPDATE users SET roles = roles | $1 WHERE user_id = $2::uuid RETURNING user_id::text`, int32(authz.RoleSchoolAdmin), w.coach)
	who, svc := [2]context.Context{s.as(w.admin), s.as(second)}, plans.NewRuleService(s.svc)
	stored := func() []*epochsv1.GridGradeRule {
		t.Helper()
		got, err := svc.ListGridGradeRules(s.as(w.admin), &epochsv1.ListGridGradeRulesRequest{GridId: w.upper})
		if err != nil {
			t.Fatal(err)
		}
		return got.Rules
	}
	attempt := func(i int, opened []*epochsv1.GridGradeRule) error {
		_, err := svc.SaveGridGradeRules(who[i], &epochsv1.SaveGridGradeRulesRequest{IdempotencyKey: key(), GridId: w.upper,
			Rules:  append(append([]*epochsv1.GridGradeRule{}, opened...), &epochsv1.GridGradeRule{Grade: int32(i + 1), SiteId: w.site}),
			Opened: &epochsv1.OpenedGridGradeRules{Rules: opened}})
		return err
	}
	won := testfx.OneSaves(t, [2]func() error{func() error { return attempt(0, nil) }, func() error { return attempt(1, nil) }})
	if err := attempt(1-won, nil); !testfx.Stale(err) {
		t.Fatalf("saved again without the new state: %v", err)
	}
	if err := attempt(won, nil); err != nil {
		t.Fatalf("her own save again after a lost answer: %v", err)
	}
	if got := stored(); len(got) != 1 || got[0].Grade != int32(won+1) {
		t.Fatalf("the rules are %v", got)
	}
	if err := attempt(1-won, stored()); err != nil || len(stored()) != 2 {
		t.Fatalf("with the new state: %v %v", err, stored())
	}
}
