package auth

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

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

// RecentSignIn is how old a session may be to change an existing password without typing the
// current one: as long as a step-up counts (AUTH-AND-SECURITY §1, second factor ≤ 10 min).
const RecentSignIn = 10 * time.Minute

// SetPassword sets (or replaces) the password of the session's account and mails the person
// about it. A full session may do it, and so may a staff session that has no second factor yet
// (the invitation's method step comes before the set-up); a session that still has to enter its
// second factor may not (ErrWrongState), nor may a demo session (ErrDemoSession): its persona is
// shared by every visitor. A new password ends the lockout of the account's address.
//
// Replacing an existing password needs proof that the person is at the keyboard: the current
// password (checked like a sign-in, counted in the same lockout), or a session opened within
// RecentSignIn; else ErrCurrentPasswordRequired. A stolen older session cannot take the account
// over. A first password from a full session needs a session opened within RecentSignIn, else
// ErrSignInAgain. After a change, every other session of the account ends (its tickets go with it, and
// OnSessionEnd closes its sockets with 1008).
func (s *Service) SetPassword(ctx context.Context, id Identity, password, current string) error {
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
	var opened time.Time
	if err := s.pool.QueryRow(ctx, `SELECT method, created_at FROM auth_sessions WHERE session_id = $1::uuid`, id.SessionID).Scan(&method, &opened); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSession
		}
		return fmt.Errorf("auth: reading the session: %w", err)
	}
	if method == "DEMO" {
		return ErrDemoSession
	}
	now := s.clock.Now()
	existing, _, err := storedPassword(ctx, s.pool, id.UserID)
	if err != nil {
		return err
	}
	switch {
	case existing != "" && current != "":
		if err := s.checkCurrent(ctx, id.Email, existing, current, now); err != nil {
			return err
		}
	case existing != "" && opened.Before(now.Add(-RecentSignIn)):
		return ErrCurrentPasswordRequired
	case existing == "" && id.State == StateFull && opened.Before(now.Add(-RecentSignIn)):
		// A first password from an older full session: a stolen one would gain a password, and
		// with it the proof that sets up a second factor (provePresence). A set-up session is
		// exempt: it can do nothing else.
		return ErrSignInAgain
	}
	hash, err := passwords.Hash(ctx, password, passwords.DefaultParams)
	if err != nil {
		return err
	}
	ended, err := s.storePassword(ctx, id, hash, existing, current != "", now)
	if err != nil {
		return err
	}
	for _, sessionID := range ended {
		s.sessionEnded(sessionID)
	}
	s.wake()
	return nil
}

// storePassword writes the new hash in one transaction and returns the sessions a change ended.
// When the current password was typed (checked), the attempts row of the address is read again
// under FOR UPDATE: if wrong guesses that ran at the same time locked the address meanwhile, the
// right one that was verified before the lock counts for nothing (a *LockedError), as in a
// sign-in. A replaced password is written only over the hash that was there before (existing):
// otherwise someone changed it meanwhile and the proof is stale (ErrPasswordInvalid).
func (s *Service) storePassword(ctx context.Context, id Identity, hash, existing string, checked bool, now time.Time) ([]string, error) {
	var ended []string
	var locked *LockedError
	err := s.withTx(ctx, func(tx dbtx) error {
		// The lock order (lockAccount): the address's attempts row, then the account, then the password.
		// The row is read whether or not the current password was typed; without a row nothing is locked.
		var until *time.Time
		err := tx.QueryRow(ctx, `SELECT locked_until FROM auth_password_attempts WHERE email = $1 FOR UPDATE`, id.Email).Scan(&until)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := lockAccount(ctx, tx, id.UserID); err != nil {
			return err
		}
		if checked && until != nil && until.After(now) {
			locked = &LockedError{Until: *until}
			return errLockedMeanwhile
		}
		if existing != "" {
			var stored string
			err := tx.QueryRow(ctx, `SELECT hash FROM auth_passwords WHERE user_id = $1::uuid FOR UPDATE`, id.UserID).Scan(&stored)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if stored != existing {
				return errPasswordChanged
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth_passwords (user_id, hash, set_at) VALUES ($1::uuid, $2, $3)
			ON CONFLICT (user_id) DO UPDATE SET hash = EXCLUDED.hash, set_at = EXCLUDED.set_at`, id.UserID, hash, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM auth_password_attempts WHERE email = $1`, id.Email); err != nil {
			return err
		}
		if existing != "" {
			// A changed password ends the account's other sessions; their tickets go with them.
			if err := tx.QueryRow(ctx, `
				WITH gone AS (
					DELETE FROM auth_sessions WHERE user_id = $1::uuid AND session_id <> $2::uuid RETURNING session_id)
				SELECT coalesce(array_agg(session_id::text), '{}') FROM gone`,
				id.UserID, id.SessionID).Scan(&ended); err != nil {
				return err
			}
		}
		return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobPasswordNotice, Payload: encodeUserJob(id.UserID)})
	})
	switch {
	case errors.Is(err, errLockedMeanwhile):
		return nil, locked
	case errors.Is(err, errPasswordChanged):
		return nil, ErrPasswordInvalid
	case err != nil:
		return nil, fmt.Errorf("auth: storing the password: %w", err)
	}
	return ended, nil
}

