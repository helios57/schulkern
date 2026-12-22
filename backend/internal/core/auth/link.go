package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// RequestLink asks for a sign-in link to be mailed to address. It does the
// same for every address, whether an account has it or not: it enqueues the
// job that looks for the account, so the answer and the time it takes tell
// nothing about who has an account (anti-enumeration). The caller has applied
// the rate limit per address (internal/httpapi).
func (s *Service) RequestLink(ctx context.Context, address string) error {
	if err := EnqueueLink(ctx, s.pool, s.clock.Now(), address); err != nil {
		return err
	}
	s.wake()
	return nil
}

// EnqueueLink queues the job that mails a sign-in link to address, in db's transaction: the
// running installation's job runner sends it (also for `schulkern init`, whose first admin gets
// the link by email, never in the command's output). now is the instant of the injected clock.
func EnqueueLink(ctx context.Context, db jobs.DB, now time.Time, address string) error {
	email, err := NormalizeEmail(address)
	if err != nil {
		return err
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{
		Feature: jobs.FeatureCore,
		Kind:    JobMagicLink,
		Payload: encodeLinkJob(email),
	})
}

// The payload of JobMagicLink in Protobuf wire format (AGENTS.md §5: no
// untyped payloads): message MagicLinkJob { string email = 1; }. The token is
// created by the job, so no secret waits in the queue.
const linkJobEmail protowire.Number = 1

func encodeLinkJob(email string) []byte {
	return protowire.AppendString(protowire.AppendTag(nil, linkJobEmail, protowire.BytesType), email)
}

func decodeLinkJob(payload []byte) (string, error) {
	email := ""
	for len(payload) > 0 {
		number, kind, n := protowire.ConsumeTag(payload)
		if n < 0 {
			return "", protowire.ParseError(n)
		}
		payload = payload[n:]
		if number == linkJobEmail && kind == protowire.BytesType {
			value, n := protowire.ConsumeString(payload)
			if n < 0 {
				return "", protowire.ParseError(n)
			}
			email, payload = value, payload[n:]
			continue
		}
		// A field a later version added.
		n = protowire.ConsumeFieldValue(number, kind, payload)
		if n < 0 {
			return "", protowire.ParseError(n)
		}
		payload = payload[n:]
	}
	if email == "" {
		return "", errors.New("auth: the job names no address")
	}
	return email, nil
}

