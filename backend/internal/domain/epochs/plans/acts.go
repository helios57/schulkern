package plans

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// StudentFor is the one rule of who reads a student's week and who enrols her (studentFor), for the other packages of the feature: the special days follow the
// rules of her plan (REQ-CUST-ACAD-112).
func StudentFor(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, requested string) (id string, canAct, staff bool, err error) {
	return studentFor(ctx, tx, now, p, requested)
}

// PlanLink is where a notice about a child's plan leads: her family to the planner, her coach to the coachee, the office to her plan.
func PlanLink(v notify.View) string { return planLink(v) }
