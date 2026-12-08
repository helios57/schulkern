package auth

import (
	"context"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// The notice job of a connected provider, for the test of its payload (oauth_test.go): only the
// test binary has them.

// EncodeProviderJob is encodeProviderJob.
func EncodeProviderJob(userID, provider string) []byte { return encodeProviderJob(userID, provider) }

// SendProviderNoticeStep runs the notice job's handler on a payload.
func (s *Service) SendProviderNoticeStep(ctx context.Context, payload []byte) error {
	return s.sendProviderNotice(ctx, jobs.Job{Payload: payload})
}
