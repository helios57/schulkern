package auth

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/auth/passwords"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Sign-in with a password (REQ-CUST-GOV-001, REQ-TECH-SEC-001; AUTH-AND-SECURITY §1; UJ-11.S14, E3,
// E11). Ported from lernja-identity/internal/handlers/{identity,password}.go (LoginPassword): an
// address without an account verifies against a dummy hash, so both paths cost one Argon2id
// computation; the lockout schedule; MigrateOnLogin after a right password. Changed: the failures
// count per typed address in auth_password_attempts, for addresses without an account too, so the
// lockout tells nobody whether an account exists; a locked address is refused before any Argon2id
// work; every instant comes from the injected clock; a staff session still needs its second factor
// afterwards (State), exactly as after a sign-in link.

const (
	// PasswordMinLength is the shortest password, in characters.
	PasswordMinLength = 12
	// PasswordMaxLength is the longest: a bound on what one request may ask Argon2id to read.
	PasswordMaxLength = 256

	// JobPasswordNotice mails a person that a password was set for her account.
	JobPasswordNotice = "auth.password_notice"

	// attemptsKept is how long the failures of an address are remembered after the last one.
	attemptsKept = 24 * time.Hour
)

var (
	// ErrPasswordTooShort means the password has fewer than PasswordMinLength characters.
	ErrPasswordTooShort = errors.New("auth: the password is too short")
	// ErrPasswordTooLong means the password has more than PasswordMaxLength characters.
	ErrPasswordTooLong = errors.New("auth: the password is too long")
	// ErrDemoSession means a demo session asked for something that would change the shared persona.
	ErrDemoSession = errors.New("auth: a demo session cannot do this")
	// ErrPasswordInvalid means the address and the password do not sign in; which one is wrong,
	// and whether an account exists, is never told.
	ErrPasswordInvalid = errors.New("auth: address or password wrong")
)

// LockedError means the address has failed too often: no password is checked for it before Until.
type LockedError struct{ Until time.Time }

func (e *LockedError) Error() string { return "auth: too many failed password sign-ins" }

// lockoutAfter is the progressive lockout of an address after its failures-th failure in a row
// (lernja BruteForceDelay's tiers): every fifth failure locks, for longer each time, so after a
// lock has run out the person has five more tries. Changed from lernja, which locks again on
// every failure beyond the fifth.
func lockoutAfter(failures int) time.Duration {
	switch {
	case failures%5 != 0:
		return 0
	case failures >= 25:
		return 24 * time.Hour
	case failures >= 20:
		return time.Hour
	case failures >= 15:
		return 15 * time.Minute
	case failures >= 10:
		return 5 * time.Minute
	case failures >= 5:
		return time.Minute
	}
	return 0
}

// SetPassword sets (or replaces) the password of the session's account and mails the person
// about it. A full session may do it, and so may a staff session that has no second factor yet
// (the invitation's method step comes before the set-up); a session that still has to enter its
// second factor may not (ErrWrongState), nor may a demo session (ErrDemoSession): its persona is
// shared by every visitor. A new password ends the lockout of the account's address.
func (s *Service) SetPassword(ctx context.Context, id Identity, password string) error {
	if id.State != StateFull && id.State != StateSetupRequired {
		return ErrWrongState
	}
	switch n := utf8.RuneCountInString(password); {
	case n < PasswordMinLength:
		return ErrPasswordTooShort
	case n > PasswordMaxLength:
		return ErrPasswordTooLong
	}
	var method string
	if err := s.pool.QueryRow(ctx, `SELECT method FROM auth_sessions WHERE session_id = $1::uuid`, id.SessionID).Scan(&method); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSession
		}
		return fmt.Errorf("auth: reading the session: %w", err)
	}
	if method == "DEMO" {
		return ErrDemoSession
	}
	hash, err := passwords.Hash(ctx, password, passwords.DefaultParams)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	err = s.withTx(ctx, func(tx dbtx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth_passwords (user_id, hash, set_at) VALUES ($1::uuid, $2, $3)
			ON CONFLICT (user_id) DO UPDATE SET hash = EXCLUDED.hash, set_at = EXCLUDED.set_at`, id.UserID, hash, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM auth_password_attempts WHERE email = $1`, id.Email); err != nil {
			return err
		}
		return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobPasswordNotice, Payload: encodeUserJob(id.UserID)})
	})
	if err != nil {
		return fmt.Errorf("auth: storing the password: %w", err)
	}
	s.wake()
	return nil
}

