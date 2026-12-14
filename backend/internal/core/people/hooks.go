package people

import (
	"context"
	"time"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// PlanFacts is what a feature that plans a student's epoch tells the people pages (slice 2C.5; ADR-24,
// UJ-17.S26, S52, S53): core declares the need and the owning feature implements it; without such a feature
// the dashboard and the person page show nothing of it. The reads run in the caller's transaction or pool.
type PlanFacts interface {
	// Enrolment is the card of the epoch the dashboard shows and the count of the plans that are missing;
	// nil when the school year has no epoch.
	Enrolment(ctx context.Context, db Querier, now time.Time) (*corev1.EnrolmentStanding, error)
	// Plan is a student's plan of the current epoch with its target band; nil when there is no epoch.
	Plan(ctx context.Context, db Querier, now time.Time, studentID string) (*corev1.PlanStanding, error)
	// CoachChanged runs in the transaction of a coach move: the plans of the moved students follow their new
	// coach, so the lists of the old and the new coach reload (cross-feature effect, AGENTS.md §5).
	CoachChanged(ctx context.Context, tx Querier, now time.Time, students, coaches []string) error
	// LevelChanged runs in the transaction of a level set by hand or reset (slice 2D.15): the student's plan views, and
	// those of her family (the accounts in circle), draw her new grid.
	LevelChanged(ctx context.Context, tx Querier, now time.Time, studentID string, circle []string) error
}

// Hooks are the PlanFacts of the enabled features, registered once at start (feature.Registrar) and
// read-only afterwards. The zero value and nil know nothing.
type Hooks struct {
	plans []PlanFacts
}

// AddPlans registers a feature's PlanFacts.
func (h *Hooks) AddPlans(x PlanFacts) { h.plans = append(h.plans, x) }

// enrolment is the first card a registered feature gives.
func (h *Hooks) enrolment(ctx context.Context, db Querier, now time.Time) (*corev1.EnrolmentStanding, error) {
	if h == nil {
		return nil, nil
	}
	for _, x := range h.plans {
		if got, err := x.Enrolment(ctx, db, now); err != nil || got != nil {
			return got, err
		}
	}
	return nil, nil
}

// plan is the first plan a registered feature gives for a student.
func (h *Hooks) plan(ctx context.Context, db Querier, now time.Time, studentID string) (*corev1.PlanStanding, error) {
	if h == nil {
		return nil, nil
	}
	for _, x := range h.plans {
		if got, err := x.Plan(ctx, db, now, studentID); err != nil || got != nil {
			return got, err
		}
	}
	return nil, nil
}

// Plans reports whether a feature that plans a student's epoch is on (the coach has her coachees' plans only then).
func (h *Hooks) Plans() bool { return h != nil && len(h.plans) > 0 }

// levelChanged lets every registered feature follow a level set by hand.
func (h *Hooks) levelChanged(ctx context.Context, tx Querier, now time.Time, studentID string, circle []string) error {
	if h == nil {
		return nil
	}
	for _, x := range h.plans {
		if err := x.LevelChanged(ctx, tx, now, studentID, circle); err != nil {
			return err
		}
	}
	return nil
}

// coachChanged lets every registered feature follow a coach move.
func (h *Hooks) coachChanged(ctx context.Context, tx Querier, now time.Time, students, coaches []string) error {
	if h == nil {
		return nil
	}
	for _, x := range h.plans {
		if err := x.CoachChanged(ctx, tx, now, students, coaches); err != nil {
			return err
		}
	}
	return nil
}
