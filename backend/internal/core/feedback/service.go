package feedback

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Service implements FeedbackService.
type Service struct {
	corev1.UnimplementedFeedbackServiceServer
	store *Store
	blobs *blob.Store
	clock clock.Clock
	build string
	log   *slog.Logger
}

// NewService returns the service; build is the build ID stored with every item.
func NewService(store *Store, blobs *blob.Store, c clock.Clock, build string, log *slog.Logger) *Service {
	return &Service{store: store, blobs: blobs, clock: c, build: build, log: log}
}

// errExhausted is the answer to a sender over her limit and to a full blob volume; the sheet shows
// its own text for the code.
var errExhausted = status.Error(codes.ResourceExhausted, "no more feedback can be stored right now; try again later")

// Send stores an item of the caller. The image goes into the blob store first; an item whose
// transaction fails leaves an unreferenced file, which the retention job removes (REQ-TECH-DB-008).
// A DEMO session sends at most DemoLimit items per LimitWindow, any other session's account
// UserLimit; beyond that, and when the blob volume is full, the answer is RESOURCE_EXHAUSTED.
func (s *Service) Send(ctx context.Context, req *corev1.FeedbackServiceSendRequest) (*corev1.FeedbackServiceSendResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	d := Draft{
		UserID: p.UserID, Note: req.GetNote(), Route: req.GetRoute(), Build: s.build,
		Locale: req.GetLocale(), Viewport: req.GetViewport(), Image: req.GetImage().GetData(),
	}
	kind, err := d.check()
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	now := s.clock.Now()
	if d.DemoSession, err = s.store.demoSession(ctx, p.SessionID); err != nil {
		s.log.Error("feedback: reading the session failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	limit := UserLimit
	if d.DemoSession != "" {
		limit = DemoLimit
	}
	sent, err := s.store.sentSince(ctx, p.UserID, d.DemoSession, now.Add(-LimitWindow))
	if err != nil {
		s.log.Error("feedback: counting items failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	if sent >= limit {
		return nil, errExhausted
	}
	var sha string
	if d.Image != nil {
		sha, err = s.blobs.Put(d.Image)
		if errors.Is(err, blob.ErrFull) {
			s.log.Warn("feedback: the blob volume is full", "class", "blob")
			return nil, errExhausted
		}
		if err != nil {
			s.log.Error("feedback: storing the image failed", "class", "blob")
			return nil, status.Error(codes.Internal, "internal")
		}
	}
	it, err := s.store.insert(ctx, now, d, sha, kind)
	if err != nil {
		s.log.Error("feedback: storing an item failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &corev1.FeedbackServiceSendResponse{Item: it.Proto()}, nil
}

// ListMine lists the caller's own items; a demo visitor's are those of her session.
func (s *Service) ListMine(ctx context.Context, _ *corev1.FeedbackServiceListMineRequest) (*corev1.FeedbackServiceListMineResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	demo, err := s.store.demoSession(ctx, p.SessionID)
	if err != nil {
		s.log.Error("feedback: reading the session failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	items, err := s.store.Mine(ctx, p.UserID, demo)
	if err != nil {
		s.log.Error("feedback: listing items failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	out := &corev1.FeedbackServiceListMineResponse{}
	for _, it := range items {
		out.Items = append(out.Items, it.Proto())
	}
	return out, nil
}
