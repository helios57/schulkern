package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/alerts"
	"github.com/helios57/schulkern/backend/internal/core/auth/passwords"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/qr"
)

// The second factor of staff (REQ-TECH-SEC-002, UJ-01.S3, S8–S10, E5, E9): TOTP with 10 single-use
// recovery codes. Ported in parts from lernja-identity/internal/handlers/{totp,recovery}.go: a
// pending set-up that a first correct code activates, codes hashed with Argon2id, a recovery code
// that is used up in the transaction that accepts it. Changed: every instant comes from the
// injected clock, the secret is sealed with internal/crypto and bound to its user (AAD), the replay
// guard is last_used_totp_step, and the step counts on the session (second_factor_at), not on a
// separate MFA token.

// State is how far a session has come.
type State string

const (
	// StateFull is a session that may do everything its roles allow.
	StateFull State = "FULL"
	// StateSetupRequired is a staff session of an account without a second factor: it may only
	// set one up (UJ-01.S3).
	StateSetupRequired State = "MFA_SETUP_REQUIRED"
	// StateRequired is a staff session that has not yet entered its second factor (UJ-01.S9).
	StateRequired State = "MFA_REQUIRED"
)

// stateOf decides the state: staff need a second factor on every personal session
// (AUTH-AND-SECURITY §1); for guardians and students it is optional, and once they have set up the
// authenticator app their sign-in asks for it too (UJ-11.S12).
func stateOf(roles authz.Role, passed, hasFactor bool) State {
	switch {
	case passed:
		return StateFull
	case hasFactor:
		return StateRequired
	case roles.Staff():
		return StateSetupRequired
	default:
		return StateFull
	}
}

// canSetUp reports whether a session may set up a second factor: a staff session that must
// (MFA_SETUP_REQUIRED), or a full personal session of an account without the authenticator app: a
// guardian or student, who may (UJ-11.S12), or a staff member whose factor is a passkey. A demo
// session never does: its visitors share the persona's account.
func canSetUp(id Identity) bool {
	if id.State == StateSetupRequired {
		return !id.Recovering || id.Recovered
	}
	return id.State == StateFull && !id.HasTOTP && !id.Demo
}

// provePresence is the proof a full session gives before it sets up a second factor: a session
// opened within RecentSignIn, or the current password (checked like a sign-in, counted in the same
// lockout), as for replacing a password (AUTH-AND-SECURITY §1). Without it a stolen older session
// could add a factor and lock the person out of her own account. An older session without a
// password (or without one typed) gets ErrWrongState: she signs in again. A password counts only
// when it was set before the session opened: one the session set itself proves nothing. A staff
// session in MFA_SETUP_REQUIRED needs no proof: it can do nothing else.
//
// An account that owes a second factor proves itself with that factor (ErrStepUpRequired when it is
// older than StepUpWindow), never with the password: one factor alone adds no other.
//
// checked reports that the proof was the password: the caller then reads the lock of the address
// again, under FOR UPDATE, in the transaction that answers (lockedMeanwhile), so guesses that ran
// at the same time and locked it make a right password count for nothing.
func (s *Service) provePresence(ctx context.Context, id Identity, current string) (checked bool, err error) {
	if id.State != StateFull {
		return false, nil
	}
	if id.HasFactor {
		return false, StepUp(ctx, s.pool, id.SessionID, s.clock.Now())
	}
	var opened time.Time
	err = s.pool.QueryRow(ctx, `SELECT created_at FROM auth_sessions WHERE session_id = $1::uuid`, id.SessionID).Scan(&opened)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNoSession
	}
	if err != nil {
		return false, fmt.Errorf("auth: reading the session: %w", err)
	}
	now := s.clock.Now()
	if !opened.Before(now.Add(-RecentSignIn)) {
		return false, nil
	}
	if current == "" {
		return false, ErrWrongState
	}
	existing, setAt, err := storedPassword(ctx, s.pool, id.UserID)
	if err != nil {
		return false, err
	}
	if existing == "" || !setAt.Before(opened) {
		return false, ErrWrongState
	}
	if err := s.checkCurrent(ctx, id.Email, existing, current, now); err != nil {
		return false, err
	}
	if s.afterPresence != nil {
		s.afterPresence()
	}
	return true, nil
}