// sendLink is the handler of JobMagicLink: when an active account has the
// address, it stores the hash of a new token and mails the link. The link is
// valid for LinkTTL from now, the instant it is sent.
func (s *Service) sendLink(ctx context.Context, job jobs.Job) error {
	email, err := decodeLinkJob(job.Payload)
	if err != nil {
		// Trying again cannot help; the job ends here.
		s.log.Error("auth: a sign-in link job cannot be read", "class", "payload")
		return nil
	}
	var userID, firstName, locale string
	err = s.pool.QueryRow(ctx, `
		SELECT user_id::text, first_name, preferred_locale FROM users u WHERE email = $1 AND status = 'ACTIVE' AND NOT `+recoveringSQL,
		email).Scan(&userID, &firstName, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		// No account, or one that is invited, locked or being recovered: nothing is sent, and nobody is told.
		return nil
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}

	token := newToken()
	hash := hashToken(token)
	now := s.clock.Now()
	err = s.withTx(ctx, func(tx dbtx) error {
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		// Housekeeping in passing: tokens nobody can use any more; one another transaction holds is left to it.
		if _, err := tx.Exec(ctx, `
			DELETE FROM auth_email_tokens WHERE token_hash IN (
				SELECT token_hash FROM auth_email_tokens WHERE expires_at <= $1 FOR UPDATE SKIP LOCKED)`, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO auth_email_tokens (token_hash, kind, user_id, created_at, expires_at)
			VALUES ($1, 'MAGIC_LINK', $2::uuid, $3, $4)`, hash, userID, now, now.Add(LinkTTL))
		return err
	})
	if err != nil {
		return jobs.Classify("database", err)
	}

	l := i18n.Parse(locale)
	params := map[string]string{"first_name": firstName, "school": school.ShortName, "link": s.baseURL + ConfirmPath + "#" + token}
	err = s.mailer.Send(ctx, notify.Message{
		To:      []string{email},
		Subject: i18n.T(l, i18n.MailMagicLinkSubject, params),
		Text:    i18n.T(l, i18n.MailMagicLinkBody, params),
	})
	if err != nil {
		// The link never left: its token must not stay valid. The next attempt makes a new one.
		if _, delErr := s.pool.Exec(context.WithoutCancel(ctx), `DELETE FROM auth_email_tokens WHERE token_hash = $1`, hash); delErr != nil {
			s.log.Error("auth: the token of an unsent sign-in link could not be deleted", "class", "database")
		}
		return err
	}
	return nil
}

// ConfirmPath is the page a sign-in link opens. The token follows as the
// fragment, which a browser never sends to a server: it appears in no access
// log and no Referer. The page shows who signs in (PeekLink) and redeems the
// token only on the click (ConfirmLink): a mail scanner that opens the link
// cannot use it up.
const ConfirmPath = "/login/confirm"

// RecoveryPath is the same page for a recovery link (recover.go): it says what happened to the account, and a link
// that is not valid any more leads back to the school office instead of the login page.
const RecoveryPath = "/login/recovery"

// PeekLink returns whose sign-in link token is, without using it up.
func (s *Service) PeekLink(ctx context.Context, token string) (Identity, error) {
	if len(token) != tokenLength {
		return Identity{}, ErrLinkInvalid
	}
	id, err := scanIdentity(s.pool.QueryRow(ctx, `
		SELECT `+identityColumns+`
		FROM auth_email_tokens t JOIN users u USING (user_id)
		WHERE t.token_hash = $1 AND t.kind IN ('MAGIC_LINK', 'RECOVERY') AND t.expires_at > $2 AND u.status = 'ACTIVE'`,
		hashToken(token), s.clock.Now()))
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrLinkInvalid
	}
	if err != nil {
		return Identity{}, fmt.Errorf("auth: reading a sign-in link: %w", err)
	}
	return id, nil
}

// ConfirmLink redeems a sign-in link and opens a session. The token is deleted
// in the same transaction that creates the session (DELETE … RETURNING), so it
// works exactly once, also for two requests at the same time.
func (s *Service) ConfirmLink(ctx context.Context, token string) (Identity, Tokens, error) {
	if len(token) != tokenLength {
		return Identity{}, Tokens{}, ErrLinkInvalid
	}
	var id Identity
	var tokens Tokens
	now := s.clock.Now()
	err := s.withTx(ctx, func(tx dbtx) error {
		// The account's row before the token's (lockAccount): its owner is read first, then the token is
		// deleted; a token used up meanwhile is none.
		var userID string
		err := tx.QueryRow(ctx, `
			SELECT user_id::text FROM auth_email_tokens
			WHERE token_hash = $1 AND kind IN ('MAGIC_LINK', 'RECOVERY') AND expires_at > $2`, hashToken(token), now).Scan(&userID)
		if err != nil {
			return err
		}
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		var method string
		if err := tx.QueryRow(ctx, `
			DELETE FROM auth_email_tokens
			WHERE token_hash = $1 AND kind IN ('MAGIC_LINK', 'RECOVERY') AND expires_at > $2
			RETURNING user_id::text, kind`, hashToken(token), now).Scan(&userID, &method); err != nil {
			return err
		}
		// The account may have been locked since the link was sent.
		var active bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE user_id = $1::uuid AND status = 'ACTIVE')`, userID).Scan(&active); err != nil {
			return err
		}
		if !active {
			return pgx.ErrNoRows
		}
		var sessionID string
		if tokens, sessionID, err = openSession(ctx, tx, now, userID, method); err != nil {
			return err
		}
		// A staff session starts in MFA_SETUP_REQUIRED or MFA_REQUIRED (State).
		id, err = scanSessionIdentity(tx.QueryRow(ctx, `
			SELECT `+sessionIdentityColumns+` FROM auth_sessions s JOIN users u USING (user_id) WHERE s.session_id = $1::uuid`, sessionID))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, Tokens{}, ErrLinkInvalid
	}
	if err != nil {
		return Identity{}, Tokens{}, fmt.Errorf("auth: redeeming a sign-in link: %w", err)
	}
	return id, tokens, nil
}