// errLockedMeanwhile rolls back a password change whose address was locked out after its current
// password was verified.
var errLockedMeanwhile = errors.New("auth: the address was locked out meanwhile")

// ErrCurrentPasswordRequired means an existing password may only be replaced with the current one
// typed, or from a session opened within RecentSignIn.
var ErrCurrentPasswordRequired = errors.New("auth: the current password is required")

// ErrSignInAgain means a first password may only be set from a session opened within
// RecentSignIn (or a staff session that sets up its sign-in): she signs in again first.
var ErrSignInAgain = errors.New("auth: sign in again to set a password")

// checkCurrent verifies the current password typed to replace it, as a sign-in does: refused at
// once while the address is locked out, and a wrong one counts as a failure of the address.
func (s *Service) checkCurrent(ctx context.Context, email, stored, current string, now time.Time) error {
	if locked, err := s.lockedOut(ctx, email, now); err != nil || locked != nil {
		if err != nil {
			return err
		}
		return locked
	}
	right := false
	if utf8.RuneCountInString(current) <= PasswordMaxLength {
		ok, err := passwords.Verify(ctx, stored, current)
		if err != nil {
			return err
		}
		right = ok
	}
	if right {
		return nil
	}
	var locked *LockedError
	err := s.withTx(ctx, func(tx dbtx) error {
		var err error
		locked, err = recordFailure(ctx, tx, email, now)
		return err
	})
	if err != nil {
		return fmt.Errorf("auth: recording a failed password: %w", err)
	}
	if locked != nil {
		return locked
	}
	return ErrPasswordInvalid
}

// storedPassword reads the account's PHC string; "" without a password.
func storedPassword(ctx context.Context, db dbtx, userID string) (hash string, setAt time.Time, err error) {
	err = db.QueryRow(ctx, `SELECT hash, set_at FROM auth_passwords WHERE user_id = $1::uuid`, userID).Scan(&hash, &setAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("auth: reading the password: %w", err)
	}
	return hash, setAt, nil
}

// lockedOut returns the lock of an address that is locked out at now, or nil.
func (s *Service) lockedOut(ctx context.Context, email string, now time.Time) (*LockedError, error) {
	var until *time.Time
	err := s.pool.QueryRow(ctx, `SELECT locked_until FROM auth_password_attempts WHERE email = $1`, email).Scan(&until)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("auth: reading the attempts: %w", err)
	}
	if until != nil && until.After(now) {
		return &LockedError{Until: *until}, nil
	}
	return nil, nil
}

// quietSince is the SQL of when an attempts row last did anything: its last failure, or the end of
// its lock when that is later. A day after it, the row is forgotten.
const quietSince = `GREATEST(auth_password_attempts.last_failed_at, COALESCE(auth_password_attempts.locked_until, auth_password_attempts.last_failed_at))`

