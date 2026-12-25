package auth

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Personal API keys (slice 1D.20; REQ-TECH-SEC-014, REQ-CUST-GOV-031, ADR-29, API-AND-MCP §3): a person creates
// a key after a step-up; it is "skt_" and 32 random bytes in base32, stored only as its SHA-256 and shown once.
// A call with it acts as the person with her roles of the moment that the key holds, while it is neither revoked
// nor expired, her account is active and the school's setting allows the roles.

const (
	// APIKeyPrefix starts every key (the secret scan knows it).
	APIKeyPrefix = "skt_"
	// APIKeyLength is the length of a key as text: the prefix and 52 base32 characters.
	APIKeyLength = len(APIKeyPrefix) + 52
	// APIKeyNameMax is the longest name of a key, in characters.
	APIKeyNameMax = 60
	// APIKeyDefaultDays and APIKeyMaxDays bound the life of a key.
	APIKeyDefaultDays = 30
	APIKeyMaxDays     = 90
	// APIKeyMax is how many valid keys a person may hold at once.
	APIKeyMax = 10
	// APIKeyListDays is how long a revoked or expired key stays in the lists.
	APIKeyListDays = 30
	// apiKeyUsedEvery is how often the last use of a key is written at most.
	apiKeyUsedEvery = time.Minute

	// JobAPIKeyCreated mails a person that a key was created for her account.
	JobAPIKeyCreated = "auth.api_key_created"
	// JobAPIKeyRevoked mails a person that the school admin revoked her key.
	JobAPIKeyRevoked = "auth.api_key_revoked"

	// apiKeysPath is the app's page of the own keys, which the emails link to.
	apiKeysPath = "/account/api"
)

// The modes of a key.
const (
	APIModeRead  = "READ"
	APIModeWrite = "WRITE"
)

// The school's API access (school_settings.api_access).
const (
	APIAccessOff   = "off"
	APIAccessStaff = "staff"
	APIAccessAll   = "all"
)

var keyEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

var (
	// ErrAPIKeyInvalid means the key is unknown, revoked or expired, or its account is not active (401).
	ErrAPIKeyInvalid = errors.New("auth: the API key is not valid")
	// ErrTooManyAPIKeys means the person holds APIKeyMax valid keys already, or created APIKeyMax in the last 24 hours.
	ErrTooManyAPIKeys = errors.New("auth: too many API keys")
	// ErrAPIKeyDemo means a demo session asked for a key: the demo's personas are shared by every visitor.
	ErrAPIKeyDemo = errors.New("auth: a demo session creates no API key")
	// ErrAPIKeyNotFound means the person has no such key (or it is another person's: which is not told).
	ErrAPIKeyNotFound = errors.New("auth: no such API key")
)

// APIDisabledError means the school's setting does not allow the person's roles: Reason is "off" or "staff".
type APIDisabledError struct{ Reason string }

func (e *APIDisabledError) Error() string {
	return "auth: the API access does not allow it: " + e.Reason
}

// APIKeyInputError names the field of a new key to correct: name, expires_in_days, mode or roles.
type APIKeyInputError struct{ Field string }

func (e *APIKeyInputError) Error() string { return "auth: the new API key is not valid: " + e.Field }

// APIRoles are the roles a key acts with under the school's setting: the person's roles of now that the key holds,
// only the staff roles while the setting is "staff". A reason ("off", "staff") says why none is left.
func APIRoles(access string, person, key authz.Role) (authz.Role, string) {
	switch access {
	case APIAccessAll:
		return person & key, ""
	case APIAccessStaff:
		if r := person & key & authz.StaffRoles; r != 0 {
			return r, ""
		}
		return 0, APIAccessStaff
	}
	return 0, APIAccessOff
}

// APIAllows reports whether the setting lets a person with these roles create and use keys, and why not.
func APIAllows(access string, person authz.Role) (bool, string) {
	r, reason := APIRoles(access, person, person)
	return r != 0, reason
}

