package plans

import (
	"context"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// ReleasedOfferings reads the released offerings of an epoch as the teacher's pages show them (room, enrolled and
// teacher names filled), or the one named by offeringID (slice 2E.1: the participant lists and their header).
func ReleasedOfferings(ctx context.Context, db catalog.DB, epochID, offeringID string) ([]*epochsv1.Offering, error) {
	return teacherOfferings(ctx, db, epochID, "", offeringID)
}
