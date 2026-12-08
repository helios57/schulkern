package auth

import (
	"context"
	"time"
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
