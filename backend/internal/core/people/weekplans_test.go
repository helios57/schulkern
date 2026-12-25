package people_test

import (
	"context"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

type planned struct{}

func (planned) Shows(context.Context, people.Querier, time.Time, string, authz.Role) (bool, error) {
	return true, nil
}

func (planned) GoalOf(context.Context, people.Querier, time.Time, string) (string, error) {
	return "Ich lese jeden Tag.", nil
}

// Without the features nobody has week plans in her menu, and no child has a goal; with them they answer (issue #518; ADR-24).
func TestHooks_weekPlansAndGoals(t *testing.T) {
	ctx, now := context.Background(), time.Date(2027, 1, 11, 8, 0, 0, 0, time.UTC)
	with := &people.Hooks{}
	with.SetWeekPlans(planned{})
	with.SetGoals(planned{})
	for _, x := range []struct {
		hooks *people.Hooks
		shows bool
		goal  string
	}{{nil, false, ""}, {&people.Hooks{}, false, ""}, {with, true, "Ich lese jeden Tag."}} {
		shows, err := x.hooks.ShowsWeekPlans(ctx, nil, now, "", 0)
		if err != nil || shows != x.shows {
			t.Errorf("the menu: %v %v, want %v", shows, err, x.shows)
		}
		goal, err := x.hooks.GoalOf(ctx, nil, now, "")
		if err != nil || goal != x.goal {
			t.Errorf("the goal: %q %v, want %q", goal, err, x.goal)
		}
	}
}
