package people

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The invitation waves of MasterDataService (slice 1A.7, UJ-17.S14, S15, S16, E11).

// Preview renders the invitation email as a person with this first name gets it in language l now,
// without the link's secret (auth.Service.InvitationPreview).
type Preview func(ctx context.Context, l i18n.Locale, firstName string) (subject, text string, err error)

// OnInvitationPreview sets what renders the email preview of the invitations page. Set it before the
// first request; without it the page shows no preview.
func (s *Service) OnInvitationPreview(fn Preview) *Service {
	s.preview = fn
	return s
}

var groupProto = map[Group]corev1.InvitationGroup{
	GroupStudents:  corev1.InvitationGroup_INVITATION_GROUP_STUDENTS,
	GroupGuardians: corev1.InvitationGroup_INVITATION_GROUP_GUARDIANS,
	GroupTeachers:  corev1.InvitationGroup_INVITATION_GROUP_TEACHERS,
	GroupStaff:     corev1.InvitationGroup_INVITATION_GROUP_STAFF,
}

// GetInvitations returns who waits for an invitation, the email in each of their languages and the
// sent waves.
func (s *Service) GetInvitations(ctx context.Context, _ *corev1.GetInvitationsRequest) (*corev1.GetInvitationsResponse, error) {
	waiting, err := ListWaiting(ctx, s.pool, s.today())
	if err != nil {
		return nil, s.internal("the people waiting for an invitation", err)
	}
	waves, err := ListWaves(ctx, s.pool, s.clock.Now())
	if err != nil {
		return nil, s.internal("the waves", err)
	}
	next, err := NextWave(ctx, s.pool)
	if err != nil {
		return nil, s.internal("the next wave", err)
	}
	out := &corev1.GetInvitationsResponse{NextWave: int32(next)}
	// The preview of a language greets its first recipient, as her email will.
	first := map[i18n.Locale]string{}
	for _, w := range waiting {
		out.Waiting = append(out.Waiting, &corev1.WaitingPerson{
			Id: w.ID, Group: groupProto[w.Group], Name: w.FirstName + " " + w.LastName, Email: w.Email, Locale: w.Locale,
			NoOwnAddress: w.NoOwnAddress,
		})
		if l := i18n.Parse(w.Locale); !w.NoOwnAddress && first[l] == "" {
			first[l] = w.FirstName
		}
	}
	if s.preview != nil {
		for _, l := range i18n.Locales {
			name, ok := first[l]
			if !ok {
				continue
			}
			subject, text, err := s.preview(ctx, l, name)
			if err != nil {
				return nil, s.internal("the email preview", err)
			}
			out.Previews = append(out.Previews, &corev1.InvitationPreview{Locale: string(l), Subject: subject, Text: text})
		}
	}
	for _, w := range waves {
		row := &corev1.InvitationWave{
			Id: w.ID, Number: int32(w.Number), SentAt: timestamppb.New(w.SentAt), Sent: int32(w.Sent),
			Accepted: int32(w.Accepted), Open: int32(w.Open), Undeliverable: int32(w.Undeliverable), Resent: w.Resent,
		}
		for _, g := range w.Groups {
			row.Groups = append(row.Groups, groupProto[g])
		}
		out.Waves = append(out.Waves, row)
	}
	return out, nil
}

// ResendInvitations sends the open invitations of a wave, or one person's, again.
func (s *Service) ResendInvitations(ctx context.Context, req *corev1.ResendInvitationsRequest) (*corev1.ResendInvitationsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if (req.GetWaveId() == "") == (req.GetPersonId() == "") {
		return nil, status.Error(codes.InvalidArgument, "wave_id")
	}
	out := &corev1.ResendInvitationsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ResendInvitations", out, func(tx pgx.Tx, now time.Time) error {
		var r Resent
		var err error
		if req.GetWaveId() != "" {
			r, err = ResendWave(ctx, tx, now, actorOf(p), req.GetWaveId())
		} else {
			r, err = ResendPerson(ctx, tx, now, actorOf(p), req.GetPersonId())
		}
		out.Sent, out.Undeliverable = int32(r.Sent), int32(r.Undeliverable)
		return err
	})
	if errors.Is(err, ErrNotInvited) {
		return nil, status.Error(codes.FailedPrecondition, "not_invited")
	}
	if err != nil {
		return nil, s.commandError(err, "sending invitations again")
	}
	s.wake()
	return out, nil
}

// CorrectEmail corrects an address the mail server refused.
func (s *Service) CorrectEmail(ctx context.Context, req *corev1.CorrectEmailRequest) (*corev1.CorrectEmailResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.checkDomain(req.GetEmail()); err != nil {
		return nil, err
	}
	out := &corev1.CorrectEmailResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CorrectEmail", out, func(tx pgx.Tx, now time.Time) error {
		_, err := CorrectEmail(ctx, tx, now, actorOf(p), req.GetId(), req.GetEmail())
		if err != nil {
			return err
		}
		return changed(ctx, tx, now, req.GetId())
	})
	if errors.Is(err, ErrDeliverable) {
		return nil, status.Error(codes.FailedPrecondition, "deliverable")
	}
	if err != nil {
		return nil, s.commandError(err, "correcting an address")
	}
	return out, nil
}

// invitationProto adds a person's wave to her account (UJ-17.S15).
func (s *Service) invitationProto(ctx context.Context, id string, account *corev1.Account) error {
	userID, _, err := accountOf(ctx, s.pool, id)
	if errors.Is(err, ErrNoAccount) {
		return nil
	}
	if err != nil {
		return err
	}
	inv, err := invitationOf(ctx, s.pool, userID)
	if err != nil || inv == nil {
		return err
	}
	account.Wave, account.InvitedAt, account.AcceptedAt = int32(inv.Wave), timestamppb.New(inv.SentAt), timeProto(inv.AcceptedAt)
	return nil
}