// PasswordSetAt returns when the account's password was set; ok is false without one.
func PasswordSetAt(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, userID string) (at time.Time, ok bool, err error) {
	err = db.QueryRow(ctx, `SELECT set_at FROM auth_passwords WHERE user_id = $1::uuid`, userID).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}

// SignInWithPassword opens a session for an active account whose address and password match. Every
// answer but a right one is ErrPasswordInvalid or, while the address is locked out, a *LockedError;
// an address without an account (or without a password) costs the same Argon2id computation and
// locks out the same way. A staff session starts in MFA_SETUP_REQUIRED or MFA_REQUIRED (State).
func (s *Service) SignInWithPassword(ctx context.Context, address, password string) (Identity, Tokens, error) {
	email, err := NormalizeEmail(address)
	if err != nil {
		return Identity{}, Tokens{}, err
	}
	now := s.clock.Now()
	// A locked address is refused before any Argon2id work: guessing costs the server nothing.
	var lockedUntil *time.Time
	err = s.pool.QueryRow(ctx, `SELECT locked_until FROM auth_password_attempts WHERE email = $1`, email).Scan(&lockedUntil)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, Tokens{}, fmt.Errorf("auth: reading the attempts: %w", err)
	}
	if lockedUntil != nil && lockedUntil.After(now) {
		return Identity{}, Tokens{}, &LockedError{Until: *lockedUntil}
	}

	var userID, stored string
	err = s.pool.QueryRow(ctx, `
		SELECT u.user_id::text, p.hash FROM users u JOIN auth_passwords p USING (user_id)
		WHERE u.email = $1 AND u.status = 'ACTIVE'`, email).Scan(&userID, &stored)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, Tokens{}, fmt.Errorf("auth: reading the account: %w", err)
	}
	known := err == nil
	check := stored
	if !known || utf8.RuneCountInString(password) > PasswordMaxLength {
		check = passwords.DummyHash
	}
	right, err := passwords.Verify(ctx, check, password)
	if err != nil {
		return Identity{}, Tokens{}, fmt.Errorf("auth: verifying a password: %w", err)
	}
	right = right && known && check == stored

	var id Identity
	var tokens Tokens
	var locked *LockedError
	err = s.withTx(ctx, func(tx dbtx) error {
		// The row of the address is locked for the rest of the transaction: of the attempts that
		// arrive at once, each sees the failures the others recorded.
		var failures int
		var until *time.Time
		err := tx.QueryRow(ctx, `
			SELECT failures, locked_until FROM auth_password_attempts WHERE email = $1 FOR UPDATE`, email).Scan(&failures, &until)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if until != nil && until.After(now) {
			// Locked by attempts that ran at the same time: this one counts for nothing, right or not.
			locked = &LockedError{Until: *until}
			return nil
		}
		if !right {
			// Housekeeping in passing: addresses quiet for a day whose lock has run out.
			if _, err := tx.Exec(ctx, `
				DELETE FROM auth_password_attempts
				WHERE last_failed_at <= $1 AND (locked_until IS NULL OR locked_until <= $2) AND email <> $3`,
				now.Add(-attemptsKept), now, email); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO auth_password_attempts (email, failures, last_failed_at) VALUES ($1, 1, $2)
				ON CONFLICT (email) DO UPDATE SET
					failures = CASE WHEN auth_password_attempts.last_failed_at <= $3 THEN 1 ELSE auth_password_attempts.failures + 1 END,
					last_failed_at = EXCLUDED.last_failed_at
				RETURNING failures`, email, now, now.Add(-attemptsKept)).Scan(&failures); err != nil {
				return err
			}
			if d := lockoutAfter(failures); d > 0 {
				locked = &LockedError{Until: now.Add(d)}
				_, err := tx.Exec(ctx, `UPDATE auth_password_attempts SET locked_until = $2 WHERE email = $1`, email, locked.Until)
				return err
			}
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM auth_password_attempts WHERE email = $1`, email); err != nil {
			return err
		}
		// The account may have been locked or its password replaced since it was read.
		var current string
		if err := tx.QueryRow(ctx, `
			SELECT p.hash FROM users u JOIN auth_passwords p USING (user_id)
			WHERE u.user_id = $1::uuid AND u.status = 'ACTIVE' FOR UPDATE OF p`, userID).Scan(&current); err != nil {
			return err
		}
		if current != stored {
			return errPasswordChanged
		}
		// Onto the current policy, the one moment the password is known (lernja: best effort; a
		// failure here costs nobody the sign-in that has already succeeded).
		if updated, ok, err := passwords.MigrateOnLogin(ctx, stored, password, passwords.DefaultParams); err != nil {
			s.log.Warn("auth: a password could not be moved onto the policy", "class", "rehash")
		} else if ok {
			if _, err := tx.Exec(ctx, `UPDATE auth_passwords SET hash = $2 WHERE user_id = $1::uuid`, userID, updated); err != nil {
				return err
			}
		}
		var sessionID string
		if tokens, sessionID, err = openSession(ctx, tx, now, userID, "PASSWORD"); err != nil {
			return err
		}
		id, err = scanSessionIdentity(tx.QueryRow(ctx, `
			SELECT `+sessionIdentityColumns+` FROM auth_sessions s JOIN users u USING (user_id) WHERE s.session_id = $1::uuid`, sessionID))
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, errPasswordChanged):
		return Identity{}, Tokens{}, ErrPasswordInvalid
	case err != nil:
		return Identity{}, Tokens{}, fmt.Errorf("auth: signing in with a password: %w", err)
	case locked != nil:
		return Identity{}, Tokens{}, locked
	case !right:
		return Identity{}, Tokens{}, ErrPasswordInvalid
	}
	return id, tokens, nil
}

