package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Invitations (REQ-CUST-GOV-001, AUTH-AND-SECURITY §1; UJ-01.S1, S5, E8). Ported from
// lernja-identity's guardian_invite: a 256-bit token of which only the SHA-256 is stored, valid 7
// days, single use. Changed: one open invitation per account (table invitations, keyed by the
// account), so sending it again replaces the token and the old link stops working; the token is
// made and mailed by a job of this process (no secret waits in the queue); opening the link only
// reads it (PeekInvitation), and only the click "Einladung annehmen" (a same-origin POST) redeems
// it, so a mail scanner that fetches the link cannot use it up. Every instant comes from the
// injected clock.

const (
	// InvitationTTL is how long an invitation link works (REQ-CUST-GOV-001).
	InvitationTTL = 7 * 24 * time.Hour
	// JobInvitation is the job that makes an invitation's token and mails the link.
	JobInvitation = "auth.invitation"
	// InvitePath is the page an invitation link opens; the token follows as the fragment, which a
	// browser never sends to a server (no access log, no Referer).
	InvitePath = "/invite"
)

// ErrInvitationInvalid means the invitation is unknown, used, replaced, older than InvitationTTL,
// or its account is not invited any more. Which of them is never told.
var ErrInvitationInvalid = errors.New("auth: the invitation is not valid")

// Accepted is what runs in the transaction of an accepted invitation (OnInvitationAccepted):
// internal/core/people announces the change to the office's open pages.
type Accepted func(ctx context.Context, db jobs.DB, now time.Time, userID string) error

// OnInvitationAccepted sets what runs in the transaction of an accepted invitation. Set it before
// the first request; nil does nothing.
func (s *Service) OnInvitationAccepted(fn Accepted) {
	s.endMu.Lock()
	defer s.endMu.Unlock()
	s.onAccepted = fn
}

// OnInvitationUndeliverable sets what runs in the transaction that records a hard bounce of an
// invitation (UJ-17.S16): internal/core/people announces it to the office's open pages. Set it before
// the first request; nil does nothing.
func (s *Service) OnInvitationUndeliverable(fn Accepted) {
	s.endMu.Lock()
	defer s.endMu.Unlock()
	s.onUndeliverable = fn
}

// EnqueueInvitation queues the job that mails userID's invitation, in db's transaction (the caller
// has set the account to INVITED). invitedBy is the account that sends it ("" for none).
func EnqueueInvitation(ctx context.Context, db jobs.DB, now time.Time, userID, invitedBy string) error {
	payload := protowire.AppendString(protowire.AppendTag(nil, inviteJobUser, protowire.BytesType), userID)
	if invitedBy != "" {
		payload = protowire.AppendString(protowire.AppendTag(payload, inviteJobBy, protowire.BytesType), invitedBy)
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobInvitation, Payload: payload})
}

// The payload of JobInvitation in Protobuf wire format (AGENTS.md §5):
// message InvitationJob { string user_id = 1; string invited_by = 2; }.
const (
	inviteJobUser protowire.Number = 1
	inviteJobBy   protowire.Number = 2
)

func decodeInvitationJob(payload []byte) (userID, invitedBy string, err error) {
	for len(payload) > 0 {
		number, kind, n := protowire.ConsumeTag(payload)
		if n < 0 {
			return "", "", protowire.ParseError(n)
		}
		payload = payload[n:]
		if (number == inviteJobUser || number == inviteJobBy) && kind == protowire.BytesType {
			value, n := protowire.ConsumeString(payload)
			if n < 0 {
				return "", "", protowire.ParseError(n)
			}
			if number == inviteJobUser {
				userID = value
			} else {
				invitedBy = value
			}
			payload = payload[n:]
			continue
		}
		// A field a later version added.
		n = protowire.ConsumeFieldValue(number, kind, payload)
		if n < 0 {
			return "", "", protowire.ParseError(n)
		}
		payload = payload[n:]
	}
	if userID == "" {
		return "", "", errors.New("auth: the job names no account")
	}
	return userID, invitedBy, nil
}

