package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Invitations (slice 1A.6, UJ-01.S1, UJ-01.E8; REQ-CUST-GOV-001, REQ-CUST-GOV-025): the office sends
// a person her invitation from the people list. The account becomes INVITED in the command's
// transaction; a job of internal/core/auth makes the token and mails the link, so no secret waits in
// the queue. Sending again replaces the link. A student gets her own account with her invitation,
// from the login grade on and only with an address no other account uses (owner, 2026-12-08: a
// student's address may be shared with a guardian, a staff member or another student).

// The reasons a person is skipped (InviteSkipped.reason).
const (
	SkipActive      = "active"
	SkipLocked      = "locked"
	SkipNoLogin     = "no_login"
	SkipNoEmail     = "no_email"
	SkipSharedEmail = "shared_email"
	// SkipUndeliverable: the mail server refused the address; it must be corrected first (UJ-17.S16).
	SkipUndeliverable = "undeliverable"
)

// MaxInvite is the most people one command invites (a page of the list holds fewer).
const MaxInvite = 500

// Skipped is a person who got no invitation.
type Skipped struct{ ID, Reason string }

// Wave is a sent invitation wave (slice 1A.7): its number and how many invitations left with it.
// Number is 0 when nobody was invited (no wave is made then).
type Wave struct{ Number, Sent int }

// Invite sends the people with these IDs their invitation, as one new wave (slice 1A.7, UJ-17.S14,
// E11). It returns the wave and who was skipped; ErrNotFound for an ID that is no person. now is the
// instant of the injected clock, today the school's date.
func Invite(ctx context.Context, db TxDB, now, today time.Time, actor Actor, ids []string) (Wave, []Skipped, error) {
	var wave Wave
	var waveID string
	var skipped []Skipped
	groups := map[Group]bool{}
	// The invitees' accounts are locked first, in key order (the lock order of the auth tables): two waves
	// that share people then cannot each hold one of them and wait for the other.
	var valid []string
	for _, id := range ids {
		if isUUID(id) {
			valid = append(valid, id)
		}
	}
	// Students first (key order), then users (the lock order, lockAccount): a roster commit takes them in
	// the same order, so a wave and a commit that share people cannot each hold one and want the other.
	if _, err := db.Exec(ctx, `SELECT 1 FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY student_id FOR NO KEY UPDATE`, valid); err != nil {
		return Wave{}, nil, fmt.Errorf("people: locking the invitees: %w", err)
	}
	if _, err := db.Exec(ctx, `
		SELECT 1 FROM users WHERE user_id IN (
			SELECT user_id FROM students WHERE student_id = ANY($1::uuid[]) AND user_id IS NOT NULL
			UNION SELECT user_id FROM guardians WHERE guardian_id = ANY($1::uuid[]) AND user_id IS NOT NULL
			UNION SELECT user_id FROM users WHERE user_id = ANY($1::uuid[]))
		ORDER BY user_id FOR NO KEY UPDATE`, valid); err != nil {
		return Wave{}, nil, fmt.Errorf("people: locking the invitees: %w", err)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		reason, userID, group, err := inviteOne(ctx, db, now, today, actor, id)
		if err != nil {
			return Wave{}, nil, err
		}
		if reason != "" {
			skipped = append(skipped, Skipped{ID: id, Reason: reason})
			continue
		}
		if waveID == "" {
			if waveID, wave.Number, err = newWave(ctx, db, now, actor.UserID); err != nil {
				return Wave{}, nil, err
			}
		}
		if err := joinWave(ctx, db, now, waveID, userID); err != nil {
			return Wave{}, nil, err
		}
		groups[group] = true
		wave.Sent++
	}
	if waveID != "" {
		var names []string
		for _, g := range allGroups {
			if groups[g] {
				names = append(names, string(g))
			}
		}
		if _, err := db.Exec(ctx, `UPDATE invitation_waves SET sent = $2, groups = $3 WHERE wave_id = $1::uuid`, waveID, wave.Sent, names); err != nil {
			return Wave{}, nil, fmt.Errorf("people: counting a wave: %w", err)
		}
	}
	return wave, skipped, nil
}

// inviteOne invites one person, or returns why not. It returns the account and the person's group.
func inviteOne(ctx context.Context, db TxDB, now, today time.Time, actor Actor, id string) (string, string, Group, error) {
	if !isUUID(id) {
		return "", "", "", ErrNotFound
	}
	var kind string
	var roles int32
	var userID, email *string
	err := db.QueryRow(ctx, `
		SELECT 'STUDENT', user_id::text, email::text, 0 FROM students WHERE student_id = $1::uuid
		UNION ALL SELECT 'GUARDIAN', user_id::text, NULL, 0 FROM guardians WHERE guardian_id = $1::uuid
		UNION ALL SELECT 'STAFF', user_id::text, NULL, roles FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0
		LIMIT 1`, id, int32(staffMask)).Scan(&kind, &userID, &email, &roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", ErrNotFound
	}
	if err != nil {
		return "", "", "", fmt.Errorf("people: reading a person to invite: %w", err)
	}
	group := groupOf(Kind(kind), authz.Role(roles))
	before := ""
	if userID == nil {
		// A student without an account: hers is created with the invitation.
		created, reason, err := studentAccount(ctx, db, now, today, id, email)
		if err != nil || reason != "" {
			return reason, "", "", err
		}
		userID = &created
	} else {
		var rejected bool
		err := db.QueryRow(ctx, `
			SELECT status, EXISTS (SELECT 1 FROM email_delivery_status d WHERE d.user_id = u.user_id AND d.status = 'REJECTED')
			FROM users u WHERE user_id = $1::uuid FOR NO KEY UPDATE`, *userID).Scan(&before, &rejected)
		if err != nil {
			return "", "", "", fmt.Errorf("people: reading an account to invite: %w", err)
		}
		switch {
		case before == "ACTIVE":
			return SkipActive, "", "", nil
		case before == "LOCKED":
			return SkipLocked, "", "", nil
		case rejected:
			return SkipUndeliverable, "", "", nil
		}
		if _, err := db.Exec(ctx, `UPDATE users SET status = 'INVITED', updated_at = $2 WHERE user_id = $1::uuid`, *userID, now); err != nil {
			return "", "", "", fmt.Errorf("people: inviting an account: %w", err)
		}
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.InvitationSent,
		SubjectKind: audit.Kind(kind), SubjectID: id, Field: "status", Before: before, After: "INVITED"}); err != nil {
		return "", "", "", err
	}
	return "", *userID, group, auth.EnqueueInvitation(ctx, db, now, *userID, actor.UserID)
}

