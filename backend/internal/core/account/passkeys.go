package account

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
)

// SignInAgain is the message of the FAILED_PRECONDITION answer when only a new sign-in proves the person (RemovePasskey).
const SignInAgain = auth.SignInAgainRequired

// RemovePasskey removes one of the caller's passkeys (slice 5C.1, UJ-11.S18).
func (s *Service) RemovePasskey(ctx context.Context, req *accountv1.RemovePasskeyRequest) (*accountv1.RemovePasskeyResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	if !validKey(req.GetIdempotencyKey()) {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	if !validKey(req.GetPasskeyId()) {
		return nil, status.Error(codes.NotFound, "not found")
	}
	err := s.auth.RemovePasskey(ctx, p.UserID, p.SessionID, req.GetIdempotencyKey(), req.GetPasskeyId())
	switch {
	case errors.Is(err, auth.ErrNoSession):
		return nil, errNoSession
	case errors.Is(err, auth.ErrStepUpRequired):
		return nil, ErrStepUp
	case errors.Is(err, auth.ErrSignInAgain):
		return nil, status.Error(codes.FailedPrecondition, SignInAgain)
	case errors.Is(err, auth.ErrLastFactor):
		return nil, status.Error(codes.FailedPrecondition, "last_factor")
	case errors.Is(err, auth.ErrDemoSession):
		return nil, status.Error(codes.FailedPrecondition, "demo")
	case errors.Is(err, auth.ErrPasskeyNotFound):
		return nil, status.Error(codes.NotFound, "not found")
	case errors.Is(err, auth.ErrKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	case err != nil:
		return nil, dbfail.Internal(s.log, "account", "removing a passkey", err)
	}
	return &accountv1.RemovePasskeyResponse{}, nil
}