// lockedMeanwhile reads the lock of an address in tx, under FOR UPDATE: the lock that attempts at
// the same time set after its password was verified, or nil.
func lockedMeanwhile(ctx context.Context, tx dbtx, email string, now time.Time) (*LockedError, error) {
	var until *time.Time
	err := tx.QueryRow(ctx, `SELECT locked_until FROM auth_password_attempts WHERE email = $1 FOR UPDATE`, email).Scan(&until)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if until != nil && until.After(now) {
		return &LockedError{Until: *until}, nil
	}
	return nil, nil
}

// canEnterCode reports whether a session may enter its code: at sign-in (MFA_REQUIRED), or as the
// step-up of a full session whose account has a second factor (REQ-TECH-SEC-010, UJ-11.S2).
func canEnterCode(id Identity) bool {
	return id.State == StateRequired || (id.State == StateFull && id.HasFactor)
}

// RecoveryCodes is how many recovery codes a set-up hands out.
const RecoveryCodes = 10

// JobFactorNotice mails a guardian or student that a second factor was added to her account.
const JobFactorNotice = "auth.factor_notice"

var (
	// ErrSecondFactorRequired means the session must first set up or enter its second factor.
	ErrSecondFactorRequired = errors.New("auth: the session needs its second factor first")
	// ErrWrongState means the step does not fit the session (a set-up for a session that is
	// already full, a code for a session without a second factor).
	ErrWrongState = errors.New("auth: this step does not fit the session")
	// ErrCodeInvalid means the code is wrong, too old or already used. Which of these is not told.
	ErrCodeInvalid = errors.New("auth: the code is wrong or already used")
	// ErrNoFieldKeys means the installation has no SCHULKERN_FIELD_KEYS.
	ErrNoFieldKeys = errors.New("auth: no field keys are configured (SCHULKERN_FIELD_KEYS)")
)

// totpField is the name of the field in the AAD of a TOTP secret: user_id ":" "totp_secret".
const totpField = "totp_secret"

// Sealed is the column of the TOTP secrets (`schulkern rotate-keys`), SealedNext that of a new one beside a secret that was given up.
var (
	Sealed     = sealed.Column{Table: "auth_totp", ID: "user_id", Column: "secret", Field: totpField}
	SealedNext = sealed.Column{Table: "auth_totp", ID: "user_id", Column: "next_secret", Field: totpField}
)

// Setup is what the set-up page shows (board Totp, "Einrichten").
type Setup struct {
	// Secret is the secret in Base32, in groups of four for typing it by hand.
	Secret string
	// Issuer is the school's name, as the authenticator app lists the account.
	Issuer string
	// Account is the address the app lists the account under.
	Account string
	// URI is the otpauth address the QR code holds.
	URI string
}

// QRCode is the set-up code as an SVG image: the otpauth address of the setup, server-rendered
// (REQ-TECH-SEC-001).
func (s Setup) QRCode() (string, error) {
	code, err := qr.Encode(s.URI, qr.M)
	if err != nil {
		return "", err
	}
	return code.SVG(), nil
}

