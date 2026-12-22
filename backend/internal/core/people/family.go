package people

import (
	"context"
	"time"
)

// FamilyOf returns the accounts of a student's guardians of today who are told about her (custody or academic view, never
// info-only; PROFILES §3, *Family*). The student's own account is not among them.
func FamilyOf(ctx context.Context, db Querier, today time.Time, studentID string) ([]string, error) {
	told, _, err := familyOf(ctx, db, today, studentID)
	return told, err
}