var errPasswordChanged = errors.New("auth: the password changed during the sign-in")

// The payload of JobPasswordNotice in Protobuf wire format: message PasswordNoticeJob { string
// user_id = 1; }. It holds no address and never the password.
const userJobID protowire.Number = 1

func encodeUserJob(userID string) []byte {
	return protowire.AppendString(protowire.AppendTag(nil, userJobID, protowire.BytesType), userID)
}

func decodeUserJob(payload []byte) (string, error) {
	userID := ""
	for len(payload) > 0 {
		number, kind, n := protowire.ConsumeTag(payload)
		if n < 0 {
			return "", protowire.ParseError(n)
		}
		payload = payload[n:]
		if number == userJobID && kind == protowire.BytesType {
			value, n := protowire.ConsumeString(payload)
			if n < 0 {
				return "", protowire.ParseError(n)
			}
			userID, payload = value, payload[n:]
			continue
		}
		n = protowire.ConsumeFieldValue(number, kind, payload)
		if n < 0 {
			return "", protowire.ParseError(n)
		}
		payload = payload[n:]
	}
	if userID == "" {
		return "", errors.New("auth: the job names no account")
	}
	return userID, nil
}

// sendPasswordNotice is the handler of JobPasswordNotice: the email that tells the person about
// her new sign-in method, in her language, with what to do if it was not her.
func (s *Service) sendPasswordNotice(ctx context.Context, job jobs.Job) error {
	userID, err := decodeUserJob(job.Payload)
	if err != nil {
		s.log.Error("auth: a password notice job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale string
	err = s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale FROM users WHERE user_id = $1::uuid`, userID).
		Scan(&email, &firstName, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the account is gone
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	l := i18n.Parse(locale)
	params := map[string]string{"first_name": firstName, "school": school.ShortName, "link": s.baseURL + "/login"}
	return s.mailer.Send(ctx, notify.Message{
		To:      []string{email},
		Subject: i18n.T(l, i18n.MailPasswordSetSubject, params),
		Text:    i18n.T(l, i18n.MailPasswordSetBody, params),
	})
}
