package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Passkeys (slice 5C.1; REQ-CUST-GOV-001, REQ-CUST-GOV-012, REQ-TECH-SEC-001, REQ-TECH-SEC-002; AUTH-AND-SECURITY
// §1, §1a; UJ-11.S18, E5). Ported from lernja-identity/internal/handlers/passkey.go and
// internal/store/passkey_ceremony.go: a ceremony is two requests with its state in the database in between,
// redeemed once (DELETE … RETURNING) and encoded by the library's own codec, user verification and a
// discoverable credential are required, and the attestation is not asked for. Changed: every instant comes from
// the injected clock (the library's own time limit stays off, it reads the machine's clock); only the hash of a
// ceremony's token is stored; a registration and a second-factor check belong to the session that began them;
// the relying party is the installation's whole host (one school, one host, no shared parent domain); the user
// handle is the account's random ID instead of a hash of the address; a counter that does not move on refuses
// the passkey; every failed sign-in is the one answer ErrPasskeyInvalid, and only a ceremony that is over says so
// (ErrCeremonyOver).
//
// A passkey counts as both factors. For staff it is a second factor like the authenticator app: an account with
// one owes it (HasFactorSQL). For guardians and students it is a way to sign in that asks nothing more of the
// other ways: only the authenticator app, which comes with recovery codes, does that. Nobody at the school can
// give a guardian back an account whose only passkey is lost.

const (
	// PasskeyCeremonyTTL is how long a started ceremony waits for the browser's answer.
	PasskeyCeremonyTTL = 5 * time.Minute
	// MaxPasskeys is how many passkeys an account holds.
	MaxPasskeys = 10
	// PasskeyLabelMax is the longest name of a passkey, in characters.
	PasskeyLabelMax = 60

	// MethodPasskey is the method of a session opened with a passkey.
	MethodPasskey = "PASSKEY"

	// JobPasskeyAdded and JobPasskeyRemoved mail a person about a passkey added to or removed from her account.
	JobPasskeyAdded   = "auth.passkey_added"
	JobPasskeyRemoved = "auth.passkey_removed"

	ceremonyRegister = "REGISTER"
	ceremonySignIn   = "SIGN_IN"
	ceremonyVerify   = "VERIFY"
)

var (
	// ErrPasskeyInvalid means the browser's answer does not sign in or confirm: an unknown, used or expired
	// ceremony, an unknown or removed passkey, a wrong signature or origin, no user verification, or an account that
	// is not active. Which of them is never told, but for a ceremony that is over (ErrCeremonyOver).
	ErrPasskeyInvalid = errors.New("auth: the passkey is not valid")
	// ErrCeremonyOver comes with ErrPasskeyInvalid or ErrPasskeyRefused when the ceremony was used, ran out or never
	// was: the person tries again. It is about the token alone and says nothing about an account or a passkey.
	ErrCeremonyOver = errors.New("auth: the passkey ceremony is over")
	// ErrPasskeyRefused means a new passkey was not stored: the ceremony is over, or the device did not verify
	// the person (UJ-11.E5).
	ErrPasskeyRefused = errors.New("auth: the passkey was not accepted")
	// ErrPasskeyKnown means the device's passkey is registered already.
	ErrPasskeyKnown = errors.New("auth: this passkey is registered already")
	// ErrPasskeyLabel means the name is empty or longer than PasskeyLabelMax.
	ErrPasskeyLabel = errors.New("auth: a passkey needs a name of at most 60 characters")
	// ErrTooManyPasskeys means the account holds MaxPasskeys.
	ErrTooManyPasskeys = errors.New("auth: the account holds the most passkeys it can")
	// ErrPasskeyNotFound means the person has no such passkey.
	ErrPasskeyNotFound = errors.New("auth: no such passkey of this person")
	// ErrLastFactor means the passkey is a staff member's only second factor.
	ErrLastFactor = errors.New("auth: a staff member keeps a second factor")
	// ErrNoPasskeys means the installation's address cannot carry passkeys (an IP address).
	ErrNoPasskeys = errors.New("auth: this installation offers no passkeys")
)

// hasTOTPSQL is whether the account of the users row u has an authenticator app that can confirm: one whose secret the operator gave up (crypto.GiveUp) cannot, so a new
// one may take its place.
const hasTOTPSQL = `EXISTS (SELECT 1 FROM auth_totp t WHERE t.user_id = u.user_id AND t.confirmed_at IS NOT NULL AND substr(t.secret, 1, 2) <> '\x0000')`

// HasFactorSQL is whether the account of the users row u owes a second factor on every sign-in: an active
// authenticator app, or for staff also a passkey (the comment above says why not for guardians). A secret that was given up counts here: it must never open an account
// without a second factor, so she needs a recovery code, and only behind it she sets up a new one.
var HasFactorSQL = `(EXISTS (SELECT 1 FROM auth_totp t WHERE t.user_id = u.user_id AND t.confirmed_at IS NOT NULL)
	OR (u.roles & ` + strconv.Itoa(int(authz.StaffRoles)) + ` <> 0 AND EXISTS (SELECT 1 FROM auth_passkeys k WHERE k.user_id = u.user_id)))`

// HasPasskeySQL is whether the account of the users row u has a passkey; the office's person page names it beside
// the second factor, because a guardian's sign-in link still opens her account alone.
const HasPasskeySQL = `EXISTS (SELECT 1 FROM auth_passkeys k WHERE k.user_id = u.user_id)`

// anyFactorSQL is whether the account of the users row u has a second factor or a passkey: a staff member keeps one.
const anyFactorSQL = `(` + hasTOTPSQL + `
	OR EXISTS (SELECT 1 FROM auth_passkeys k WHERE k.user_id = u.user_id))`

// newWebAuthn is the relying party of the installation at baseURL: its host and its one origin. An installation
// under an IP address (a test server) has none: browsers accept only a domain (or localhost).
func newWebAuthn(baseURL string) *webauthn.WebAuthn {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil
	}
	w, err := webauthn.New(&webauthn.Config{
		RPID:                  u.Hostname(),
		RPDisplayName:         u.Hostname(),
		RPOrigins:             []string{u.Scheme + "://" + u.Host},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			UserVerification: protocol.VerificationRequired,
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Timeout: PasskeyCeremonyTTL},
			Registration: webauthn.TimeoutConfig{Timeout: PasskeyCeremonyTTL},
		},
	})
	if err != nil {
		return nil
	}
	return w
}

