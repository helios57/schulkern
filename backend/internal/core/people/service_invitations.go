package people

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The invitations of MasterDataService (UJ-17.S14, S15, S16, E11).

var groupProto = map[Group]corev1.InvitationGroup{
	GroupStudents:  corev1.InvitationGroup_INVITATION_GROUP_STUDENTS,
	GroupGuardians: corev1.InvitationGroup_INVITATION_GROUP_GUARDIANS,
	GroupTeachers:  corev1.InvitationGroup_INVITATION_GROUP_TEACHERS,
	GroupStaff:     corev1.InvitationGroup_INVITATION_GROUP_STAFF,
}

// GetInvitations returns who has no account to sign in with yet.
func (s *Service) GetInvitations(ctx context.Context, _ *corev1.GetInvitationsRequest) (*corev1.GetInvitationsResponse, error) {
	people, err := ListWithoutAccount(ctx, s.pool, s.today())
	if err != nil {
		return nil, s.internal("who has no account", err)
	}
	out := &corev1.GetInvitationsResponse{}
	for _, p := range people {
		out.People = append(out.People, &corev1.PersonWithoutAccount{
			Id: p.ID, Group: groupProto[p.Group], Name: p.FirstName + " " + p.LastName, Email: p.Email, NoOwnAddress: p.NoOwnAddress,
			Invited: p.Invited, InvitedAt: timeProto(p.InvitedAt), Undeliverable: p.Undeliverable,
		})
	}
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

// invitationProto adds when a person's open invitation left to her account (UJ-17.S15).
func (s *Service) invitationProto(ctx context.Context, id string, account *corev1.Account) error {
	userID, _, err := accountOf(ctx, s.pool, id)
	if errors.Is(err, ErrNoAccount) {
		return nil
	}
	if err != nil {
		return err
	}
	at, err := invitedAt(ctx, s.pool, userID)
	if err != nil {
		return err
	}
	account.InvitedAt = timeProto(at)
	return nil
}