// BeginTOTP returns the pending set-up of the session's account, creating it with a new secret
// when there is none. While it is pending, every call returns the same secret: a reload of the
// page shows the QR code the app may already have scanned. A full session proves presence first
// (provePresence, current is the typed password or "").
func (s *Service) BeginTOTP(ctx context.Context, id Identity, current string) (Setup, error) {
	if !canSetUp(id) {
		return Setup{}, ErrWrongState
	}
	if s.keys == nil {
		return Setup{}, ErrNoFieldKeys
	}
	checked, err := s.provePresence(ctx, id, current)
	if err != nil {
		return Setup{}, err
	}
	now := s.clock.Now()
	var locked *LockedError
	err = s.withTx(ctx, func(tx dbtx) error {
		if checked {
			l, err := lockedMeanwhile(ctx, tx, id.Email, now)
			if err != nil {
				return err
			}
			if l != nil {
				locked = l
				return errLockedMeanwhile
			}
		}
		// What the session is now: one that a recovery ended meanwhile leaves no secret behind.
		held, err := lockedIdentity(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if !canSetUp(held) || held.State != id.State {
			return ErrWrongState
		}
		sealed, err := s.keys.Seal(newTOTPSecret(), crypto.AAD(id.UserID, totpField))
		if err != nil {
			return err
		}
		// Of two first calls at once, one inserts; both read the row that won. A secret that the operator gave up is replaced when it was pending. An active
		// one stays owed, with the new secret beside it, until ActivateTOTP: a set-up that is only looked at never leaves the account without a factor.
		_, err = tx.Exec(ctx, `
			INSERT INTO auth_totp (user_id, secret, created_at) VALUES ($1::uuid, $2, $3)
			ON CONFLICT (user_id) DO UPDATE SET
				secret = CASE WHEN auth_totp.confirmed_at IS NULL THEN EXCLUDED.secret ELSE auth_totp.secret END,
				next_secret = CASE WHEN auth_totp.confirmed_at IS NOT NULL THEN EXCLUDED.secret END
			WHERE substr(auth_totp.secret, 1, 2) = '\x0000' AND (auth_totp.next_secret IS NULL OR substr(auth_totp.next_secret, 1, 2) = '\x0000')`,
			id.UserID, sealed, now)
		return err
	})
	if errors.Is(err, errLockedMeanwhile) {
		return Setup{}, locked
	}
	if errors.Is(err, ErrNoSession) || errors.Is(err, ErrWrongState) {
		return Setup{}, err
	}
	if err != nil {
		return Setup{}, fmt.Errorf("auth: storing the TOTP secret: %w", err)
	}
	return s.pendingSetup(ctx, id)
}

// PendingSetup returns the set-up BeginTOTP began, without creating one (the QR code image). A
// full session shows it only within RecentSignIn of its sign-in: an older one types the secret.
func (s *Service) PendingSetup(ctx context.Context, id Identity) (Setup, error) {
	if !canSetUp(id) {
		return Setup{}, ErrWrongState
	}
	if s.keys == nil {
		return Setup{}, ErrNoFieldKeys
	}
	if _, err := s.provePresence(ctx, id, ""); err != nil {
		return Setup{}, err
	}
	return s.pendingSetup(ctx, id)
}

func (s *Service) pendingSetup(ctx context.Context, id Identity) (Setup, error) {
	secret, _, err := s.readSecret(ctx, s.pool, id.UserID, false)
	if errors.Is(err, pgx.ErrNoRows) {
		return Setup{}, ErrWrongState
	}
	if err != nil {
		return Setup{}, s.alarm(ctx, err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return Setup{}, fmt.Errorf("auth: reading the school: %w", err)
	}
	return Setup{Secret: groupSecret(secret), Issuer: school.Name, Account: id.Email, URI: otpauthURI(school.Name, id.Email, secret)}, nil
}

// readSecret opens the TOTP secret of a user: the pending one (confirmed false) or the active one.
func (s *Service) readSecret(ctx context.Context, db dbtx, userID string, confirmed bool) (secret []byte, lastUsed int64, err error) {
	var sealed []byte
	err = db.QueryRow(ctx, `
		SELECT CASE WHEN $2 THEN secret ELSE coalesce(next_secret, secret) END, last_used_totp_step FROM auth_totp
		WHERE user_id = $1::uuid AND CASE WHEN $2 THEN confirmed_at IS NOT NULL ELSE confirmed_at IS NULL OR next_secret IS NOT NULL END`, userID, confirmed).
		Scan(&sealed, &lastUsed)
	if err != nil {
		return nil, 0, err
	}
	secret, err = s.keys.Open(sealed, crypto.AAD(userID, totpField))
	if err != nil {
		return nil, 0, unopened{err}
	}
	return secret, lastUsed, nil
}

// unopened is the failure of a secret that is stored and does not open.
type unopened struct{ error }

func (e unopened) Unwrap() error { return e.error }

// alarm tells the operator about a secret that does not open: a key that is missing or a row that was moved. The caller has ended her transaction before, so that the alarm
// stays when it is rolled back and needs no second connection beside it. It returns err as it is.
func (s *Service) alarm(ctx context.Context, err error) error {
	var x unopened
	if !errors.As(err, &x) || errors.Is(err, crypto.ErrGivenUp) {
		return err
	}
	s.log.Error("auth: a TOTP secret does not open with the field keys", "class", "crypto")
	a := alerts.Alarm{Kind: alerts.AADFailure, Episode: "totp", Detail: Sealed.Name()}
	if errors.Is(err, crypto.ErrKeyUnavailable) {
		a.Kind = alerts.KeyUnavailable
	}
	if raised := alerts.Raise(ctx, s.pool, s.clock.Now(), a); raised != nil {
		s.log.Error("auth: the alarm about it was not raised", "class", "database")
	}
	return err
}

// ActivateTOTP checks the first code of a pending set-up. When it is right, the second factor is
// active, the session is full, and the 10 recovery codes are returned: this is the only time
// they exist in clear (UJ-01.S8). A full session proves presence first (provePresence), and its
// activation queues the email that a sign-in method was added (JobFactorNotice, UJ-11.S12).
func (s *Service) ActivateTOTP(ctx context.Context, id Identity, code, current string) ([]string, error) {
	if !canSetUp(id) {
		return nil, ErrWrongState
	}
	if s.keys == nil {
		return nil, ErrNoFieldKeys
	}
	checked, err := s.provePresence(ctx, id, current)
	if err != nil {
		return nil, err
	}
	secret, _, err := s.readSecret(ctx, s.pool, id.UserID, false)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrWrongState
	}
	if err != nil {
		return nil, s.alarm(ctx, err)
	}
	now := s.clock.Now()
	step, ok := matchTOTP(secret, strings.TrimSpace(code), now, 0)
	if !ok {
		return nil, ErrCodeInvalid
	}
	codes, hashes, err := newRecoveryCodes(ctx)
	if err != nil {
		return nil, err
	}
	var locked *LockedError
	var others []string
	err = s.withTx(ctx, func(tx dbtx) error {
		if checked {
			l, err := lockedMeanwhile(ctx, tx, id.Email, now)
			if err != nil {
				return err
			}
			if l != nil {
				locked = l
				return errLockedMeanwhile
			}
		}
		// The account's row first: a ticket being issued for one of its sessions holds it FOR SHARE
		// (Tickets.Issue), so that ticket is either committed before the deletion below or refused
		// after this commit.
		// What the session is now, not when the request came: one that had to set up a factor owes the
		// passkey another session added meanwhile (passkey.go), and activates none of its own.
		held, err := lockedIdentity(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if held.State != id.State {
			return ErrWrongState
		}
		tag, err := tx.Exec(ctx, `
			UPDATE auth_totp SET secret = coalesce(next_secret, secret), next_secret = NULL, confirmed_at = $2, last_used_totp_step = $3
			WHERE user_id = $1::uuid AND (confirmed_at IS NULL OR next_secret IS NOT NULL)`, id.UserID, now, step)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrCodeInvalid // activated meanwhile by another request
		}
		if err := storeRecoveryCodes(ctx, tx, id.UserID, hashes, now); err != nil {
			return err
		}
		if err := factorSetUp(ctx, tx, id.UserID); err != nil {
			return err
		}
		if id.State == StateFull {
			if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobFactorNotice, Payload: encodeUserJob(id.UserID)}); err != nil {
				return err
			}
		}
		// This session passes (a session row), then the account's other sessions are MFA_REQUIRED from
		// now on: their tickets go (the last step of the lock order), and their open sockets close with
		// 1008 after the commit (AGENTS.md §5 Transport); they sign in again.
		session, err := passSession(ctx, tx, id.SessionID, now)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			WITH gone AS (
				DELETE FROM auth_ws_tickets t USING auth_sessions s
				WHERE t.session_id = s.session_id AND s.user_id = $1::uuid AND s.session_id <> $2::uuid)
			SELECT coalesce(array_agg(session_id::text), '{}') FROM auth_sessions
			WHERE user_id = $1::uuid AND session_id <> $2::uuid`, id.UserID, session).Scan(&others)
	})
	if errors.Is(err, errLockedMeanwhile) {
		return nil, locked
	}
	if err != nil {
		return nil, err
	}
	for _, other := range others {
		s.sessionEnded(other) // closes the sockets; the session itself stays
	}
	if id.State == StateFull {
		s.wake()
	}
	return codes, nil
}

// VerifyTOTP checks the code of a session in StateRequired. A right code that is not older than
// the last one used makes the session full; the same code a second time is refused (UJ-01.E5).
func (s *Service) VerifyTOTP(ctx context.Context, id Identity, code string) error {
	if !canEnterCode(id) {
		return ErrWrongState
	}
	if s.keys == nil {
		return ErrNoFieldKeys
	}
	now := s.clock.Now()
	return s.alarm(ctx, s.withTx(ctx, func(tx dbtx) error {
		if err := lockAccount(ctx, tx, id.UserID); err != nil {
			return err
		}
		secret, lastUsed, err := s.readSecret(ctx, tx, id.UserID, true)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrWrongState
		}
		if errors.Is(err, crypto.ErrGivenUp) {
			return ErrCodeInvalid // no code fits any more: she takes a recovery code
		}
		if err != nil {
			return err
		}
		step, ok := matchTOTP(secret, strings.TrimSpace(code), now, lastUsed)
		if !ok {
			return ErrCodeInvalid
		}
		// Of two requests with the same code, only the first moves the step on.
		tag, err := tx.Exec(ctx, `
			UPDATE auth_totp SET last_used_totp_step = $2
			WHERE user_id = $1::uuid AND confirmed_at IS NOT NULL AND last_used_totp_step < $2`, id.UserID, step)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrCodeInvalid
		}
		_, err = passSession(ctx, tx, id.SessionID, now)
		return err
	}))
}

// UseRecoveryCode accepts one of the unused recovery codes of a session in StateRequired in place
// of the TOTP code and uses it up (UJ-01.S10).
func (s *Service) UseRecoveryCode(ctx context.Context, id Identity, code string) error {
	if !canEnterCode(id) {
		return ErrWrongState
	}
	typed := normalizeRecoveryCode(code)
	if len(typed) != recoveryCodeLength {
		return ErrCodeInvalid
	}
	rows, err := s.pool.Query(ctx, `
		SELECT code_id::text, code_hash FROM auth_recovery_codes WHERE user_id = $1::uuid AND used_at IS NULL`, id.UserID)
	if err != nil {
		return fmt.Errorf("auth: reading recovery codes: %w", err)
	}
	type stored struct{ id, hash string }
	unused, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (stored, error) {
		var c stored
		return c, r.Scan(&c.id, &c.hash)
	})
	if err != nil {
		return fmt.Errorf("auth: reading recovery codes: %w", err)
	}
	// At most 10 Argon2id computations, as one batch in the semaphore's slots (passwords.VerifyAny):
	// in parallel as far as the free slots allow, and none more once one matched.
	hashes := make([]string, len(unused))
	for i, c := range unused {
		hashes[i] = c.hash
	}
	found, err := passwords.VerifyAny(ctx, hashes, typed)
	if err != nil {
		return err
	}
	if found < 0 {
		return ErrCodeInvalid
	}
	matched := unused[found].id
	now := s.clock.Now()
	return s.withTx(ctx, func(tx dbtx) error {
		if err := lockAccount(ctx, tx, id.UserID); err != nil {
			return err
		}
		// Of two requests with the same code, only the first uses it up.
		tag, err := tx.Exec(ctx, `
			UPDATE auth_recovery_codes SET used_at = $2 WHERE code_id = $1::uuid AND used_at IS NULL`, matched, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrCodeInvalid
		}
		_, err = passSession(ctx, tx, id.SessionID, now)
		return err
	})
}

// storeRecoveryCodes replaces the account's recovery codes.
func storeRecoveryCodes(ctx context.Context, tx dbtx, userID string, hashes []string, now time.Time) error {
	if _, err := tx.Exec(ctx, `DELETE FROM auth_recovery_codes WHERE user_id = $1::uuid`, userID); err != nil {
		return err
	}
	for _, hash := range hashes {
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth_recovery_codes (user_id, code_hash, created_at) VALUES ($1::uuid, $2, $3)`, userID, hash, now); err != nil {
			return err
		}
	}
	return nil
}