// PasskeysOn reports whether the installation's address can carry passkeys.
func (s *Service) PasskeysOn() bool { return s.webauthn != nil }

// Ceremony is a started ceremony: what the browser passes to navigator.credentials, and the token its answer
// comes back with.
type Ceremony struct {
	Options json.RawMessage
	Token   string
}

// passkeyUser is an account as the library sees it.
type passkeyUser struct {
	id          []byte
	name        string
	displayName string
	credentials []webauthn.Credential
}

func (u *passkeyUser) WebAuthnID() []byte                         { return u.id }
func (u *passkeyUser) WebAuthnName() string                       { return u.name }
func (u *passkeyUser) WebAuthnDisplayName() string                { return u.displayName }
func (u *passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

// userHandle is the account's ID as the handle a passkey carries: 16 bytes that say nothing about the person.
func userHandle(userID string) ([]byte, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return nil, err
	}
	return id[:], nil
}

const passkeyColumns = `credential_id, public_key, sign_count, transports, backup_eligible, backup_state`

// scanPasskey reads passkeyColumns, after the columns of before.
func scanPasskey(row pgx.Row, before ...any) (webauthn.Credential, error) {
	var c webauthn.Credential
	var signCount int64
	var transports []string
	err := row.Scan(append(before, &c.ID, &c.PublicKey, &signCount, &transports, &c.Flags.BackupEligible, &c.Flags.BackupState)...)
	c.Authenticator.SignCount = uint32(signCount)
	for _, t := range transports {
		c.Transport = append(c.Transport, protocol.AuthenticatorTransport(t))
	}
	return c, err
}