// APIKey is a key as the lists show it; never its value.
type APIKey struct {
	ID, UserID, Name, Mode string
	Roles                  authz.Role
	CreatedAt, ExpiresAt   time.Time
	LastUsedAt, RevokedAt  *time.Time
	// LastUsedChannel is the transport of the last use: "api" or "mcp"; "" while the key was never used.
	LastUsedChannel string
	// The person the key belongs to, with her roles of now.
	OwnerFirstName, OwnerLastName string
	OwnerRoles                    authz.Role
}

// Valid reports whether the key works at now (the school's setting aside).
func (k APIKey) Valid(now time.Time) bool { return k.RevokedAt == nil && now.Before(k.ExpiresAt) }

// AllRoles reports whether the key holds every role its person has now.
func (k APIKey) AllRoles() bool { return k.OwnerRoles != 0 && k.Roles&k.OwnerRoles == k.OwnerRoles }

// NewAPIKey is a key to create.
type NewAPIKey struct {
	Name string
	// Days is the life of the key; 0 for APIKeyDefaultDays.
	Days int
	Mode string
	// Roles is a part of the person's roles; 0 for all of them.
	Roles authz.Role
}

// APIIdentity is who a call with a key acts as.
type APIIdentity struct {
	UserID, KeyID, Name, Mode string
	// Roles are the roles the call acts with (APIRoles).
	Roles authz.Role
}

// newAPIKey returns a new key as text.
func newAPIKey() string {
	var b [tokenBytes]byte
	_, _ = rand.Read(b[:]) // never fails: crypto/rand crashes the program instead (Go 1.24)
	return APIKeyPrefix + keyEncoding.EncodeToString(b[:])
}

// WellFormedAPIKey reports whether the text has the form of a key: the transport checks it before any limit.
func WellFormedAPIKey(key string) bool { return wellFormed(key) }

// wellFormed reports whether the text has the form of a key, before the database is asked.
func wellFormed(key string) bool {
	if len(key) != APIKeyLength || !strings.HasPrefix(key, APIKeyPrefix) {
		return false
	}
	_, err := keyEncoding.DecodeString(key[len(APIKeyPrefix):])
	return err == nil
}

const apiKeyColumns = `k.key_id::text, k.user_id::text, k.name, k.mode, k.roles, k.created_at, k.expires_at, k.last_used_at,
	coalesce(k.last_used_channel, ''), k.revoked_at, u.first_name, u.last_name, u.roles`

func scanAPIKey(row pgx.Row) (APIKey, error) {
	var k APIKey
	var roles, owner int32
	err := row.Scan(&k.ID, &k.UserID, &k.Name, &k.Mode, &roles, &k.CreatedAt, &k.ExpiresAt, &k.LastUsedAt, &k.LastUsedChannel, &k.RevokedAt,
		&k.OwnerFirstName, &k.OwnerLastName, &owner)
	k.Roles, k.OwnerRoles = authz.Role(roles), authz.Role(owner)
	return k, err
}

// apiAccess reads the school's setting.
func apiAccess(ctx context.Context, db dbtx) (string, error) {
	var access string
	err := db.QueryRow(ctx, `SELECT coalesce((SELECT api_access FROM school_settings), 'off')`).Scan(&access)
	return access, err
}

// APIAccessSetting is the school's API access as stored: "off", "staff" or "all".
func (s *Service) APIAccessSetting(ctx context.Context) (string, error) {
	return apiAccess(ctx, s.pool)
}

// APIAccess is the school's setting and whether it lets a person with these roles use keys (ListApiKeys).
func (s *Service) APIAccess(ctx context.Context, roles authz.Role) (allowed bool, reason string, err error) {
	access, err := apiAccess(ctx, s.pool)
	if err != nil {
		return false, "", fmt.Errorf("auth: reading the API access: %w", err)
	}
	allowed, reason = APIAllows(access, roles)
	return allowed, reason, nil
}

// cleanAPIKey checks a new key against the person's roles.
func cleanAPIKey(in NewAPIKey, person authz.Role) (NewAPIKey, error) {
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "" || utf8.RuneCountInString(in.Name) > APIKeyNameMax:
		return in, &APIKeyInputError{Field: "name"}
	case in.Days < 0 || in.Days > APIKeyMaxDays:
		return in, &APIKeyInputError{Field: "expires_in_days"}
	case in.Mode != APIModeRead && in.Mode != APIModeWrite:
		return in, &APIKeyInputError{Field: "mode"}
	case in.Roles != 0 && (!in.Roles.Valid() || in.Roles&^person != 0):
		return in, &APIKeyInputError{Field: "roles"}
	}
	if in.Days == 0 {
		in.Days = APIKeyDefaultDays
	}
	if in.Roles == 0 {
		in.Roles = person
	}
	return in, nil
}