// passSession marks a session as having passed its second factor at now: it is full from here
// on, and the instant is what a later step-up compares with (REQ-TECH-SEC-010). When she was signed in in this browser already, that session
// is renewed with it (OneSession), at the first factor only: a step-up later joins nothing. It returns the ID of the session that is full now. The account is locked.
func passSession(ctx context.Context, tx dbtx, sessionID string, now time.Time) (string, error) {
	var former string
	err := tx.QueryRow(ctx, `UPDATE auth_sessions s SET second_factor_at = $2 WHERE s.session_id = $1::uuid
		RETURNING coalesce((SELECT f.session_id::text FROM auth_sessions f WHERE old.second_factor_at IS NULL AND f.session_id = s.former_session_id AND f.user_id = s.user_id AND f.refresh_expires_at > $2), '')`,
		sessionID, now).Scan(&former)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", ErrNoSession
	case err != nil || former == "":
		return sessionID, err
	}
	return former, renewSession(ctx, tx, former, sessionID)
}

// Recovery codes: 8 characters of Crockford's Base32 (no I, L, O, U; a typed O counts as 0, an
// I or L as 1), shown as XXXX-XXXX: 40 bits each, single use, rate-limited per account, hashed
// with Argon2id.
const (
	recoveryAlphabet   = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	recoveryCodeLength = 8
)