// passkeysOf returns the person of an identity with her passkeys.
func (s *Service) passkeysOf(ctx context.Context, id Identity) (*passkeyUser, error) {
	handle, err := userHandle(id.UserID)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+passkeyColumns+` FROM auth_passkeys WHERE user_id = $1::uuid ORDER BY passkey_id`, id.UserID)
	if err != nil {
		return nil, fmt.Errorf("auth: reading the passkeys: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (webauthn.Credential, error) { return scanPasskey(r) })
	if err != nil {
		return nil, fmt.Errorf("auth: reading the passkeys: %w", err)
	}
	return &passkeyUser{id: handle, name: id.Email, displayName: id.DisplayName(), credentials: list}, nil
}

// putCeremony stores a started ceremony under the hash of a new token. sessionID is the session it belongs to
// ("" for a sign-in).
func (s *Service) putCeremony(ctx context.Context, kind, sessionID string, data *webauthn.SessionData, options any) (Ceremony, error) {
	blob, err := data.MarshalMsg(nil)
	if err != nil {
		return Ceremony{}, fmt.Errorf("auth: encoding a passkey ceremony: %w", err)
	}
	encoded, err := json.Marshal(options)
	if err != nil {
		return Ceremony{}, fmt.Errorf("auth: encoding the passkey options: %w", err)
	}
	token := newToken()
	now := s.clock.Now()
	err = s.withTx(ctx, func(tx dbtx) error {
		// The session first (the lock order), held as the insert's foreign key would; one deleted meanwhile is none.
		if sessionID != "" {
			var held string
			if err := tx.QueryRow(ctx, `SELECT session_id::text FROM auth_sessions WHERE session_id = $1::uuid FOR KEY SHARE`, sessionID).Scan(&held); err != nil {
				return err
			}
		}
		// Ceremonies nobody finished go in passing.
		if _, err := tx.Exec(ctx, `
			DELETE FROM auth_passkey_ceremonies WHERE token_hash IN (
				SELECT token_hash FROM auth_passkey_ceremonies WHERE expires_at <= $1 FOR UPDATE SKIP LOCKED)`, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO auth_passkey_ceremonies (token_hash, kind, session_id, session_data, expires_at)
			VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5)`, hashToken(token), kind, sessionID, blob, now.Add(PasskeyCeremonyTTL))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Ceremony{}, ErrNoSession
	}
	if err != nil {
		return Ceremony{}, fmt.Errorf("auth: storing a passkey ceremony: %w", err)
	}
	return Ceremony{Options: encoded, Token: token}, nil
}

// takeCeremony redeems a ceremony: once, within PasskeyCeremonyTTL, of the kind and the session it was begun
// for. ok is false for any other token.
func (s *Service) takeCeremony(ctx context.Context, kind, sessionID, token string) (data webauthn.SessionData, ok bool, err error) {
	if len(token) != tokenLength {
		return data, false, nil
	}
	var blob []byte
	err = s.pool.QueryRow(ctx, `
		DELETE FROM auth_passkey_ceremonies
		WHERE token_hash = $1 AND kind = $2 AND session_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid AND expires_at > $4
		RETURNING session_data`, hashToken(token), kind, sessionID, s.clock.Now()).Scan(&blob)
	if errors.Is(err, pgx.ErrNoRows) {
		return data, false, nil
	}
	if err != nil {
		return data, false, fmt.Errorf("auth: redeeming a passkey ceremony: %w", err)
	}
	if _, err := data.UnmarshalMsg(blob); err != nil {
		return data, false, fmt.Errorf("auth: decoding a passkey ceremony: %w", err)
	}
	return data, true, nil
}

// canAddPasskey reports whether a session may add a passkey: a full one, or a staff session that still has to
// set up its second factor (the invitation's method step, the page after a recovery). Never one that still owes
// its factor, nor a demo session, whose persona every visitor shares, nor a person's session on a shared tablet: the passkey would be
// kept by a device everybody uses.
func canAddPasskey(id Identity) bool {
	return !id.Demo && id.IdleMinutes == 0 && (id.State == StateFull || id.State == StateSetupRequired && (!id.Recovering || id.Recovered))
}

// BeginPasskey starts adding a passkey to the session's account. A full session proves presence first: who owes a
// second factor with that factor (StepUp), anyone else with a session opened within RecentSignIn (provePresence);
// the password is no proof here, she signs in again.
func (s *Service) BeginPasskey(ctx context.Context, id Identity) (Ceremony, error) {
	switch {
	case s.webauthn == nil:
		return Ceremony{}, ErrNoPasskeys
	case id.Demo:
		return Ceremony{}, ErrDemoSession
	case !canAddPasskey(id):
		return Ceremony{}, ErrWrongState
	}
	if _, err := s.provePresence(ctx, id, ""); errors.Is(err, ErrWrongState) {
		return Ceremony{}, ErrSignInAgain
	} else if err != nil {
		return Ceremony{}, err
	}
	user, err := s.passkeysOf(ctx, id)
	if err != nil {
		return Ceremony{}, err
	}
	if len(user.credentials) >= MaxPasskeys {
		return Ceremony{}, ErrTooManyPasskeys
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return Ceremony{}, fmt.Errorf("auth: reading the school: %w", err)
	}
	options, data, err := s.webauthn.BeginRegistration(user,
		webauthn.WithRegistrationRelyingPartyName(school.Name),
		webauthn.WithExclusions(webauthn.Credentials(user.credentials).CredentialDescriptors()))
	if err != nil {
		return Ceremony{}, fmt.Errorf("auth: starting a passkey: %w", err)
	}
	return s.putCeremony(ctx, ceremonyRegister, id.SessionID, data, options)
}

// passkeyLabel is a passkey's name as it is stored.
func passkeyLabel(text string) (string, error) {
	label := strings.Join(strings.Fields(text), " ")
	if label == "" || utf8.RuneCountInString(label) > PasskeyLabelMax {
		return "", ErrPasskeyLabel
	}
	return label, nil
}

// FinishPasskey stores the passkey the browser made. For a staff session that had to set up its second factor
// it is that factor: the session is full, and the 10 recovery codes are returned, this one time; otherwise codes
// is nil. The person gets an email about the new method.
func (s *Service) FinishPasskey(ctx context.Context, id Identity, token, label string, credential []byte) (codes []string, err error) {
	if s.webauthn == nil {
		return nil, ErrNoPasskeys
	}
	name, err := passkeyLabel(label)
	if err != nil {
		return nil, err
	}
	data, ok, err := s.takeCeremony(ctx, ceremonyRegister, id.SessionID, token)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.Join(ErrPasskeyRefused, ErrCeremonyOver)
	}
	handle, err := userHandle(id.UserID)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(credential)
	if err != nil {
		return nil, ErrPasskeyRefused
	}
	made, err := s.webauthn.CreateCredential(&passkeyUser{id: handle, name: id.Email, displayName: id.DisplayName()}, data, parsed)
	if err != nil {
		return nil, ErrPasskeyRefused
	}
	var hashes []string
	if id.State == StateSetupRequired {
		if codes, hashes, err = newRecoveryCodes(ctx); err != nil {
			return nil, err
		}
	}
	transports := make([]string, 0, len(made.Transport))
	for _, t := range made.Transport {
		transports = append(transports, string(t))
	}
	now := s.clock.Now()
	err = s.withTx(ctx, func(tx dbtx) error {
		// The state is read again under the account's lock: a session that had to set up its factor owes the one
		// another session set up meanwhile, and adds none of its own.
		held, err := lockedIdentity(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if !canAddPasskey(held) || held.State != id.State {
			return ErrWrongState
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM auth_passkeys WHERE user_id = $1::uuid`, id.UserID).Scan(&count); err != nil {
			return err
		}
		if count >= MaxPasskeys {
			return ErrTooManyPasskeys
		}
		if hashes != nil {
			// A set-up of the authenticator app that never got its first code is over.
			if _, err := tx.Exec(ctx, `DELETE FROM auth_totp WHERE user_id = $1::uuid AND confirmed_at IS NULL`, id.UserID); err != nil {
				return err
			}
			if err := storeRecoveryCodes(ctx, tx, id.UserID, hashes, now); err != nil {
				return err
			}
			if err := factorSetUp(ctx, tx, id.UserID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth_passkeys (user_id, `+passkeyColumns+`, label, created_at)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id.UserID, made.ID, made.PublicKey, int64(made.Authenticator.SignCount), transports,
			made.Flags.BackupEligible, made.Flags.BackupState, name, now); err != nil {
			return err
		}
		if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobPasskeyAdded, Payload: encodeUserJob(id.UserID)}); err != nil {
			return err
		}
		if hashes == nil {
			return nil
		}
		_, err = passSession(ctx, tx, id.SessionID, now)
		return err
	})
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505": // unique_violation: the credential's ID
		return nil, ErrPasskeyKnown
	case errors.Is(err, ErrWrongState), errors.Is(err, ErrTooManyPasskeys), errors.Is(err, ErrNoSession):
		return nil, err
	case err != nil:
		return nil, fmt.Errorf("auth: storing a passkey: %w", err)
	}
	s.wake()
	return codes, nil
}

