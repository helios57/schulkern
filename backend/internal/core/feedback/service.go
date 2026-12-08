package feedback

import (
	"context"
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

// Send stores an item of the caller. The image goes into the blob store first; an item whose
// transaction fails leaves an unreferenced file, which the retention job removes (REQ-TECH-DB-008).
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
	var sha string
	if d.Image != nil {
		if sha, err = s.blobs.Put(d.Image); err != nil {
			s.log.Error("feedback: storing the image failed", "class", "blob")
			return nil, status.Error(codes.Internal, "internal")
		}
	}
	it, err := s.store.insert(ctx, s.clock.Now(), d, sha, kind)
	if err != nil {
		s.log.Error("feedback: storing an item failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &corev1.FeedbackServiceSendResponse{Item: it.Proto()}, nil
}

// ListMine lists the caller's own items.
func (s *Service) ListMine(ctx context.Context, _ *corev1.FeedbackServiceListMineRequest) (*corev1.FeedbackServiceListMineResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	items, err := s.store.Mine(ctx, p.UserID)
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
