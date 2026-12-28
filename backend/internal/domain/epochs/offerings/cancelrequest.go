package offerings

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The cancel of an offering with enrolments by a teacher is a request to the school admin (slice 2D.5; UJ-14.E4; ADR-23): the
// third kind of request on package override. The school admin decides it; approving it runs the cancel as she, with her reason.
const (
	// KindCancelRequest is the kind of request (override_requests.kind); the request names no student.
	KindCancelRequest = "epochs.cancel_offering"
	// KindCancelRequested is told to the school admin (Params.After the title, Message the requester, Subject her reason);
	// KindCancelDecided to the requester (Params.Before "approved" or "declined", After the title, Message the decider, Subject
	// the reason).
	KindCancelRequested = "epochs.cancel_requested"
	KindCancelDecided   = "epochs.cancel_decided"
	// WarningHasEnrolments is the "soft rule" of such a request: the offering holds enrolments.
	WarningHasEnrolments = "HAS_ENROLMENTS"
)

// Overrides is the registry of the requests this service stores into.
func (s *Service) Overrides() *override.Registry { return s.overrides }

// askToCancel stores a teacher's cancel as a request; a preview and a missing reason answer without writing.
func (s *Service) askToCancel(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, o *epochsv1.Offering, enrolled int,
	reason, message string, preview bool, out *epochsv1.CancelOfferingResponse) error {
	out.Enrolments, out.Offering = int32(enrolled), o
	if preview {
		return errHeld
	}
	if reason == "" {
		return status.Error(codes.InvalidArgument, "override_reason")
	}
	// A message of two strings always marshals.
	payload, _ := proto.Marshal(&epochsv1.CancelOfferingRequest{OfferingId: o.Id, Message: message})
	id, _, err := s.overrides.Ask(ctx, tx, now, override.New{Kind: KindCancelRequest, Payload: payload, Warnings: []string{WarningHasEnrolments},
		TargetID: o.Id, Requester: p.UserID, Reason: reason})
	if err != nil {
		return err
	}
	out.Requested, out.RequestId = true, id
	return nil
}

// replayCancel runs the stored cancel as the school admin who approved it, with her reason (the notices leave out the requester).
func (s *Service) replayCancel(ctx context.Context, tx pgx.Tx, now time.Time, decider session.Principal, r override.Request, reason string, skip []string) error {
	var req epochsv1.CancelOfferingRequest
	if err := proto.Unmarshal(r.Payload, &req); err != nil {
		return err
	}
	if s.Places == nil {
		return errors.New("offerings: no places to cancel the enrolments in")
	}
	// Whoever asked for the same in a request of her own reads its decision too.
	others, err := s.overrides.Askers(ctx, tx, KindCancelRequest, req.GetOfferingId())
	if err != nil {
		return err
	}
	// The plans and the offering are locked already (Kind.Lock, before the request).
	if err := s.cancelIn(ctx, tx, now, decider, &req, reason, req.GetMessage(), append(others, skip...), &epochsv1.CancelOfferingResponse{}); err != nil {
		return err
	}
	return finish(ctx, tx, now, decider.UserID)
}