// lockedIdentity locks the account of an identity (lockAccount) and reads its session again: what the session is
// at this moment, whatever other sessions did since the request was authenticated. ErrNoSession when it has ended.
func lockedIdentity(ctx context.Context, tx dbtx, id Identity, now time.Time) (Identity, error) {
	if err := lockAccount(ctx, tx, id.UserID); err != nil {
		return Identity{}, err
	}
	held, err := scanSessionIdentity(tx.QueryRow(ctx, `
		SELECT `+sessionIdentityColumns+`
		FROM auth_sessions s JOIN users u USING (user_id)
		WHERE s.session_id = NULLIF($1, '')::uuid AND s.user_id = $2::uuid AND s.refresh_expires_at > $3 AND u.status = 'ACTIVE'`,
		id.SessionID, id.UserID, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrNoSession
	}
	return held, err
}

// BeginPasskeySignIn starts a sign-in with a passkey. It names nobody and looks nobody up: the browser offers the
// passkeys the device has for this school.
func (s *Service) BeginPasskeySignIn(ctx context.Context) (Ceremony, error) {
	if s.webauthn == nil {
		return Ceremony{}, ErrNoPasskeys
	}
	options, data, err := s.webauthn.BeginDiscoverableLogin()
	if err != nil {
		return Ceremony{}, fmt.Errorf("auth: starting a passkey sign-in: %w", err)
	}
	return s.putCeremony(ctx, ceremonySignIn, "", data, options)
}

// SignInWithPasskey opens a session for the active account the passkey belongs to. The passkey is both factors:
// the session is full, also for staff.
func (s *Service) SignInWithPasskey(ctx context.Context, token string, assertion []byte) (Identity, Tokens, error) {
	if s.webauthn == nil {
		return Identity{}, Tokens{}, ErrNoPasskeys
	}
	data, ok, err := s.takeCeremony(ctx, ceremonySignIn, "", token)
	if err != nil {
		return Identity{}, Tokens{}, err
	}
	if !ok {
		return Identity{}, Tokens{}, errors.Join(ErrPasskeyInvalid, ErrCeremonyOver)
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(assertion)
	if err != nil {
		return Identity{}, Tokens{}, ErrPasskeyInvalid
	}
	var userID string
	var broken error
	owner := func(rawID, _ []byte) (webauthn.User, error) {
		c, err := scanPasskey(s.pool.QueryRow(ctx, `
			SELECT u.user_id::text, `+passkeyColumns+`
			FROM auth_passkeys k JOIN users u USING (user_id) WHERE k.credential_id = $1 AND u.status = 'ACTIVE'`, rawID), &userID)
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				broken = err
			}
			return nil, err
		}
		handle, err := userHandle(userID)
		// The library compares the handle of the answer with this one.
		return &passkeyUser{id: handle, credentials: []webauthn.Credential{c}}, err
	}
	_, used, err := s.webauthn.ValidatePasskeyLogin(owner, data, parsed)
	if broken != nil {
		return Identity{}, Tokens{}, fmt.Errorf("auth: reading a passkey: %w", broken)
	}
	if err != nil || s.cloned(used) {
		return Identity{}, Tokens{}, ErrPasskeyInvalid
	}
	var id Identity
	var tokens Tokens
	now := s.clock.Now()
	err = s.withTx(ctx, func(tx dbtx) error {
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		if err := usePasskey(ctx, tx, userID, used, now); err != nil {
			return err
		}
		var sessionID string
		var err error
		if tokens, sessionID, err = openSession(ctx, tx, now, userID, MethodPasskey); err != nil {
			return err
		}
		if _, err := passSession(ctx, tx, sessionID, now); err != nil {
			return err
		}
		id, err = scanSessionIdentity(tx.QueryRow(ctx, `
			SELECT `+sessionIdentityColumns+` FROM auth_sessions s JOIN users u USING (user_id) WHERE s.session_id = $1::uuid`, sessionID))
		return err
	})
	if errors.Is(err, ErrPasskeyInvalid) || errors.Is(err, errRecovering) {
		return Identity{}, Tokens{}, ErrPasskeyInvalid
	}
	if err != nil {
		return Identity{}, Tokens{}, fmt.Errorf("auth: signing in with a passkey: %w", err)
	}
	return id, tokens, nil
}