// CreateAPIKey creates a key for the person of the session once per idempotency key: after the step-up of the
// session (ErrStepUpRequired: nothing written), while the school's setting allows her roles (*APIDisabledError).
// It returns the key as text and its data; a repeated idempotency key returns the data of the first key without
// the text, which is never stored. The person gets the email of JobAPIKeyCreated.
func (s *Service) CreateAPIKey(ctx context.Context, userID, sessionID, key string, in NewAPIKey) (string, APIKey, error) {
	var secret, keyID string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		now := s.clock.Now()
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var owner, method string
		var stored []byte
		err := tx.QueryRow(ctx, `SELECT user_id::text, method, response FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&owner, &method, &stored)
		if err == nil {
			if owner != userID || method != "CreateApiKey" {
				return ErrKeyReused
			}
			keyID = string(stored)
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := lockAccount(ctx, tx, userID); err != nil {
			return err
		}
		var roles int32
		var demo bool
		var access string
		err = tx.QueryRow(ctx, `
			SELECT roles_at(u.user_id, u.roles, $3), coalesce((SELECT s.method = 'DEMO' FROM auth_sessions s WHERE s.session_id = NULLIF($2, '')::uuid), false),
			       coalesce((SELECT api_access FROM school_settings), 'off')
			FROM users u WHERE u.user_id = $1::uuid AND u.status = 'ACTIVE'`, userID, sessionID, now).Scan(&roles, &demo, &access)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNoSession
		case err != nil:
			return err
		case demo:
			return ErrAPIKeyDemo
		}
		if ok, reason := APIAllows(access, authz.Role(roles)); !ok {
			return &APIDisabledError{Reason: reason}
		}
		clean, err := cleanAPIKey(in, authz.Role(roles))
		if err != nil {
			return err
		}
		// At most APIKeyMax valid keys, and at most APIKeyMax created in a day, revoked ones included: churn neither
		// widens the limits nor floods the emails. Counted in the database, so a restart resets nothing.
		var held, made int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE revoked_at IS NULL AND expires_at > $2), count(*) FILTER (WHERE created_at > $3)
			FROM api_keys WHERE user_id = $1::uuid`, userID, now, now.Add(-24*time.Hour)).Scan(&held, &made); err != nil {
			return err
		}
		if held >= APIKeyMax || made >= APIKeyMax {
			return ErrTooManyAPIKeys
		}
		secret = newAPIKey()
		// The key and the command in one statement: a repeated idempotency key finds the key's ID as the response.
		if err := tx.QueryRow(ctx, `
			WITH k AS (
				INSERT INTO api_keys (user_id, name, key_hash, mode, roles, created_at, expires_at)
				VALUES ($1::uuid, $2, $3, $4, $5, $6, $7) RETURNING key_id),
			c AS (
				INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
				SELECT $8::uuid, $1::uuid, 'CreateApiKey', convert_to(key_id::text, 'UTF8'), $6 FROM k)
			SELECT key_id::text FROM k`,
			userID, clean.Name, hashToken(secret), clean.Mode, int32(clean.Roles), now, now.AddDate(0, 0, clean.Days), key).Scan(&keyID); err != nil {
			return err
		}
		if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobAPIKeyCreated, Payload: encodeKeyJob(userID, keyID, "")}); err != nil {
			return err
		}
		// Last (the lock order): still her session, still within the step-up, and held until the commit.
		return StepUpHeld(ctx, tx, sessionID, now)
	})
	var disabled *APIDisabledError
	var input *APIKeyInputError
	switch {
	case errors.As(err, &disabled), errors.As(err, &input), errors.Is(err, ErrStepUpRequired), errors.Is(err, ErrNoSession),
		errors.Is(err, ErrKeyReused), errors.Is(err, ErrAPIKeyDemo), errors.Is(err, ErrTooManyAPIKeys):
		return "", APIKey{}, err
	case err != nil:
		return "", APIKey{}, fmt.Errorf("auth: creating an API key: %w", err)
	}
	s.wake()
	k, err := scanAPIKey(s.pool.QueryRow(ctx, `SELECT `+apiKeyColumns+` FROM api_keys k JOIN users u USING (user_id) WHERE k.key_id = $1::uuid`, keyID))
	if err != nil {
		return "", APIKey{}, fmt.Errorf("auth: reading the new API key: %w", err)
	}
	return secret, k, nil
}

