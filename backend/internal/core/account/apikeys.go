package account

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The own personal API keys (slice 1D.20; REQ-TECH-SEC-014, ADR-29; UJ-11.S22, E23): create after a step-up,
// list, revoke. A call with a key never reaches them (authz.BrowserOnlyRPC); the checks below hold anyway.

// APIKeyProto is the wire form of a key, never its value; with owner the person it belongs to.
func APIKeyProto(k auth.APIKey, now time.Time, owner bool) *corev1.ApiKey {
	out := &corev1.ApiKey{
		Id: k.ID, Name: k.Name, Roles: session.Roles(k.Roles), AllRoles: k.AllRoles(),
		CreatedAt: timestamppb.New(k.CreatedAt), ExpiresAt: timestamppb.New(k.ExpiresAt), Valid: k.Valid(now),
		Mode: corev1.ApiKeyMode_API_KEY_MODE_READ,
	}
	if k.Mode == auth.APIModeWrite {
		out.Mode = corev1.ApiKeyMode_API_KEY_MODE_WRITE
	}
	if k.LastUsedAt != nil {
		out.LastUsedAt = timestamppb.New(*k.LastUsedAt)
		out.LastUsedChannel = k.LastUsedChannel
	}
	if k.RevokedAt != nil {
		out.RevokedAt = timestamppb.New(*k.RevokedAt)
	}
	if owner {
		out.OwnerName = k.OwnerFirstName + " " + k.OwnerLastName
		out.OwnerRoles = session.Roles(k.OwnerRoles)
	}
	return out
}

// browserOnly refuses a call made with a key: the keys are managed in the browser only.
func browserOnly(p session.Principal) error {
	if p.ViaAPIKey() {
		return status.Error(codes.PermissionDenied, "browser_only")
	}
	return nil
}

// CreateApiKey creates a key for the caller.
func (s *Service) CreateApiKey(ctx context.Context, req *accountv1.CreateApiKeyRequest) (*accountv1.CreateApiKeyResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	if err := browserOnly(p); err != nil {
		return nil, err
	}
	if !validKey(req.GetIdempotencyKey()) {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	in := auth.NewAPIKey{Name: req.GetName(), Days: int(req.GetExpiresInDays())}
	switch req.GetMode() {
	case corev1.ApiKeyMode_API_KEY_MODE_READ:
		in.Mode = auth.APIModeRead
	case corev1.ApiKeyMode_API_KEY_MODE_WRITE:
		in.Mode = auth.APIModeWrite
	}
	for _, r := range req.GetRoles() {
		role := roleOf(r)
		if role == 0 {
			return nil, status.Error(codes.InvalidArgument, "roles")
		}
		in.Roles |= role
	}
	secret, k, err := s.auth.CreateAPIKey(ctx, p.UserID, p.SessionID, req.GetIdempotencyKey(), in)
	var disabled *auth.APIDisabledError
	var input *auth.APIKeyInputError
	switch {
	case errors.As(err, &input):
		return nil, status.Error(codes.InvalidArgument, input.Field)
	case errors.As(err, &disabled):
		return nil, status.Error(codes.PermissionDenied, "api_disabled")
	case errors.Is(err, auth.ErrStepUpRequired):
		return nil, ErrStepUp
	case errors.Is(err, auth.ErrNoSession):
		return nil, errNoSession
	case errors.Is(err, auth.ErrKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	case errors.Is(err, auth.ErrAPIKeyDemo):
		return nil, status.Error(codes.FailedPrecondition, "demo")
	case errors.Is(err, auth.ErrTooManyAPIKeys):
		return nil, status.Error(codes.FailedPrecondition, "too_many_keys")
	case err != nil:
		s.log.Error("account: creating an API key failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.CreateApiKeyResponse{Key: APIKeyProto(k, s.clock.Now(), false), Secret: secret}, nil
}

// ListApiKeys lists the caller's keys and whether the school's setting allows them.
func (s *Service) ListApiKeys(ctx context.Context, _ *accountv1.ListApiKeysRequest) (*accountv1.ListApiKeysResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	if err := browserOnly(p); err != nil {
		return nil, err
	}
	keys, err := s.auth.APIKeys(ctx, p.UserID)
	var allowed bool
	var reason string
	if err == nil {
		allowed, reason, err = s.auth.APIAccess(ctx, p.Roles)
	}
	if err != nil {
		s.log.Error("account: listing the API keys failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	now := s.clock.Now()
	out := &accountv1.ListApiKeysResponse{Allowed: allowed, Reason: reason, Roles: session.Roles(p.Roles)}
	for _, k := range keys {
		out.Keys = append(out.Keys, APIKeyProto(k, now, false))
	}
	return out, nil
}

// RevokeApiKey revokes one of the caller's keys.
func (s *Service) RevokeApiKey(ctx context.Context, req *accountv1.RevokeApiKeyRequest) (*accountv1.RevokeApiKeyResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	if err := browserOnly(p); err != nil {
		return nil, err
	}
	if !validKey(req.GetIdempotencyKey()) {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	err := s.auth.RevokeAPIKey(ctx, p.UserID, req.GetIdempotencyKey(), req.GetKeyId())
	switch {
	case errors.Is(err, auth.ErrAPIKeyNotFound):
		return nil, status.Error(codes.NotFound, "not found")
	case errors.Is(err, auth.ErrKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	case err != nil:
		s.log.Error("account: revoking an API key failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.RevokeApiKeyResponse{}, nil
}

// roleOf is the role bit of a wire role; 0 for an unknown one.
func roleOf(r corev1.Role) authz.Role {
	if r <= corev1.Role_ROLE_UNSPECIFIED {
		return 0
	}
	name := corev1.Role_name[int32(r)]
	if len(name) <= len("ROLE_") {
		return 0
	}
	return authz.ParseRoles([]string{name[len("ROLE_"):]})
}
