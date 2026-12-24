package meals

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// SettleNow runs the job of the night.
func SettleNow(ctx context.Context, s *Service) error { return s.settleJob(ctx, jobs.Job{}) }

// SettleAgain brings the lunch of one child to the facts, like the job of the night.
func SettleAgain(ctx context.Context, tx pgx.Tx, now time.Time, studentID string) error {
	r, err := readRules(ctx, tx, true)
	if err != nil {
		return err
	}
	return new(Service).settleStudent(ctx, tx, now, studentID, r, "")
}

// SetMaxExport sets the largest file for a test and returns the way back.
func SetMaxExport(n int) func() {
	was := maxExport
	maxExport = n
	return func() { maxExport = was }
}

// WaivedNow runs the job that tells of a waived meal when its day is over.
func WaivedNow(ctx context.Context, s *Service, payload []byte) error {
	return s.waivedJob(ctx, jobs.Job{Payload: payload})
}
