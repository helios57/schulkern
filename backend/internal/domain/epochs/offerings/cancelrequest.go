package offerings

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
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

// UseOverrides sets the registry of the requests and registers the kind of this package there.
func (s *Service) UseOverrides(reg *override.Registry) *Service {
	s.overrides = reg
	reg.Register(override.Kind{
		Name: KindCancelRequest, Owner: corev1.OwnerRole_OWNER_ROLE_SCHOOL_ADMIN, Requested: KindCancelRequested, Decided: KindCancelDecided,
		Owners: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) ([]string, error) {
			rows, err := db.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.RoleSchoolAdmin), now)
			if err != nil {
				return nil, err
			}
			return pgx.CollectRows(rows, pgx.RowTo[string])
		},
		Describe: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) (d override.Detail, err error) {
			// The cancel ends every place: the confirmed participants go to none.
			err = db.QueryRow(ctx, `
				SELECT m.title || coalesce(' · ' || o.group_label, ''),
				       (SELECT count(*) FROM enrolments WHERE offering_id = o.offering_id AND status = 'CONFIRMED' AND NOT trial)::integer
				FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid`, r.TargetID).Scan(&d.Subject, &d.Before)
			return d, err
		},
		// The series of the module, the plans of the enrolled students, then the offering with its series, are locked before the request, as
		// the cancel does (series, plans, offering, request everywhere; a teacher's request takes the offering and then the request).
		Lock: func(ctx context.Context, tx pgx.Tx, _ time.Time, r override.Request) error {
			err := lockSeriesCommand(ctx, tx, r.TargetID)
			if err == nil && s.Places != nil {
				err = s.Places.LockPlans(ctx, tx, r.TargetID, false)
			}
			// The offering with its series, as the cancel takes them (lockFor).
			if err == nil {
				err = lockSeriesOf(ctx, tx, r.TargetID)
			}
			return err
		},
		Replay: s.replayCancel,
	})
	return s
}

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
	return s.cancelIn(ctx, tx, now, decider, &req, reason, req.GetMessage(), append(others, skip...), &epochsv1.CancelOfferingResponse{})
}

// RequestRenderers are the texts of the notices of the cancel request in the notification list.
func RequestRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		KindCancelRequested: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRequest, nil), Link: "/requests",
				What: i18n.T(l, i18n.NoticeCancelRequested, map[string]string{"requester": v.Params.Message, "module": v.Params.After, "reason": v.Params.Subject})}
		}},
		KindCancelDecided: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := i18n.NoticeCancelDeclined
			if v.Params.Before == "approved" {
				key = i18n.NoticeCancelApproved
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRequest, nil), Link: "/modules",
				What: i18n.T(l, key, map[string]string{"decider": v.Params.Message, "module": v.Params.After, "reason": v.Params.Subject})}
		}},
	}
}