// cloned reports that an authenticator's counter did not move on: a copy of it may be in use. The passkey is
// refused, and the operator's log says so without naming anybody.
func (s *Service) cloned(used *webauthn.Credential) bool {
	if !used.Authenticator.CloneWarning {
		return false
	}
	s.log.Warn("auth: the counter of a passkey did not move on, it was refused", "class", "passkey")
	return true
}

// usePasskey records a use in tx, under the account's lock: the passkey must still be there, its account active,
// and its counter must have moved on from what is stored now (of two answers with one counter, one counts).
func usePasskey(ctx context.Context, tx dbtx, userID string, used *webauthn.Credential, now time.Time) error {
	tag, err := tx.Exec(ctx, `
		UPDATE auth_passkeys k SET sign_count = $3, backup_state = $4, last_used_at = $5
		FROM users u
		WHERE k.credential_id = $1 AND k.user_id = $2::uuid AND u.user_id = k.user_id AND u.status = 'ACTIVE'
		  AND (k.sign_count < $3 OR (k.sign_count = 0 AND $3 = 0))`,
		used.ID, userID, int64(used.Authenticator.SignCount), used.Flags.BackupState, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrPasskeyInvalid
	}
	return nil
}

// canUsePasskey reports whether a passkey may confirm a session: at sign-in in place of the code, or as the
// step-up of a full session (REQ-TECH-SEC-010).
func canUsePasskey(id Identity) bool {
	return id.HasPasskey && !id.Demo && (id.State == StateRequired || id.State == StateFull)
}