// sendInvitation is the handler of JobInvitation: when the account is still invited, it stores the
// hash of a new token (replacing an earlier invitation) and mails the link in the person's
// language. The link is valid for InvitationTTL from now, the instant it is sent.
func (s *Service) sendInvitation(ctx context.Context, job jobs.Job) error {
	userID, invitedBy, err := decodeInvitationJob(job.Payload)
	if err != nil {
		s.log.Error("auth: an invitation job cannot be read", "class", "payload")
		return nil
	}
	_, _, _, found, err := s.readInvited(ctx, userID)
	if err != nil {
		return jobs.Classify("database", err)
	}
	if !found {
		// Accepted, locked or deleted since: nothing is sent.
		return nil
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	token := newToken()
	hash := hashToken(token)
	now := s.clock.Now()
	if s.afterInvitedRead != nil {
		s.afterInvitedRead()
	}
	// The mail uses what the locked row holds at the write, not the earlier read.
	email, firstName, locale, stored, err := s.storeInvitation(ctx, userID, invitedBy, hash, now)
	if err != nil {
		return jobs.Classify("database", err)
	}
	if !stored {
		// Locked or accepted between the read and the write: no token, no mail.
		return nil
	}
	subject, text := invitationMail(i18n.Parse(locale), firstName, school.Name, s.baseURL+InvitePath+"#"+token, now)
	err = s.mailer.Send(ctx, notify.Message{To: []string{email}, Subject: subject, Text: text})
	if notify.RecipientRejected(err) {
		// A hard bounce (UJ-17.S16): sending again cannot help until the office corrects the address.
		recordErr := s.undeliverable(context.WithoutCancel(ctx), userID, hash)
		if recordErr == nil {
			return nil
		}
		// Not recorded: the job runs again, and the unsent link must not stay valid meanwhile.
		err = jobs.Classify("database", recordErr)
	}
	if err != nil {
		// The link never left: its token must not stay valid. The next attempt makes a new one.
		if _, delErr := s.pool.Exec(context.WithoutCancel(ctx), `DELETE FROM invitations WHERE token_hash = $1`, hash); delErr != nil {
			s.log.Error("auth: the token of an unsent invitation could not be deleted", "class", "database")
		}
		return err
	}
	_, err = s.pool.Exec(context.WithoutCancel(ctx), `
		INSERT INTO email_delivery_status (user_id, status, updated_at) VALUES ($1::uuid, 'SENT', $2)
		ON CONFLICT (user_id) DO UPDATE SET status = 'SENT', updated_at = EXCLUDED.updated_at`, userID, s.clock.Now())
	if err != nil {
		// The link has left; the next send records the delivery again.
		s.log.Error("auth: the delivery of an invitation could not be recorded", "class", "database")
	}
	return nil
}

// undeliverable records that the mail server refused userID's address: the unsent link's token
// goes, the account's delivery status is REJECTED, and the office's open pages are told, in one
// transaction. Nothing of the address or the server's answer is stored or logged.
func (s *Service) undeliverable(ctx context.Context, userID string, hash []byte) error {
	now := s.clock.Now()
	return s.withTx(ctx, func(tx dbtx) error {
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM invitations WHERE token_hash = $1`, hash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO email_delivery_status (user_id, status, updated_at) VALUES ($1::uuid, 'REJECTED', $2)
			ON CONFLICT (user_id) DO UPDATE SET status = 'REJECTED', updated_at = EXCLUDED.updated_at`, userID, now); err != nil {
			return err
		}
		s.endMu.Lock()
		fn := s.onUndeliverable
		s.endMu.Unlock()
		if fn == nil {
			return nil
		}
		return fn(ctx, tx, now, userID)
	})
}

// invitationMail is the invitation email in language l: the subject and the text with the link,
// valid for InvitationTTL from now.
func invitationMail(l i18n.Locale, firstName, school, link string, now time.Time) (string, string) {
	until := now.In(clock.Zurich).Add(InvitationTTL).Format("02.01.2006")
	params := map[string]string{"first_name": firstName, "school": school, "link": link, "until": until}
	return i18n.T(l, i18n.MailInvitationSubject, params), i18n.T(l, i18n.MailInvitationBody, params)
}

// InvitationPreview is the invitation email as firstName would get it in language l now, with the
// link's secret left out (board Invitations: the office reads the text of each language before a
// wave leaves, UJ-17.S14).
func (s *Service) InvitationPreview(ctx context.Context, l i18n.Locale, firstName string) (subject, text string, err error) {
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return "", "", fmt.Errorf("auth: reading the school for a preview: %w", err)
	}
	subject, text = invitationMail(l, firstName, school.Name, s.baseURL+InvitePath+"#…", s.clock.Now())
	return subject, text, nil
}

// Invitation is what the invitation page shows before it is accepted (board Invite, step 1).
type Invitation struct {
	FirstName string
	LastName  string
	Email     string
	Roles     authz.Role
	Locale    string
	// InviterName and InviterRoles: who sent it, as the account is now ("" and 0 when it is gone).
	InviterName  string
	InviterRoles authz.Role
	ExpiresAt    time.Time
	// Children: a guardian's current children with their grade.
	Children []InvitedChild
	// ClassName and CoachName: a student's class and coach today ("" without).
	ClassName string
	CoachName string
	// Google and Microsoft: the sign-in providers the school has switched on (the sign-in link is
	// always offered).
	Google    bool
	Microsoft bool
}

