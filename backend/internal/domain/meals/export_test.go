package meals

import (
	"context"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// SettleNow runs the job of the night.
func SettleNow(ctx context.Context, s *Service) error { return s.settleJob(ctx, jobs.Job{}) }

// SetMaxExport sets the largest file for a test and returns the way back.
func SetMaxExport(n int) func() {
	was := maxExport
	maxExport = n
	return func() { maxExport = was }
}