// APIKeys lists the person's keys, newest first: the valid ones and those revoked or expired in the last
// APIKeyListDays.
func (s *Service) APIKeys(ctx context.Context, userID string) ([]APIKey, error) {
	return listAPIKeys(ctx, s.pool, s.clock.Now(), `AND k.user_id = $3::uuid`, userID)
}

// SchoolAPIKeys lists every key of the school: the valid ones first (newest first), then those revoked or expired
// in the last APIKeyListDays.
func (s *Service) SchoolAPIKeys(ctx context.Context) ([]APIKey, error) {
	return listAPIKeys(ctx, s.pool, s.clock.Now(), ``)
}

func listAPIKeys(ctx context.Context, db *pgxpool.Pool, now time.Time, filter string, args ...any) ([]APIKey, error) {
	rows, err := db.Query(ctx, `
		SELECT `+apiKeyColumns+`
		FROM api_keys k JOIN users u USING (user_id)
		WHERE coalesce(k.revoked_at, k.expires_at) > $1 `+filter+`
		ORDER BY (k.revoked_at IS NULL AND k.expires_at > $2) DESC, k.created_at DESC, k.key_id DESC`,
		append([]any{now.AddDate(0, 0, -APIKeyListDays), now}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("auth: listing the API keys: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIKey, error) { return scanAPIKey(r) })
	if err != nil {
		return nil, fmt.Errorf("auth: listing the API keys: %w", err)
	}
	return out, nil
}

// RevokeAPIKey revokes one of the person's keys once per idempotency key. ErrAPIKeyNotFound for a key that is not
// hers; a revoked key stays as it was. Nobody is told.
func (s *Service) RevokeAPIKey(ctx context.Context, userID, key, keyID string) error {
	if _, err := uuid.Parse(keyID); err != nil {
		return ErrAPIKeyNotFound
	}
	_, err := s.command(ctx, userID, key, "RevokeApiKey", func(tx pgx.Tx, now time.Time) error {
		tag, err := tx.Exec(ctx, `
			UPDATE api_keys SET revoked_at = coalesce(revoked_at, $3), revoked_by = coalesce(revoked_by, $2::uuid)
			WHERE key_id = $1::uuid AND user_id = $2::uuid`, keyID, userID, now)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrAPIKeyNotFound
		}
		return err
	})
	if err != nil && !errors.Is(err, ErrAPIKeyNotFound) && !errors.Is(err, ErrKeyReused) {
		return fmt.Errorf("auth: revoking an API key: %w", err)
	}
	return err
}

// RevokeSchoolAPIKey revokes any key of the school for the school admin once per idempotency key. The person gets a
// notice and the email of JobAPIKeyRevoked, unless she revoked her own key; a revoked key stays as it was and tells
// nobody again.
func (s *Service) RevokeSchoolAPIKey(ctx context.Context, actor authz.Subject, key, keyID string) error {
	if _, err := uuid.Parse(keyID); err != nil {
		return ErrAPIKeyNotFound
	}
	_, err := s.command(ctx, actor.UserID, key, "RevokeSchoolApiKey", func(tx pgx.Tx, now time.Time) error {
		var owner, name string
		var was *time.Time
		err := tx.QueryRow(ctx, `SELECT user_id::text, name, revoked_at FROM api_keys WHERE key_id = $1::uuid FOR UPDATE`, keyID).
			Scan(&owner, &name, &was)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAPIKeyNotFound
		}
		if err != nil || was != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE api_keys SET revoked_at = $2, revoked_by = $3::uuid WHERE key_id = $1::uuid`, keyID, now, actor.UserID); err != nil {
			return err
		}
		if owner == actor.UserID {
			return nil
		}
		batch := notify.NewBatch(actor.UserID, now)
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindAPIKeyRevoked, SubjectKind: notify.SubjectAccount, SubjectID: owner,
			Params: notify.Params{Subject: name}, Quiet: true}, owner); err != nil {
			return err
		}
		return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobAPIKeyRevoked, Payload: encodeKeyJob(owner, keyID, actor.UserID)})
	})
	if err != nil && !errors.Is(err, ErrAPIKeyNotFound) && !errors.Is(err, ErrKeyReused) {
		return fmt.Errorf("auth: revoking an API key of the school: %w", err)
	}
	if err == nil {
		s.wake()
	}
	return err
}

// AuthenticateAPIKey decides a call with a key at the clock's instant: ErrAPIKeyInvalid for a key that does not
// work, *APIDisabledError when the school's setting does not allow the roles. It writes the last use (at most once
// a minute, and at once when the channel changes) with the channel ("api" or "mcp").
func (s *Service) AuthenticateAPIKey(ctx context.Context, key, channel string) (APIIdentity, error) {
	if !wellFormed(key) {
		return APIIdentity{}, ErrAPIKeyInvalid
	}
	now := s.clock.Now()
	var id APIIdentity
	var keyRoles, person int32
	var status, access string
	var expires time.Time
	var revoked bool
	var used *time.Time
	var usedChannel string
	err := s.pool.QueryRow(ctx, `
		SELECT k.key_id::text, k.user_id::text, k.name, k.mode, k.roles, roles_at(u.user_id, u.roles, $2), u.status, k.expires_at,
		       k.revoked_at IS NOT NULL, k.last_used_at, coalesce(k.last_used_channel, ''), coalesce((SELECT api_access FROM school_settings), 'off')
		FROM api_keys k JOIN users u USING (user_id)
		WHERE k.key_hash = $1`, hashToken(key), now).
		Scan(&id.KeyID, &id.UserID, &id.Name, &id.Mode, &keyRoles, &person, &status, &expires, &revoked, &used, &usedChannel, &access)
	if errors.Is(err, pgx.ErrNoRows) {
		return APIIdentity{}, ErrAPIKeyInvalid
	}
	if err != nil {
		return APIIdentity{}, fmt.Errorf("auth: reading an API key: %w", err)
	}
	if revoked || !now.Before(expires) || status != string(StatusActive) {
		return APIIdentity{}, ErrAPIKeyInvalid
	}
	roles, reason := APIRoles(access, authz.Role(person), authz.Role(keyRoles))
	if reason != "" {
		return APIIdentity{}, &APIDisabledError{Reason: reason}
	}
	id.Roles = roles
	if used == nil || now.Sub(*used) >= apiKeyUsedEvery || usedChannel != channel {
		if _, err := s.pool.Exec(ctx, `
			UPDATE api_keys SET last_used_at = $2, last_used_channel = $3
			WHERE key_id = $1::uuid AND (last_used_at IS NULL OR last_used_at <= $4 OR last_used_channel IS DISTINCT FROM $3)`,
			id.KeyID, now, channel, now.Add(-apiKeyUsedEvery)); err != nil {
			return APIIdentity{}, fmt.Errorf("auth: writing the last use of an API key: %w", err)
		}
	}
	return id, nil
}

// SchoolYearOn names the school year that holds the day and its first and last day; ok is false when no school
// year holds it (the MCP tool whoami).
func (s *Service) SchoolYearOn(ctx context.Context, day time.Time) (name string, first, last time.Time, ok bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT name, lower(period), upper(period) - 1 FROM released_years WHERE period @> $1::date`,
		day.Format(time.DateOnly)).Scan(&name, &first, &last)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, time.Time{}, false, nil
	}
	if err != nil {
		return "", time.Time{}, time.Time{}, false, fmt.Errorf("auth: reading the school year: %w", err)
	}
	return name, first, last, true, nil
}

// RecordAPICall writes the audit row of a command made with a key whose service wrote none (audit.APICall): the
// method and the result code; the key's name comes from the call's audit.Trace.
func (s *Service) RecordAPICall(ctx context.Context, userID string, roles authz.Role, method, code string) error {
	if err := audit.Append(ctx, s.pool, s.clock.Now(), audit.Entry{
		ActorUserID: userID, ActorRoles: roles, Action: audit.APICall, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
		Field: method, After: code,
	}); err != nil {
		return fmt.Errorf("auth: recording an API call: %w", err)
	}
	return nil
}

// ForgetCommand removes the stored answer of a command key. The API gives every dry run a key of its own (a random UUID
// that no command can meet) because a service stores the answer of a preview under it; the dry run then leaves no row.
func (s *Service) ForgetCommand(ctx context.Context, key string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM processed_commands WHERE idempotency_key = $1::uuid`, key); err != nil {
		return fmt.Errorf("auth: forgetting a command key: %w", err)
	}
	return nil
}

// revokeAllAPIKeys revokes every valid key of the person (Alle Sitzungen abmelden) in the command's transaction.
func revokeAllAPIKeys(ctx context.Context, tx dbtx, userID string, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE api_keys SET revoked_at = $2, revoked_by = $1::uuid WHERE user_id = $1::uuid AND revoked_at IS NULL`, userID, now)
	return err
}

