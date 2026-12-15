package auth

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// The steps of a password change, for the test that puts a lock between the check of the current
// password and the write (password_test.go): only the test binary has them.

// StorePasswordStep is storePassword.
func (s *Service) StorePasswordStep(ctx context.Context, id Identity, hash, existing string, checked bool, now time.Time) error {
	_, err := s.storePassword(ctx, id, hash, existing, checked, now)
	return err
}

// RecordFailureStep is recordFailure in a transaction of its own.
func (s *Service) RecordFailureStep(ctx context.Context, email string, now time.Time) error {
	return s.withTx(ctx, func(tx dbtx) error { _, err := recordFailure(ctx, tx, email, now); return err })
}

// The steps of an invitation job, for the test that puts a lock between the read of the account
// and the write of the token (invite_test.go).

// ReadInvitedStep is readInvited.
func (s *Service) ReadInvitedStep(ctx context.Context, userID string) (bool, error) {
	_, _, _, found, err := s.readInvited(ctx, userID)
	return found, err
}

// StoreInvitationStep is storeInvitation.
func (s *Service) StoreInvitationStep(ctx context.Context, userID, invitedBy string, hash []byte, now time.Time) (bool, error) {
	_, _, _, stored, err := s.storeInvitation(ctx, userID, invitedBy, hash, now)
	return stored, err
}

// AfterInvitedRead sets a function that runs inside sendInvitation between the read of the account
// and the write of the token (nil removes it).
func (s *Service) AfterInvitedRead(fn func()) { s.afterInvitedRead = fn }

// AfterPresenceCheck runs f after provePresence verified a password, before the set-up answers:
// the test that locks the address in between (account_test.go).
func (s *Service) AfterPresenceCheck(f func()) { s.afterPresence = f }

// EncodeUserJob is encodeUserJob.
func EncodeUserJob(userID string, ended ...string) []byte { return encodeUserJob(userID, ended...) }

// SendRecoveryLinkStep runs the recovery-link job's handler on a payload (a retry of the job).
func (s *Service) SendRecoveryLinkStep(ctx context.Context, payload []byte) error {
	return s.sendRecoveryLink(ctx, jobs.Job{Payload: payload})
}
func EncodeKeyJob(userID, keyID, actorID string) []byte { return encodeKeyJob(userID, keyID, actorID) }

// SendAPIKeyJob runs the handler of JobAPIKeyCreated (created) or JobAPIKeyRevoked with a payload.
func (s *Service) SendAPIKeyJob(ctx context.Context, created bool, payload []byte) error {
	if created {
		return s.sendAPIKeyCreated(ctx, jobs.Job{Payload: payload})
	}
	return s.sendAPIKeyRevoked(ctx, jobs.Job{Payload: payload})
}