// studentAccount creates the own account of a student who has none: from the login grade on, with
// her address, when no other account uses it. It returns the account, or the reason it cannot.
func studentAccount(ctx context.Context, db TxDB, now, today time.Time, studentID string, email *string) (string, string, error) {
	var first, last, locale string
	var eligible bool
	err := db.QueryRow(ctx, `
		SELECT s.first_name, s.last_name, s.preferred_locale,
		       coalesce(e.grade >= coalesce((SELECT login_grade FROM school_settings), $3), false)
		FROM students s
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date
		WHERE s.student_id = $1::uuid
		FOR NO KEY UPDATE OF s`, studentID, today.Format(time.DateOnly), LoginGrade).Scan(&first, &last, &locale, &eligible)
	if err != nil {
		return "", "", fmt.Errorf("people: reading a student to invite: %w", err)
	}
	switch {
	case !eligible:
		return "", SkipNoLogin, nil
	case email == nil || *email == "":
		return "", SkipNoEmail, nil
	}
	var taken bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1)`, *email).Scan(&taken); err != nil {
		return "", "", fmt.Errorf("people: checking an address: %w", err)
	}
	if taken {
		return "", SkipSharedEmail, nil
	}
	userID, err := auth.AddUser(ctx, db, now, auth.NewUser{Email: *email, FirstName: first, LastName: last,
		Roles: authz.RoleStudentOS, Status: auth.StatusInvited, Locale: i18n.Locale(locale)})
	if errors.Is(err, auth.ErrEmailTaken) {
		return "", SkipSharedEmail, nil
	}
	if err != nil {
		return "", "", err
	}
	if _, err := db.Exec(ctx, `UPDATE students SET user_id = $2::uuid, updated_at = $3 WHERE student_id = $1::uuid`, studentID, userID, now); err != nil {
		return "", "", fmt.Errorf("people: linking a student's account: %w", err)
	}
	return userID, "", nil
}

// InvitePeople sends each person her invitation; the job runner mails the links after the commit.
func (s *Service) InvitePeople(ctx context.Context, req *corev1.InvitePeopleRequest) (*corev1.InvitePeopleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids := req.GetIds()
	if len(ids) == 0 || len(ids) > MaxInvite {
		return nil, status.Error(codes.InvalidArgument, "ids")
	}
	out := &corev1.InvitePeopleResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "InvitePeople", out, func(tx pgx.Tx, now time.Time) error {
		wave, skipped, err := Invite(ctx, tx, now, s.today(), actorOf(p), ids)
		if err != nil {
			return err
		}
		out.Sent, out.Wave = int32(wave.Sent), int32(wave.Number)
		for _, k := range skipped {
			out.Skipped = append(out.Skipped, &corev1.InviteSkipped{Id: k.ID, Reason: k.Reason})
		}
		for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
			if !slices.ContainsFunc(skipped, func(k Skipped) bool { return k.ID == id }) {
				if err := changed(ctx, tx, now, id); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, s.commandError(err, "sending invitations")
	}
	s.wake()
	return out, nil
}

// InvitationAccepted announces an accepted invitation to the office's open pages (the dashboard's
// open invitations, the person's status) and marks it accepted in its wave: internal/core/auth runs it
// in the transaction of the acceptance (auth.Service.OnInvitationAccepted). Nobody is told personally.
func InvitationAccepted(ctx context.Context, db jobs.DB, now time.Time, userID string) error {
	if _, err := db.Exec(ctx, `UPDATE invitation_wave_members SET accepted_at = $2 WHERE user_id = $1::uuid`, userID, now); err != nil {
		return fmt.Errorf("people: marking an invitation accepted: %w", err)
	}
	// The address works: a refusal recorded earlier is over.
	if _, err := db.Exec(ctx, `DELETE FROM email_delivery_status WHERE user_id = $1::uuid AND status = 'REJECTED'`, userID); err != nil {
		return fmt.Errorf("people: marking an invitation accepted: %w", err)
	}
	return accountChanged(ctx, db, now, userID)
}

// InvitationUndeliverable announces a hard bounce of an invitation to the office's open pages (the
// wave's count, the person's status, the dashboard): internal/core/auth runs it in the transaction
// that records it (auth.Service.OnInvitationUndeliverable, UJ-17.S16).
func InvitationUndeliverable(ctx context.Context, db jobs.DB, now time.Time, userID string) error {
	return accountChanged(ctx, db, now, userID)
}

func accountChanged(ctx context.Context, db jobs.DB, now time.Time, userID string) error {
	payload, err := proto.Marshal(&corev1.PeopleChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, db, now, events.New{
		Scopes: []string{events.ScopeOffice}, Type: EventType, EntityID: userID, RowVersion: 1, Payload: payload,
	})
}
