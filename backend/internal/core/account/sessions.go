package account

import (
	"context"
	"errors"
	"uuid"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
)

// Devices and sessions (slice 1C.3; REQ-CUST-GOV-012, REQ-TECH-SEC-010; UJ-11.S1, S9, S12): the
// caller's own sessions only. The session engine (internal/core/auth) ends them and closes their
// sockets with 1008.

// WithSessions gives the service the session engine.
func (s *Service) WithSessions(a *auth.Service) *Service {
	s.auth = a
	return s
}

// ErrStepUp is the answer of a sensitive action whose second factor is too old (REQ-TECH-SEC-010).
var ErrStepUp = status.Error(codes.FailedPrecondition, auth.StepUpRequired)

func validKey(key string) bool {
	_, err := uuid.Parse(key)
	return err == nil
}

// ListSessions lists the caller's sessions, the current one first.
func (s *Service) ListSessions(ctx context.Context, _ *accountv1.ListSessionsRequest) (*accountv1.ListSessionsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	list, hasFactor, err := s.auth.Sessions(ctx, p.UserID, p.SessionID)
	if errors.Is(err, auth.ErrNoSession) {
		return nil, errNoSession
	}
	if err != nil {
		s.log.Error("account: listing sessions failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	out := &accountv1.ListSessionsResponse{SecondFactor: hasFactor}
	for _, i := range list {
		out.Sessions = append(out.Sessions, &accountv1.AccountSession{
			Id: i.ID, Device: i.Device, Browser: i.Browser, LastSeenAt: timestamppb.New(i.LastSeen), Current: i.Current, PushOnly: i.PushOnly,
		})
	}
	return out, nil
}

// EndSession signs one of the caller's sessions out.
func (s *Service) EndSession(ctx context.Context, req *accountv1.EndSessionRequest) (*accountv1.EndSessionResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	if !validKey(req.GetIdempotencyKey()) {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	if !validKey(req.GetSessionId()) {
		return nil, status.Error(codes.NotFound, "not found")
	}
	err := s.auth.EndSession(ctx, p.UserID, p.SessionID, req.GetIdempotencyKey(), req.GetSessionId())
	switch {
	case errors.Is(err, auth.ErrNoSession):
		return nil, errNoSession
	case errors.Is(err, auth.ErrSessionNotFound):
		return nil, status.Error(codes.NotFound, "not found")
	case errors.Is(err, auth.ErrKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	case err != nil:
		s.log.Error("account: ending a session failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.EndSessionResponse{}, nil
}

// EndAllSessions signs every session of the caller out, after a step-up when she has a second factor.
func (s *Service) EndAllSessions(ctx context.Context, req *accountv1.EndAllSessionsRequest) (*accountv1.EndAllSessionsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	if !validKey(req.GetIdempotencyKey()) {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	err := s.auth.EndAllSessions(ctx, p.UserID, p.SessionID, req.GetIdempotencyKey())
	switch {
	case errors.Is(err, auth.ErrStepUpRequired):
		return nil, ErrStepUp
	case errors.Is(err, auth.ErrNoSession):
		return nil, errNoSession
	case errors.Is(err, auth.ErrKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	case err != nil:
		s.log.Error("account: ending all sessions failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.EndAllSessionsResponse{}, nil
}
