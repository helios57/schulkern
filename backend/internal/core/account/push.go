package account

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/push"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
)

// *Push auf diesem Gerät* (slice 8A.5; REQ-CUST-COMM-012; UJ-04.S11): the device is the caller's session and the address
// her browser holds, so nobody switches another one.

// WithPush gives the service the pushes; without them the school has none.
func (s *Service) WithPush(p *push.Service) *Service {
	s.push = p
	return s
}

// GetPush tells whether the caller's device gets pushes.
func (s *Service) GetPush(ctx context.Context, req *accountv1.GetPushRequest) (*accountv1.GetPushResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	if s.push == nil {
		return &accountv1.GetPushResponse{}, nil
	}
	st, err := s.push.State(ctx, push.Device{UserID: p.UserID, SessionID: p.SessionID, Endpoint: req.GetEndpoint()})
	if err != nil {
		s.log.Error("account: reading the pushes failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.GetPushResponse{PublicKey: st.Public, On: st.On, Refused: st.Refused}, nil
}

// SetPush switches the pushes to the caller's device.
func (s *Service) SetPush(ctx context.Context, req *accountv1.SetPushRequest) (*accountv1.SetPushResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	if s.push == nil {
		return nil, status.Error(codes.FailedPrecondition, "push_off")
	}
	d := push.Device{UserID: p.UserID, SessionID: p.SessionID, Endpoint: req.GetEndpoint()}
	var err error
	if sub := subscription(req.GetSubscription()); sub != nil {
		err = s.push.Subscribe(ctx, d, *sub)
		d.Endpoint = sub.Endpoint
	} else {
		err = s.push.Unsubscribe(ctx, d)
	}
	if err := s.pushError(err, "switching"); err != nil {
		return nil, err
	}
	state, err := s.GetPush(ctx, &accountv1.GetPushRequest{Endpoint: d.Endpoint})
	return &accountv1.SetPushResponse{Push: state}, err
}

// RenewPush carries the pushes of the caller's device on at the start of the app.
func (s *Service) RenewPush(ctx context.Context, req *accountv1.RenewPushRequest) (*accountv1.RenewPushResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	if s.push == nil {
		return &accountv1.RenewPushResponse{Push: &accountv1.GetPushResponse{}}, nil
	}
	now := subscription(req.GetSubscription())
	at, err := s.push.Renew(ctx, push.Device{UserID: p.UserID, SessionID: p.SessionID, Endpoint: req.GetEndpoint()}, now)
	if err := s.pushError(err, "renewing"); err != nil {
		return nil, err
	}
	state, err := s.GetPush(ctx, &accountv1.GetPushRequest{Endpoint: at})
	return &accountv1.RenewPushResponse{Push: state}, err
}

func subscription(sub *accountv1.PushSubscription) *push.Subscription {
	if sub == nil {
		return nil
	}
	return &push.Subscription{Endpoint: sub.GetEndpoint(), P256dh: sub.GetP256Dh(), Auth: sub.GetAuth()}
}

// pushError is what the caller reads.
func (s *Service) pushError(err error, what string) error {
	switch {
	case errors.Is(err, push.ErrOff):
		return status.Error(codes.FailedPrecondition, "push_off")
	case errors.Is(err, push.ErrInvalid):
		return status.Error(codes.InvalidArgument, "subscription")
	case err != nil:
		s.log.Error("account: "+what+" the pushes failed", "class", "database")
		return status.Error(codes.Internal, "internal")
	}
	return nil
}
