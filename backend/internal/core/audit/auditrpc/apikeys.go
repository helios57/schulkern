package auditrpc

import (
	"context"
	"errors"
	"uuid"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Every personal API key of the school (slice 1D.20; REQ-CUST-GOV-031; UJ-17.S86): the school admin lists them
// without their values and revokes any of them; the person is told. A call with a key never reaches them
// (authz.BrowserOnlyRPC).

// WithKeys gives the service the session engine, which keeps the keys, and the clock.
func (s *Service) WithKeys(a *auth.Service, c clock.Clock) *Service {
	s.keys, s.clock = a, c
	return s
}

// ListSchoolApiKeys lists every key of the school.
func (s *Service) ListSchoolApiKeys(ctx context.Context, _ *corev1.ListSchoolApiKeysRequest) (*corev1.ListSchoolApiKeysResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if p.ViaAPIKey() {
		return nil, status.Error(codes.PermissionDenied, "browser_only")
	}
	keys, err := s.keys.SchoolAPIKeys(ctx)
	if err != nil {
		s.log.Error("audit: listing the API keys failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	now := s.clock.Now()
	out := &corev1.ListSchoolApiKeysResponse{}
	for _, k := range keys {
		out.Keys = append(out.Keys, account.APIKeyProto(k, now, true))
	}
	return out, nil
}

// RevokeSchoolApiKey revokes any key of the school.
func (s *Service) RevokeSchoolApiKey(ctx context.Context, req *corev1.RevokeSchoolApiKeyRequest) (*corev1.RevokeSchoolApiKeyResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if p.ViaAPIKey() {
		return nil, status.Error(codes.PermissionDenied, "browser_only")
	}
	if _, err := uuid.Parse(req.GetIdempotencyKey()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	err := s.keys.RevokeSchoolAPIKey(ctx, authz.Subject{UserID: p.UserID, Roles: p.Roles}, req.GetIdempotencyKey(), req.GetKeyId())
	switch {
	case errors.Is(err, auth.ErrAPIKeyNotFound):
		return nil, status.Error(codes.NotFound, "not found")
	case errors.Is(err, auth.ErrKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	case err != nil:
		s.log.Error("audit: revoking an API key failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &corev1.RevokeSchoolApiKeyResponse{}, nil
}