// normalizeRecoveryCode is a typed code as it is compared: upper case, without spaces and dashes,
// the look-alikes read as Crockford does.
func normalizeRecoveryCode(code string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-':
			return -1
		case 'O':
			return '0'
		case 'I', 'L':
			return '1'
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(code)))
}

// newRecoveryCodes returns RecoveryCodes fresh codes and their hashes, each with Argon2id under the
// policy and a salt of its own. They are hashed as one batch (passwords.HashAll): it waits for a
// slot like any computation, then keeps the slots it got until all ten are done, in parallel as far
// as the free slots allow. Hashed one by one, the last codes would wait for the slots the first ones
// hold and could get ErrBusy from their own set-up.
func newRecoveryCodes(ctx context.Context) (codes, hashes []string, err error) {
	codes = make([]string, RecoveryCodes)
	normalized := make([]string, RecoveryCodes)
	for i := range codes {
		var raw [recoveryCodeLength]byte
		if _, err := rand.Read(raw[:]); err != nil {
			panic("auth: crypto/rand: " + err.Error())
		}
		for j, b := range raw {
			raw[j] = recoveryAlphabet[b%32]
		}
		codes[i] = string(raw[:4]) + "-" + string(raw[4:])
		normalized[i] = normalizeRecoveryCode(codes[i])
	}
	hashes, err = passwords.HashAll(ctx, normalized, passwords.DefaultParams)
	if err != nil {
		return nil, nil, err
	}
	return codes, hashes, nil
}
