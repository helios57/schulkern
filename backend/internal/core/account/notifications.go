package account

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notification list (slice 1A.9; REQ-CUST-COMM-005; UJ-11.S17, E13, E14, E15, E18): the caller's
// own entries, rendered on the server in her language, filtered by authz on their subject.

// WithNotifications gives the service the reader of the lists (the renderers of every kind).
func (s *Service) WithNotifications(reader *notify.Reader) *Service {
	s.notices = reader
	return s
}

// today is the injected clock's day in Zurich.
func (s *Service) today() time.Time {
	now := s.clock.Now().In(clock.Zurich)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// locale is the requested language, or the caller's own (a demo session's choice first).
func (s *Service) locale(ctx context.Context, p session.Principal, requested string) (i18n.Locale, error) {
	if requested != "" {
		if string(i18n.Parse(requested)) != requested {
			return "", status.Error(codes.InvalidArgument, "locale")
		}
		return i18n.Locale(requested), nil
	}
	_, own, _, err := s.Preferences(ctx, p.UserID, p.SessionID)
	if err != nil {
		s.log.Error("account: reading the language failed", "class", "database")
		return "", status.Error(codes.Internal, "internal")
	}
	return i18n.Parse(own), nil
}

func toWire(entries []notify.Entry) []*accountv1.Notification {
	out := make([]*accountv1.Notification, 0, len(entries))
	for _, e := range entries {
		out = append(out, &accountv1.Notification{
			Id: e.ID, CreatedAt: timestamppb.New(e.CreatedAt), Topic: e.Topic, What: e.What, By: e.By,
			Message: e.Message, Link: e.Link, Read: e.Read, View: viewProto(e.View),
		})
	}
	return out
}

// viewProto is a single role on the wire; UNSPECIFIED for none.
func viewProto(r authz.Role) corev1.Role {
	return corev1.Role(corev1.Role_value["ROLE_"+r.String()])
}

func (s *Service) reader() (*notify.Reader, error) {
	if s.notices == nil {
		return nil, status.Error(codes.Unimplemented, "no notification list")
	}
	return s.notices, nil
}

// ListNotifications lists the caller's own entries, newest first, with the unread count.
func (s *Service) ListNotifications(ctx context.Context, req *accountv1.ListNotificationsRequest) (*accountv1.ListNotificationsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	rd, err := s.reader()
	if err != nil {
		return nil, err
	}
	l, err := s.locale(ctx, p, req.GetLocale())
	if err != nil {
		return nil, err
	}
	if req.GetLimit() < 0 {
		return nil, status.Error(codes.InvalidArgument, "limit")
	}
	entries, unread, err := rd.List(ctx, s.pool, authz.Subject{UserID: p.UserID, Roles: p.Roles}, s.today(), l, int(req.GetLimit()))
	if err != nil {
		s.log.Error("account: reading the notification list failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.ListNotificationsResponse{Notifications: toWire(entries), Unread: int32(unread)}, nil
}

// MarkNotificationsRead marks the caller's own entries read; another person's entry is refused.
func (s *Service) MarkNotificationsRead(ctx context.Context, req *accountv1.MarkNotificationsReadRequest) (*accountv1.MarkNotificationsReadResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	rd, err := s.reader()
	if err != nil {
		return nil, err
	}
	l, err := s.locale(ctx, p, req.GetLocale())
	if err != nil {
		return nil, err
	}
	var ids []string
	if !req.GetAll() {
		ids = req.GetIds()
		if len(ids) == 0 || len(ids) > notify.MaxLimit {
			return nil, status.Error(codes.InvalidArgument, "ids")
		}
	}
	var marked []notify.Entry
	var unread int
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		marked, unread, err = rd.MarkRead(ctx, tx, authz.Subject{UserID: p.UserID, Roles: p.Roles}, s.clock.Now(), s.today(), l, ids, req.GetAll())
		return err
	})
	switch {
	case errors.Is(err, notify.ErrForeign):
		return nil, status.Error(codes.PermissionDenied, "not your entry")
	case errors.Is(err, notify.ErrNotFound):
		return nil, status.Error(codes.NotFound, "no such entry")
	case errors.Is(err, notify.ErrInvalid):
		return nil, status.Error(codes.InvalidArgument, "ids")
	case err != nil:
		s.log.Error("account: marking notifications read failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.MarkNotificationsReadResponse{Marked: toWire(marked), Unread: int32(unread)}, nil
}