// InvitedChild is a guardian's child as the invitation names it.
type InvitedChild struct {
	Name  string
	Grade int // -1 without a current enrolment
	// Label is the school's own label of the grade (slice 1D.16), "" for the built-in one.
	Label string
}

// zurichDay is the school's date of an instant, as a date parameter.
func zurichDay(t time.Time) string { return t.In(clock.Zurich).Format(time.DateOnly) }

// PeekInvitation returns what an invitation offers, without using it up. It answers
// ErrInvitationInvalid alike for every reason a link does not work.
func (s *Service) PeekInvitation(ctx context.Context, token string) (Invitation, error) {
	if len(token) != tokenLength {
		return Invitation{}, ErrInvitationInvalid
	}
	now := s.clock.Now()
	var inv Invitation
	var userID string
	var roles, inviterRoles int32
	err := s.pool.QueryRow(ctx, `
		SELECT u.user_id::text, u.first_name, u.last_name, u.email::text, u.roles, u.preferred_locale,
		       coalesce(b.first_name || ' ' || b.last_name, ''), coalesce(b.roles, 0), i.expires_at,
		       coalesce(st.sign_in_google, false), coalesce(st.sign_in_microsoft, false)
		FROM invitations i
		JOIN users u ON u.user_id = i.user_id
		LEFT JOIN users b ON b.user_id = i.invited_by
		LEFT JOIN school_settings st ON true
		WHERE i.token_hash = $1 AND i.expires_at > $2 AND u.status = 'INVITED'`,
		hashToken(token), now).Scan(&userID, &inv.FirstName, &inv.LastName, &inv.Email, &roles, &inv.Locale,
		&inv.InviterName, &inviterRoles, &inv.ExpiresAt, &inv.Google, &inv.Microsoft)
	if errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, ErrInvitationInvalid
	}
	if err != nil {
		return Invitation{}, fmt.Errorf("auth: reading an invitation: %w", err)
	}
	inv.Roles, inv.InviterRoles = authz.Role(roles), authz.Role(inviterRoles)
	today := zurichDay(now)
	rows, err := s.pool.Query(ctx, `
		SELECT s.first_name || ' ' || s.last_name, coalesce(e.grade, -1), coalesce(gl.label, '')
		FROM guardians g
		JOIN student_guardians sg ON sg.guardian_id = g.guardian_id AND sg.valid_period @> $2::date
		JOIN students s ON s.student_id = sg.student_id
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date
		LEFT JOIN grade_labels gl ON gl.grade = e.grade
		WHERE g.user_id = $1::uuid
		ORDER BY s.first_name, s.last_name`, userID, today)
	if err != nil {
		return Invitation{}, fmt.Errorf("auth: reading an invitation's children: %w", err)
	}
	inv.Children, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (InvitedChild, error) {
		var c InvitedChild
		err := r.Scan(&c.Name, &c.Grade, &c.Label)
		return c, err
	})
	if err != nil {
		return Invitation{}, fmt.Errorf("auth: reading an invitation's children: %w", err)
	}
	err = s.pool.QueryRow(ctx, `
		SELECT c.name, coalesce(co.first_name || ' ' || co.last_name, '')
		FROM students s
		JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date
		JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN users co ON co.user_id = coalesce(e.coach_user_id, c.class_teacher_user_id)
		WHERE s.user_id = $1::uuid`, userID, today).Scan(&inv.ClassName, &inv.CoachName)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, fmt.Errorf("auth: reading an invitation's class: %w", err)
	}
	return inv, nil
}

