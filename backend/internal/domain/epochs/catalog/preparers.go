package catalog

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// The persons the school admin named to prepare epochs (issue #559; REQ-CUST-ACAD-105; PROFILES §3, "Epochs: prepare"): one narrow right beside
// their role. They make an epoch of a released school year, enter its days until its first offering is released, copy an epoch into it once and
// take their own copy back.

// IsPreparer tells whether the person is named, and still of the team.
func IsPreparer(ctx context.Context, db Querier, p session.Principal) (bool, error) {
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionEpochsPrepare) {
		return false, nil
	}
	rows, err := db.Query(ctx, `SELECT 1 FROM epoch_preparers WHERE user_id = $1::uuid`, p.UserID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}

// Prepares lets the school admin (admin true) and the named persons pass; everybody else is PERMISSION_DENIED "preparer".
func Prepares(ctx context.Context, db Querier, p session.Principal) (admin bool, err error) {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true, nil
	}
	named, err := IsPreparer(ctx, db, p)
	if err == nil && !named {
		err = status.Error(codes.PermissionDenied, "preparer")
	}
	return false, err
}

// maySave are the limits of a named person at a save (admin false): a released school year, no released offering, no overlap.
func maySave(released bool, before Epoch, overlaps bool) error {
	switch {
	case !released:
		return status.Error(codes.FailedPrecondition, "year_not_released")
	case before.Released > 0:
		return status.Error(codes.FailedPrecondition, "released")
	case overlaps:
		return status.Error(codes.PermissionDenied, "overlap")
	}
	return nil
}