// BeginPasskeyCheck starts the second factor or a step-up with one of the person's own passkeys.
func (s *Service) BeginPasskeyCheck(ctx context.Context, id Identity) (Ceremony, error) {
	if s.webauthn == nil {
		return Ceremony{}, ErrNoPasskeys
	}
	if !canUsePasskey(id) {
		return Ceremony{}, ErrWrongState
	}
	user, err := s.passkeysOf(ctx, id)
	if err != nil {
		return Ceremony{}, err
	}
	if len(user.credentials) == 0 {
		return Ceremony{}, ErrWrongState // removed since the request was authenticated
	}
	options, data, err := s.webauthn.BeginLogin(user)
	if err != nil {
		return Ceremony{}, fmt.Errorf("auth: starting a passkey check: %w", err)
	}
	return s.putCeremony(ctx, ceremonyVerify, id.SessionID, data, options)
}

// VerifyPasskey checks the browser's answer: the session has passed its second factor now.
func (s *Service) VerifyPasskey(ctx context.Context, id Identity, token string, assertion []byte) error {
	if s.webauthn == nil {
		return ErrNoPasskeys
	}
	if !canUsePasskey(id) {
		return ErrWrongState
	}
	data, ok, err := s.takeCeremony(ctx, ceremonyVerify, id.SessionID, token)
	if err != nil {
		return err
	}
	if !ok {
		return errors.Join(ErrPasskeyInvalid, ErrCeremonyOver)
	}
	user, err := s.passkeysOf(ctx, id)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(assertion)
	if err != nil {
		return ErrPasskeyInvalid
	}
	used, err := s.webauthn.ValidateLogin(user, data, parsed)
	if err != nil || s.cloned(used) {
		return ErrPasskeyInvalid
	}
	now := s.clock.Now()
	return s.withTx(ctx, func(tx dbtx) error {
		if err := lockAccount(ctx, tx, id.UserID); err != nil {
			return err
		}
		if err := usePasskey(ctx, tx, id.UserID, used, now); err != nil {
			return err
		}
		_, err = passSession(ctx, tx, id.SessionID, now)
		return err
	})
}