// APIAccessNarrowed tells, in the settings' transaction, each person whose valid key worked under the setting
// before and stops working under the one after (notice KindAPIAccessNarrowed with its neutral email). A setting that
// switches the access on or widens it tells nobody.
func APIAccessNarrowed(ctx context.Context, tx pgx.Tx, actorUserID, before, after string, now time.Time) error {
	if before == after {
		return nil
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT k.user_id::text, k.roles, roles_at(u.user_id, u.roles, $1)
		FROM api_keys k JOIN users u USING (user_id)
		WHERE k.revoked_at IS NULL AND k.expires_at > $1 AND u.status = 'ACTIVE'`, now)
	if err != nil {
		return fmt.Errorf("auth: reading the API keys: %w", err)
	}
	type held struct {
		user        string
		key, person int32
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (held, error) {
		var h held
		err := r.Scan(&h.user, &h.key, &h.person)
		return h, err
	})
	if err != nil {
		return fmt.Errorf("auth: reading the API keys: %w", err)
	}
	var told []string
	for _, h := range all {
		was, _ := APIRoles(before, authz.Role(h.person), authz.Role(h.key))
		is, _ := APIRoles(after, authz.Role(h.person), authz.Role(h.key))
		if was != 0 && is == 0 && !slices.Contains(told, h.user) {
			told = append(told, h.user)
		}
	}
	if len(told) == 0 {
		return nil
	}
	batch := notify.NewBatch(actorUserID, now)
	for _, user := range told {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindAPIAccessNarrowed, SubjectKind: notify.SubjectAccount, SubjectID: user,
			Params: notify.Params{Before: before, After: after}}, user); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// The payload of JobAPIKeyCreated and JobAPIKeyRevoked: message KeyJob { string user_id = 1; string key_id = 2;
// string actor_id = 3; }.
const (
	keyJobUser  protowire.Number = 1
	keyJobKey   protowire.Number = 2
	keyJobActor protowire.Number = 3
)

func encodeKeyJob(userID, keyID, actorID string) []byte {
	var b []byte
	for _, f := range []struct {
		n protowire.Number
		v string
	}{{keyJobUser, userID}, {keyJobKey, keyID}, {keyJobActor, actorID}} {
		if f.v != "" {
			b = protowire.AppendString(protowire.AppendTag(b, f.n, protowire.BytesType), f.v)
		}
	}
	return b
}

func decodeKeyJob(payload []byte) (userID, keyID, actorID string, err error) {
	for len(payload) > 0 {
		number, kind, n := protowire.ConsumeTag(payload)
		if n < 0 {
			return "", "", "", protowire.ParseError(n)
		}
		payload = payload[n:]
		if kind != protowire.BytesType {
			n = protowire.ConsumeFieldValue(number, kind, payload)
			if n < 0 {
				return "", "", "", protowire.ParseError(n)
			}
			payload = payload[n:]
			continue
		}
		value, n := protowire.ConsumeString(payload)
		if n < 0 {
			return "", "", "", protowire.ParseError(n)
		}
		payload = payload[n:]
		switch number {
		case keyJobUser:
			userID = value
		case keyJobKey:
			keyID = value
		case keyJobActor:
			actorID = value
		}
	}
	if userID == "" || keyID == "" {
		return "", "", "", errors.New("auth: a key job without its person or key")
	}
	return userID, keyID, actorID, nil
}

// sendAPIKeyCreated is the handler of JobAPIKeyCreated: the email "Ein API-Schlüssel wurde erstellt" with the key's
// name, its last day and what to do if it was not her; in any case (not mutable, PROFILES §3).
func (s *Service) sendAPIKeyCreated(ctx context.Context, job jobs.Job) error {
	userID, keyID, _, err := decodeKeyJob(job.Payload)
	if err != nil {
		s.log.Error("auth: an API key job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale, name string
	var expires time.Time
	err = s.pool.QueryRow(ctx, `
		SELECT u.email::text, u.first_name, u.preferred_locale, k.name, k.expires_at
		FROM api_keys k JOIN users u USING (user_id) WHERE k.key_id = $1::uuid AND k.user_id = $2::uuid`, keyID, userID).
		Scan(&email, &firstName, &locale, &name, &expires)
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
	// The last day the key works, in the school's time zone (it ends at the instant of its creation that day).
	params := map[string]string{"first_name": firstName, "school": school.ShortName, "name": name,
		"expires": expires.In(clock.Zurich).Format("02.01.2006"), "link": s.baseURL + apiKeysPath}
	return s.mailer.Send(ctx, notify.Message{To: []string{email}, Subject: i18n.T(l, i18n.MailAPIKeyCreatedSubject, params),
		Text: i18n.T(l, i18n.MailAPIKeyCreatedBody, params)})
}

// sendAPIKeyRevoked is the handler of JobAPIKeyRevoked: the email that the school admin revoked the key, naming her
// with her role ("Karin Tobler (Schulleitung)").
func (s *Service) sendAPIKeyRevoked(ctx context.Context, job jobs.Job) error {
	userID, keyID, actorID, err := decodeKeyJob(job.Payload)
	if err != nil {
		s.log.Error("auth: an API key job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale, name, status string
	var actorFirst, actorLast string
	var actorRoles int32
	err = s.pool.QueryRow(ctx, `
		SELECT u.email::text, u.first_name, u.preferred_locale, u.status, k.name,
		       coalesce(a.first_name, ''), coalesce(a.last_name, ''), coalesce(a.roles, 0)
		FROM api_keys k JOIN users u USING (user_id) LEFT JOIN users a ON a.user_id = NULLIF($3, '')::uuid
		WHERE k.key_id = $1::uuid AND k.user_id = $2::uuid`, keyID, userID, actorID).
		Scan(&email, &firstName, &locale, &status, &name, &actorFirst, &actorLast, &actorRoles)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != string(StatusActive)) {
		return nil
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	names, err := settings.ReadRoleNames(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	l := i18n.Parse(locale)
	params := map[string]string{"first_name": firstName, "school": school.ShortName, "name": name,
		"by": notify.By(l, names, actorFirst, actorLast, authz.Role(actorRoles)), "link": s.baseURL + apiKeysPath}
	return s.mailer.Send(ctx, notify.Message{To: []string{email}, Subject: i18n.T(l, i18n.MailAPIKeyRevokedSubject, params),
		Text: i18n.T(l, i18n.MailAPIKeyRevokedBody, params)})
}

// UserIdentity is the person of an active account as she is now (WhoAmI of a call with a key, which has no session).
func (s *Service) UserIdentity(ctx context.Context, userID string) (Identity, error) {
	id, err := scanIdentity(s.pool.QueryRow(ctx, `SELECT `+rolesAt(identityColumns, "$2")+` FROM users u WHERE u.user_id = $1::uuid AND u.status = 'ACTIVE'`, userID, s.clock.Now()))
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrNoSession
	}
	if err != nil {
		return Identity{}, fmt.Errorf("auth: reading the account: %w", err)
	}
	return id, nil
}
