package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The locked-out sole admin (REQ-CUST-GOV-012, REQ-TECH-SEC-011; AUTH-AND-SECURITY §4; UJ-11.S16):
// the operator runs `schulkern recover-admin --email …`. Her sessions, password, passkeys, connected Google and Microsoft accounts and second factor are revoked,
// a single-use recovery link (RecoveryTTL) goes to her email, the DPO is told by email, and one
// admin_audit_log row names the operator as the actor. The link signs her in like a sign-in link;
// her session is MFA_SETUP_REQUIRED, so nothing works until she has set up a new second factor and
// recovery codes. The operator gets no session and the command prints nobody's data.

const (
	// RecoveryTTL is how long a recovery link works.
	RecoveryTTL = 15 * time.Minute
	// JobRecoveryLink creates a recovery link and mails it.
	JobRecoveryLink = "auth.recovery_link"
	// JobAdminRecovered tells the DPOs that an admin account was recovered by the operator.
	JobAdminRecovered = "auth.admin_recovered"
)

// MethodRecovery is the method of a session opened with a recovery link.
const MethodRecovery = "RECOVERY"

// RecoveringSQL is whether the account of the users row u waits for the new second factor of a recovery: every way into
// it was revoked, and until the factor is set up only the recovery link opens a session. It holds while the account has
// a staff role: without one it owes no second factor, and the sign-in link is its ordinary way in.
var RecoveringSQL = `(u.recovering_since IS NOT NULL AND u.roles & ` + strconv.Itoa(int(authz.StaffRoles)) + ` <> 0)`

// ActsSQL is whether the account of the users row u can act: it is active and does not wait for the new second factor of a
// recovery. Every rule that needs somebody to act (another school admin who approves, the last one who stays) asks this.
var ActsSQL = `(u.status = 'ACTIVE' AND NOT ` + RecoveringSQL + `)`

// errRecovering refuses any other session of such an account. It is a "no rows": every way of signing in answers it
// like an account it does not find, so nobody learns that a recovery is under way.
var errRecovering = fmt.Errorf("auth: only the recovery link opens this account: %w", pgx.ErrNoRows)

// factorSetUp ends the recovery of an account that has a second factor again.
func factorSetUp(ctx context.Context, tx dbtx, userID string) error {
	_, err := tx.Exec(ctx, `UPDATE users SET recovering_since = NULL WHERE user_id = $1::uuid AND recovering_since IS NOT NULL`, userID)
	return err
}

// RecoverStaff takes every way into a staff member's account away and queues the recovery link, in tx: the approval of
// a four-eyes recovery (internal/core/staff, slice 5C.2; UJ-11.S3), which has locked the account and written who
// opened and approved it. It returns the ended sessions; the caller closes their sockets after the commit.
func RecoverStaff(ctx context.Context, tx pgx.Tx, now time.Time, userID string) ([]string, error) {
	ended, err := revokeAccess(ctx, tx, userID, now)
	if err != nil {
		return nil, err
	}
	return ended, jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobRecoveryLink, Payload: encodeUserJob(userID)})
}

// ErrNoAdmin means no account with the address holds the school-admin role.
var ErrNoAdmin = errors.New("auth: no school admin has this address")

// ErrOtherAdmin means another school admin is active: she opens the four-eyes recovery in the app
// (UJ-11.S3) instead of the operator.
var ErrOtherAdmin = errors.New("auth: another school admin is active")