// AcceptInvitation redeems an invitation: the account becomes active with the language the person
// chose, and a session opens on the device that clicked. The token is deleted in the same
// transaction (DELETE … RETURNING), so it works once, also for two clicks at the same time. The
// office's open pages follow live (the dashboard's open invitations, the person's status).
func (s *Service) AcceptInvitation(ctx context.Context, token string, locale i18n.Locale) (Identity, Tokens, error) {
	if len(token) != tokenLength || i18n.Parse(string(locale)) != locale {
		return Identity{}, Tokens{}, ErrInvitationInvalid
	}
	var id Identity
	var tokens Tokens
	now := s.clock.Now()
	err := s.withTx(ctx, func(tx dbtx) error {
		// The school's languages before any account (settings.HoldLanguages): one that is no longer offered becomes the default.
		offered, err := settings.HoldLanguages(ctx, tx)
		if err != nil {
			return err
		}
		locale = offered.Or(locale)
		// The account's row before the invitation's (lockAccount): its owner is read first, then the
		// invitation is deleted; one used up meanwhile is none.
		var userID string
		err = tx.QueryRow(ctx, `SELECT user_id::text FROM invitations WHERE token_hash = $1 AND expires_at > $2`,
			hashToken(token), now).Scan(&userID)
		if err != nil {
			return err
		}
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			DELETE FROM invitations WHERE token_hash = $1 AND expires_at > $2
			RETURNING user_id::text`, hashToken(token), now).Scan(&userID); err != nil {
			return err
		}
		// Locked or activated another way since the link was sent: the rollback keeps the row.
		err = tx.QueryRow(ctx, `
			UPDATE users SET status = 'ACTIVE', preferred_locale = $2, appearance_version = appearance_version + 1, updated_at = $3
			WHERE user_id = $1::uuid AND status = 'INVITED'
			RETURNING user_id::text`, userID, string(locale), now).Scan(&userID)
		if err != nil {
			return err
		}
		if err := startAppearance(ctx, tx, userID); err != nil {
			return err
		}
		var sessionID string
		if tokens, sessionID, err = openSession(ctx, tx, now, userID, "MAGIC_LINK"); err != nil {
			return err
		}
		id, err = scanSessionIdentity(tx.QueryRow(ctx, `
			SELECT `+sessionIdentityColumns+` FROM auth_sessions s JOIN users u USING (user_id) WHERE s.session_id = $1::uuid`, sessionID))
		if err != nil {
			return err
		}
		s.endMu.Lock()
		accepted := s.onAccepted
		s.endMu.Unlock()
		if accepted == nil {
			return nil
		}
		return accepted(ctx, tx, now, userID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, Tokens{}, ErrInvitationInvalid
	}
	if err != nil {
		return Identity{}, Tokens{}, fmt.Errorf("auth: accepting an invitation: %w", err)
	}
	return id, tokens, nil
}

// startAppearance gives an account that starts now the scheme the school chose for new accounts (slice 5A.2, UJ-11.S15).
// Following the device is what an account without a choice does anyway, so nothing is stored for it. An account that was
// active before keeps what it has.
func startAppearance(ctx context.Context, tx dbtx, userID string) error {
	theme, err := settings.ReadTheme(ctx, tx)
	if err != nil {
		return err
	}
	scheme, ok := map[corev1.ThemeScheme]corev1.Scheme{
		corev1.ThemeScheme_THEME_SCHEME_LIGHT: corev1.Scheme_SCHEME_LIGHT, corev1.ThemeScheme_THEME_SCHEME_DARK: corev1.Scheme_SCHEME_DARK,
	}[theme.GetTheme().GetDefaultScheme()]
	if !ok {
		return nil
	}
	stored, err := proto.Marshal(&corev1.Appearance{Scheme: scheme, Contrast: corev1.Contrast_CONTRAST_NORMAL, TextSize: 100})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE users SET appearance = $2 WHERE user_id = $1::uuid AND appearance IS NULL`, userID, stored)
	return err
}

// readInvited reads what the mail needs of an account that is still invited.
func (s *Service) readInvited(ctx context.Context, userID string) (email, firstName, locale string, found bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT email::text, first_name, preferred_locale FROM users WHERE user_id = $1::uuid AND status = 'INVITED'`,
		userID).Scan(&email, &firstName, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", false, err
	}
	return email, firstName, locale, true, nil
}

// storeInvitation stores the hash of a new token (replacing an earlier invitation) and reports
// whether it did, with the address, first name and language of the row it held. The account row is
// read FOR SHARE in the same statement: a lock that commits first (people.Lock deletes the
// invitation) leaves no row to insert from, and one that comes later waits for this statement and
// then deletes the invitation.
func (s *Service) storeInvitation(ctx context.Context, userID, invitedBy string, hash []byte, now time.Time) (email, firstName, locale string, stored bool, err error) {
	var by any
	if invitedBy != "" {
		by = invitedBy
	}
	err = s.pool.QueryRow(ctx, `
		WITH u AS (
			SELECT user_id, email::text AS email, first_name, preferred_locale
			FROM users WHERE user_id = $1::uuid AND status = 'INVITED' FOR SHARE
		), ins AS (
			INSERT INTO invitations (user_id, token_hash, invited_by, created_at, expires_at)
			SELECT user_id, $2, (SELECT user_id FROM users WHERE user_id = $3::uuid), $4, $5 FROM u
			ON CONFLICT (user_id) DO UPDATE
			SET token_hash = EXCLUDED.token_hash, invited_by = EXCLUDED.invited_by,
			    created_at = EXCLUDED.created_at, expires_at = EXCLUDED.expires_at
			RETURNING user_id
		)
		SELECT u.email, u.first_name, u.preferred_locale FROM u JOIN ins USING (user_id)`,
		userID, hash, by, now, now.Add(InvitationTTL)).Scan(&email, &firstName, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", false, err
	}
	return email, firstName, locale, true, nil
}