// recordFailure counts a failed password of an address in tx and locks it on every fifth failure;
// it returns the lock it set. A count quiet for attemptsKept (after its last failure or the end of
// its lock, whichever is later) starts anew; such rows of other addresses are cleared in passing.
func recordFailure(ctx context.Context, tx dbtx, email string, now time.Time) (*LockedError, error) {
	cutoff := now.Add(-attemptsKept)
	// Rows of other addresses that another transaction holds are left to it (SKIP LOCKED): two failures
	// of different addresses sweeping each other's rows could otherwise wait on one another.
	if _, err := tx.Exec(ctx, `
		DELETE FROM auth_password_attempts WHERE email IN (
			SELECT email FROM auth_password_attempts WHERE `+quietSince+` <= $1 AND email <> $2 FOR UPDATE SKIP LOCKED)`, cutoff, email); err != nil {
		return nil, err
	}
	var failures int
	if err := tx.QueryRow(ctx, `
		INSERT INTO auth_password_attempts (email, failures, last_failed_at) VALUES ($1, 1, $2)
		ON CONFLICT (email) DO UPDATE SET
			failures = CASE WHEN `+quietSince+` <= $3 THEN 1 ELSE auth_password_attempts.failures + 1 END,
			last_failed_at = EXCLUDED.last_failed_at
		RETURNING failures`, email, now, cutoff).Scan(&failures); err != nil {
		return nil, err
	}
	d := lockoutAfter(failures)
	if d == 0 {
		return nil, nil
	}
	locked := &LockedError{Until: now.Add(d)}
	_, err := tx.Exec(ctx, `UPDATE auth_password_attempts SET locked_until = $2 WHERE email = $1`, email, locked.Until)
	return locked, err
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
	if locked, err := s.lockedOut(ctx, email, now); err != nil || locked != nil {
		if err != nil {
			return Identity{}, Tokens{}, err
		}
		return Identity{}, Tokens{}, locked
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
	// Onto the current policy, the one moment the password is known, hashed before the transaction
	// so no row lock waits for Argon2id (lernja: best effort; a failure here costs nobody the
	// sign-in). The transaction writes it only if the stored hash is still the one verified.
	migrated := ""
	if right {
		if updated, ok, err := passwords.MigrateOnLogin(ctx, stored, password, passwords.DefaultParams); err != nil {
			s.log.Warn("auth: a password could not be moved onto the policy", "class", "rehash")
		} else if ok {
			migrated = updated
		}
	}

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
			locked, err = recordFailure(ctx, tx, email, now)
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM auth_password_attempts WHERE email = $1`, email); err != nil {
			return err
		}
		// The account may have been locked or its password replaced since it was read. The account's
		// row comes before the password's (lockAccount).
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		var current string
		if err := tx.QueryRow(ctx, `
			SELECT p.hash FROM users u JOIN auth_passwords p USING (user_id)
			WHERE u.user_id = $1::uuid AND u.status = 'ACTIVE' FOR UPDATE OF p`, userID).Scan(&current); err != nil {
			return err
		}
		if current != stored {
			return errPasswordChanged
		}
		if migrated != "" {
			// Compare and swap: only over the hash that was verified.
			if _, err := tx.Exec(ctx, `UPDATE auth_passwords SET hash = $3 WHERE user_id = $1::uuid AND hash = $2`, userID, stored, migrated); err != nil {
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

// sendPasswordNotice is the handler of JobPasswordNotice: the email that tells the person about
// her new sign-in method, in her language, with what to do if it was not her.
func (s *Service) sendPasswordNotice(ctx context.Context, job jobs.Job) error {
	return s.sendMethodNotice(ctx, job, i18n.MailPasswordSetSubject, i18n.MailPasswordSetBody)
}

// sendFactorNotice is the handler of JobFactorNotice: the email that a second factor was added to
// the account, with what to do if it was not her (UJ-11.S12).
func (s *Service) sendFactorNotice(ctx context.Context, job jobs.Job) error {
	return s.sendMethodNotice(ctx, job, i18n.MailFactorAddedSubject, i18n.MailFactorAddedBody)
}

// sendPasskeyAdded and sendPasskeyRemoved are the handlers of JobPasskeyAdded and JobPasskeyRemoved: the emails that a
// passkey was added to the account or removed from it, with what to do if it was not her (UJ-11.S18).
func (s *Service) sendPasskeyAdded(ctx context.Context, job jobs.Job) error {
	return s.sendMethodNotice(ctx, job, i18n.MailPasskeyAddedSubject, i18n.MailPasskeyAddedBody)
}

func (s *Service) sendPasskeyRemoved(ctx context.Context, job jobs.Job) error {
	return s.sendMethodNotice(ctx, job, i18n.MailPasskeyRemovedSubject, i18n.MailPasskeyRemovedBody)
}

// sendMethodNotice mails the person of a user job the email of a new sign-in method in her language.
func (s *Service) sendMethodNotice(ctx context.Context, job jobs.Job, subject, body i18n.Key) error {
	userID, _, err := decodeUserJob(job.Payload)
	if err != nil {
		s.log.Error("auth: a sign-in method notice job cannot be read", "class", "payload")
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
		Subject: i18n.T(l, subject, params),
		Text:    i18n.T(l, body, params),
	})
}