// RecoverAdmin revokes the sessions, the second factor and the recovery codes of the school admin
// with the address, makes her account active again (a school whose only admin was locked or never
// accepted her invitation has no other way back), and queues the recovery link and the DPO's email,
// all in tx. It is the operator's command, so it needs no active admin and passes no last-admin
// guard. It returns the ended sessions: a running installation closes their sockets when it learns
// of it; their tickets are gone with them.
func RecoverAdmin(ctx context.Context, tx pgx.Tx, now time.Time, address string) ([]string, error) {
	email, err := NormalizeEmail(address)
	if err != nil {
		return nil, ErrNoAdmin
	}
	var userID, status string
	err = tx.QueryRow(ctx, `
		SELECT user_id::text, status FROM users WHERE email = $1 AND roles & $2 <> 0 FOR NO KEY UPDATE`,
		email, int32(authz.RoleSchoolAdmin)).Scan(&userID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoAdmin
	}
	if err != nil {
		return nil, fmt.Errorf("auth: reading the admin: %w", err)
	}
	// Only the sole admin is the operator's to recover; with another admin who can act the school recovers her
	// itself, four-eyes (UJ-11.S3), and the operator changes nothing.
	var others int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM users u WHERE `+ActsSQL+` AND roles_at(user_id, roles, $3) & $2 <> 0 AND user_id <> $1::uuid`,
		userID, int32(authz.RoleSchoolAdmin), now).Scan(&others); err != nil {
		return nil, fmt.Errorf("auth: counting the admins: %w", err)
	}
	if others > 0 {
		return nil, ErrOtherAdmin
	}
	ended, err := revokeAccess(ctx, tx, userID, now)
	if err != nil {
		return nil, err
	}
	if status != string(StatusActive) {
		if _, err := tx.Exec(ctx, `UPDATE users SET status = 'ACTIVE', status_before_lock = NULL, updated_at = $2 WHERE user_id = $1::uuid`, userID, now); err != nil {
			return nil, fmt.Errorf("auth: activating the account: %w", err)
		}
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{Action: audit.AdminRecovered, SubjectKind: audit.KindStaff, SubjectID: userID,
		Field: "status", Before: status, After: string(StatusActive)}); err != nil {
		return nil, err
	}
	for _, kind := range []string{JobRecoveryLink, JobAdminRecovered} {
		if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: kind, Payload: encodeUserJob(userID, ended...)}); err != nil {
			return nil, err
		}
	}
	return ended, nil
}

// revokeAccess takes away every way into an account whose row the caller has locked (lockAccount): the
// password, the second factors, the recovery codes, the connected providers, open links and invitations, the
// personal API keys, the calendar links and every session with its tickets, and lets only the recovery link in until a new
// second factor is set up (RecoveringSQL). It returns the ended sessions: the caller closes their
// sockets after the commit.
func revokeAccess(ctx context.Context, tx pgx.Tx, userID string, now time.Time) ([]string, error) {
	for _, q := range []string{
		// The password too: else it alone would sign in before she opens the link, and its
		// MFA_SETUP_REQUIRED session could set up a factor of its own (AUTH-AND-SECURITY §4).
		`DELETE FROM auth_passwords WHERE user_id = $1::uuid`,
		`DELETE FROM auth_totp WHERE user_id = $1::uuid`,
		`DELETE FROM auth_recovery_codes WHERE user_id = $1::uuid`,
		// A passkey signs in by itself, and a connected Google or Microsoft account without any email: they go
		// too, else one of them would open a session before she opens the link (slices 5C.1, 1C.4).
		`DELETE FROM auth_passkeys WHERE user_id = $1::uuid`,
		`DELETE FROM auth_oauth_links WHERE user_id = $1::uuid`,
		`DELETE FROM auth_email_tokens WHERE user_id = $1::uuid`,
		`DELETE FROM invitations WHERE user_id = $1::uuid`,
	} {
		if _, err := tx.Exec(ctx, q, userID); err != nil {
			return nil, fmt.Errorf("auth: revoking the credentials: %w", err)
		}
	}
	// Its calendar links too: they show the timetable without a sign-in, and she makes new ones.
	if _, err := tx.Exec(ctx, `DELETE FROM ical_feeds WHERE user_id = $1::uuid`, userID); err != nil {
		return nil, fmt.Errorf("auth: ending the calendar links: %w", err)
	}
	// Every personal API key of the account ends with its credentials (slice 1D.20, REQ-TECH-SEC-014).
	if err := revokeAllAPIKeys(ctx, tx, userID, now); err != nil {
		return nil, fmt.Errorf("auth: revoking the API keys: %w", err)
	}
	// From now on only the recovery link opens a session, until she has set up a new second factor (openSession).
	if _, err := tx.Exec(ctx, `UPDATE users SET recovering_since = $2 WHERE user_id = $1::uuid`, userID, now); err != nil {
		return nil, fmt.Errorf("auth: marking the recovery: %w", err)
	}
	// The sessions last (the lock order): their tickets go with them.
	rows, err := tx.Query(ctx, `DELETE FROM auth_sessions WHERE user_id = $1::uuid RETURNING session_id::text`, userID)
	if err != nil {
		return nil, fmt.Errorf("auth: ending the sessions: %w", err)
	}
	ended, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("auth: ending the sessions: %w", err)
	}
	return ended, nil
}

// sendRecoveryLink is the handler of JobRecoveryLink: it closes the sockets of the ended sessions, stores the hash of a new token and mails
// the link. It works for RecoveryTTL from now, once.
func (s *Service) sendRecoveryLink(ctx context.Context, job jobs.Job) error {
	userID, ended, err := decodeUserJob(job.Payload)
	if err != nil {
		s.log.Error("auth: a recovery link job cannot be read", "class", "payload")
		return nil
	}
	// The operator's command ran in another process: the sockets of the sessions it ended close here.
	for _, id := range ended {
		s.sessionEnded(id)
	}
	r, ok, err := s.readRecipient(ctx, userID)
	if err != nil || !ok {
		return err
	}
	token := newToken()
	hash := hashToken(token)
	now := s.clock.Now()
	// A retried job (the first run may have mailed before it failed) leaves one valid link: the
	// newest. The old one is deleted in the transaction that stores the new one.
	err = s.withTx(ctx, func(tx dbtx) error {
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM auth_email_tokens WHERE user_id = $1::uuid AND kind = 'RECOVERY' AND expires_at > $2`, userID, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO auth_email_tokens (token_hash, kind, user_id, created_at, expires_at)
			VALUES ($1, 'RECOVERY', $2::uuid, $3, $4)`, hash, userID, now, now.Add(RecoveryTTL))
		return err
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	params := map[string]string{"first_name": r.firstName, "school": r.school, "link": s.baseURL + RecoveryPath + "#" + token}
	err = s.mailer.Send(ctx, notify.Message{
		To:      []string{r.email},
		Subject: i18n.T(r.locale, i18n.MailRecoveryLinkSubject, params),
		Text:    i18n.T(r.locale, i18n.MailRecoveryLinkBody, params),
	})
	if err != nil {
		if _, delErr := s.pool.Exec(context.WithoutCancel(ctx), `DELETE FROM auth_email_tokens WHERE token_hash = $1`, hash); delErr != nil {
			s.log.Error("auth: the token of an unsent recovery link could not be deleted", "class", "database")
		}
		return err
	}
	return nil
}

// sendAdminRecovered is the handler of JobAdminRecovered: every active DPO gets an email that the
// operator recovered the admin account, with its name (UJ-11.S16).
func (s *Service) sendAdminRecovered(ctx context.Context, job jobs.Job) error {
	userID, _, err := decodeUserJob(job.Payload)
	if err != nil {
		s.log.Error("auth: an admin-recovered job cannot be read", "class", "payload")
		return nil
	}
	var admin string
	err = s.pool.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, userID).Scan(&admin)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.RoleDPOAuditor), s.clock.Now())
	if err != nil {
		return jobs.Classify("database", err)
	}
	dpos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return jobs.Classify("database", err)
	}
	for _, id := range dpos {
		r, ok, err := s.readRecipient(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		params := map[string]string{"first_name": r.firstName, "school": r.school, "admin": admin}
		if err := s.mailer.Send(ctx, notify.Message{
			To:      []string{r.email},
			Subject: i18n.T(r.locale, i18n.MailAdminRecoveredSubject, params),
			Text:    i18n.T(r.locale, i18n.MailAdminRecoveredBody, params),
		}); err != nil {
			return err
		}
	}
	return nil
}