// PasskeyInfo is a passkey as the account page lists it.
type PasskeyInfo struct {
	ID        string
	Label     string
	CreatedAt time.Time
}

// Passkeys lists the person's passkeys, the oldest first.
func (s *Service) Passkeys(ctx context.Context, userID string) ([]PasskeyInfo, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT passkey_id::text, label, created_at FROM auth_passkeys WHERE user_id = $1::uuid ORDER BY created_at, passkey_id`, userID)
	if err != nil {
		return nil, fmt.Errorf("auth: listing the passkeys: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PasskeyInfo, error) {
		var k PasskeyInfo
		return k, r.Scan(&k.ID, &k.Label, &k.CreatedAt)
	})
	if err != nil {
		return nil, fmt.Errorf("auth: listing the passkeys: %w", err)
	}
	return list, nil
}

// RemovePasskey removes one of the person's passkeys (Entfernen, UJ-11.S18). A person who owes a second factor
// confirms it first (StepUp); anyone else needs a session opened, or confirmed with a passkey, within
// RecentSignIn (ErrSignInAgain): a stolen older session takes no way of signing in away. A staff member keeps a
// second factor (ErrLastFactor). The account's other sessions end, as for any removed way of signing in, and the
// person gets an email.
func (s *Service) RemovePasskey(ctx context.Context, userID, sessionID, key, passkeyID string) error {
	var ended []string
	done, err := s.command(ctx, userID, key, "RemovePasskey", func(tx pgx.Tx, now time.Time) error {
		held, err := lockedIdentity(ctx, tx, Identity{UserID: userID, SessionID: sessionID}, now)
		if err != nil {
			return err
		}
		if held.Demo {
			return ErrDemoSession
		}
		if held.HasFactor {
			if err := StepUp(ctx, tx, sessionID, now); err != nil {
				return err
			}
		} else if recent, err := recentSession(ctx, tx, sessionID, now); err != nil {
			return err
		} else if !recent {
			return ErrSignInAgain
		}
		tag, err := tx.Exec(ctx, `DELETE FROM auth_passkeys WHERE passkey_id = $1::uuid AND user_id = $2::uuid`, passkeyID, userID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrPasskeyNotFound
		}
		if held.Roles.Staff() {
			var left bool
			if err := tx.QueryRow(ctx, `SELECT `+anyFactorSQL+` FROM users u WHERE u.user_id = $1::uuid`, userID).Scan(&left); err != nil {
				return err
			}
			if !left {
				return ErrLastFactor // the rollback keeps the passkey
			}
		}
		if err := tx.QueryRow(ctx, `
			WITH gone AS (DELETE FROM auth_sessions WHERE user_id = $1::uuid AND session_id <> $2::uuid RETURNING session_id)
			SELECT coalesce(array_agg(session_id::text), '{}') FROM gone`, userID, sessionID).Scan(&ended); err != nil {
			return err
		}
		return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobPasskeyRemoved, Payload: encodeUserJob(userID)})
	})
	for _, known := range []error{ErrNoSession, ErrDemoSession, ErrStepUpRequired, ErrSignInAgain, ErrPasskeyNotFound, ErrLastFactor, ErrKeyReused} {
		if errors.Is(err, known) {
			return err
		}
	}
	if err != nil {
		return fmt.Errorf("auth: removing a passkey: %w", err)
	}
	if !done {
		for _, id := range ended {
			s.sessionEnded(id)
		}
		s.wake()
	}
	return nil
}

// recentSession reports whether a session was opened, or confirmed with a passkey, within RecentSignIn. An
// instant after now belongs to a clock that was set back since and proves nothing.
func recentSession(ctx context.Context, db Querier, sessionID string, now time.Time) (bool, error) {
	var recent bool
	err := db.QueryRow(ctx, `
		SELECT created_at BETWEEN $2 AND $3 OR coalesce(second_factor_at BETWEEN $2 AND $3, false)
		FROM auth_sessions WHERE session_id = $1::uuid`, sessionID, now.Add(-RecentSignIn), now).Scan(&recent)
	if err != nil {
		return false, fmt.Errorf("auth: reading the session: %w", err)
	}
	return recent, nil
}
