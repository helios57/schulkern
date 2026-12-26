package papers

import (
	"context"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// Daily runs the job of the morning.
func Daily(s *Service, ctx context.Context) error { return s.daily(ctx, jobs.Job{}) }
