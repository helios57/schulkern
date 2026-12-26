package people

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// WeekPlans says who has the week plans in her menu; the feature weekplans implements it.
type WeekPlans interface {
	// Shows reports whether a person makes, reads or has week plans, on a level that works with them.
	Shows(ctx context.Context, db Querier, now time.Time, userID string, roles authz.Role) (bool, error)
}

// Goals knows what a child set herself in her coaching; the feature with the epochs implements it.
type Goals interface {
	// GoalOf is her goal for the epoch of the day, "" for none.
	GoalOf(ctx context.Context, db Querier, now time.Time, studentID string) (string, error)
}

// StudyTimeName reads the school's own name of the Modulform Blockzeit, "" for the built-in one; the feature with the epochs implements it.
type StudyTimeName func(ctx context.Context, db Querier) (string, error)

// SetWeekPlans and SetGoals register the parts of the enabled features.
func (h *Hooks) SetWeekPlans(x WeekPlans) { h.weekPlans = x }
func (h *Hooks) SetGoals(x Goals)         { h.goals = x }

// SetStudyTimeName registers where the own name of the Modulform Blockzeit is read.
func (h *Hooks) SetStudyTimeName(x StudyTimeName) { h.studyTime = x }

// StudyTimeName asks the feature with the epochs for the own name; there is none while it is off.
func (h *Hooks) StudyTimeName(ctx context.Context, db Querier) (string, error) {
	if h == nil || h.studyTime == nil {
		return "", nil
	}
	return h.studyTime(ctx, db)
}

// ShowsWeekPlans asks the feature weekplans whether a person's menu has them; nobody's has while it is off.
func (h *Hooks) ShowsWeekPlans(ctx context.Context, db Querier, now time.Time, userID string, roles authz.Role) (bool, error) {
	if h == nil || h.weekPlans == nil {
		return false, nil
	}
	return h.weekPlans.Shows(ctx, db, now, userID, roles)
}

// GoalOf asks the feature with the epochs for the goal of a child; there is none while it is off.
func (h *Hooks) GoalOf(ctx context.Context, db Querier, now time.Time, studentID string) (string, error) {
	if h == nil || h.goals == nil {
		return "", nil
	}
	return h.goals.GoalOf(ctx, db, now, studentID)
}
