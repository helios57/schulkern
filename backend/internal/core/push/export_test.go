package push

import (
	"context"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// Send runs the handler of the pushes.
func (s *Service) Send(ctx context.Context, job jobs.Job) error { return s.send(ctx, job) }
