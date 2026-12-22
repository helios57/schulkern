package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Sign-in with Google and Microsoft (REQ-CUST-GOV-001, REQ-TECH-SEC-001; AUTH-AND-SECURITY §1;
// UJ-01.S2, S7, E1, E10). Ported from lernja-identity/internal/handlers/oauth.go and
// internal/store/oauth_state.go: the PKCE verifier stays on the server, the state is single use
// (DELETE … RETURNING) and valid 10 minutes. Changed: the state row also holds the nonce and the
// hash of a binding cookie of the browser that started (a link sent to someone else fails), every
// instant comes from the injected clock, and no account is ever created or found by address: a
// provider account is only connected from a signed-in session whose address it carries (the
// invitation's method step, after the invitation proved the mailbox), and a sign-in finds the
// account only through that connection. Everything else is the one answer ErrNotInvited.

const (
	// OAuthStateTTL is how long a started sign-in waits for the provider's answer.
	OAuthStateTTL = 10 * time.Minute
	// JobProviderNotice mails a person that a provider account was connected to hers.
	JobProviderNotice = "auth.provider_notice"
	// OAuthCallbackPath is the provider's way back, with the provider's name in lower case.
	OAuthCallbackPath = "/auth/oauth/%s/callback"
)

var (
	// ErrProviderOff means the provider is not configured or the school has switched it off.
	ErrProviderOff = errors.New("auth: the sign-in provider is not available")
	// ErrNotInvited means the provider's account is not connected to an account of the school (or,
	// for a connection, carries another address, belongs to another account or to another tenant).
	// One answer for all of them: it tells nobody whether an account exists.
	ErrNotInvited = errors.New("auth: account not invited")
	// ErrOAuthFailed means the attempt did not go through: an unknown, used or expired state, a
	// browser that did not start it, a cancelled sign-in, or a provider that did not answer.
	ErrOAuthFailed = errors.New("auth: the sign-in with the provider failed")
)

// OAuthStart is a started attempt: where the browser goes, and the value of its binding cookie.
type OAuthStart struct {
	URL     string
	Browser string
}

// OAuthResult is a finished attempt: the person, and for a sign-in the new session's tokens (nil
// for a connection, which keeps the session that asked for it).
type OAuthResult struct {
	Identity Identity
	Tokens   *Tokens
}

// OAuthProviders returns the names of the configured providers (oidc.Google, oidc.Microsoft), in
// the order the login page shows them: the school account first.
func (s *Service) OAuthProviders() []string {
	var names []string
	for _, name := range []string{oidc.Microsoft, oidc.Google} {
		if s.oauth[name] != nil {
			names = append(names, name)
		}
	}
	return names
}

// ProvidersOn returns the configured providers the school has switched on (settings, UJ-17.S22).
func (s *Service) ProvidersOn(ctx context.Context) ([]string, error) {
	var google, microsoft bool
	err := s.pool.QueryRow(ctx, `SELECT sign_in_google, sign_in_microsoft FROM school_settings`).Scan(&google, &microsoft)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("auth: reading the sign-in settings: %w", err)
	}
	var on []string
	for _, name := range s.OAuthProviders() {
		if name == oidc.Google && google || name == oidc.Microsoft && microsoft {
			on = append(on, name)
		}
	}
	return on, nil
}

func (s *Service) providerOn(ctx context.Context, name string) (*oidc.Client, error) {
	client := s.oauth[name]
	if client == nil {
		return nil, ErrProviderOff
	}
	on, err := s.ProvidersOn(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range on {
		if n == name {
			return client, nil
		}
	}
	return nil, ErrProviderOff
}

func (s *Service) redirectURI(name string) string {
	return s.baseURL + fmt.Sprintf(OAuthCallbackPath, strings.ToLower(name))
}

// StartOAuth starts a sign-in with a provider, or with link set a connection of the provider to
// the account of that session (a full session, or a staff session before its second factor: the
// invitation's method step; never a demo session, whose persona every visitor shares). session and refresh are the cookies this browser
// holds: the provider sends it back without them, and a session of another person there ends with the sign-in.
func (s *Service) StartOAuth(ctx context.Context, name string, link *Identity, session, refresh string) (OAuthStart, error) {
	client, err := s.providerOn(ctx, name)
	if err != nil {
		return OAuthStart{}, err
	}
	var linkSession *string
	if link != nil {
		if link.State != StateFull && link.State != StateSetupRequired {
			return OAuthStart{}, ErrWrongState
		}
		var method string
		if err := s.pool.QueryRow(ctx, `SELECT method FROM auth_sessions WHERE session_id = $1::uuid`, link.SessionID).Scan(&method); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return OAuthStart{}, ErrNoSession
			}
			return OAuthStart{}, fmt.Errorf("auth: reading the session: %w", err)
		}
		if method == "DEMO" {
			return OAuthStart{}, ErrDemoSession
		}
		linkSession = &link.SessionID
	}
	state, verifier, nonce, browser := newToken(), newToken(), newToken(), newToken()
	now := s.clock.Now()
	var former *string
	err = s.withTx(ctx, func(tx dbtx) error {
		// Whom this browser belongs to so far: held like the session of a connection, below.
		if link == nil && (session != "" || refresh != "") {
			var held string
			switch err := tx.QueryRow(ctx, `SELECT session_id::text FROM auth_sessions WHERE session_hash = $1 OR refresh_hash = $2
				ORDER BY session_hash = $1 DESC LIMIT 1 FOR KEY SHARE`, hashToken(session), hashToken(refresh)).Scan(&held); {
			case err == nil:
				former = &held
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		// The session first (the lock order): its row is held FOR KEY SHARE, as the insert's foreign key
		// would, before the cascade children are swept; a session deleted meanwhile is none.
		if linkSession != nil {
			var held string
			if err := tx.QueryRow(ctx, `SELECT session_id::text FROM auth_sessions WHERE session_id = $1::uuid FOR KEY SHARE`, *linkSession).Scan(&held); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrNoSession
				}
				return err
			}
		}
		// Attempts nobody finished go in passing: the table holds at most 10 minutes of starts.
		if _, err := tx.Exec(ctx, `
			DELETE FROM auth_oauth_states WHERE state_hash IN (
				SELECT state_hash FROM auth_oauth_states WHERE expires_at <= $1 FOR UPDATE SKIP LOCKED)`, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO auth_oauth_states (state_hash, provider, code_verifier, nonce, browser_hash, link_session_id, expires_at, former_session_id)
			VALUES ($1, $2, $3, $4, $5, $6::uuid, $7, $8::uuid)`,
			hashToken(state), name, verifier, nonce, hashToken(browser), linkSession, now.Add(OAuthStateTTL), former)
		return err
	})
	if errors.Is(err, ErrNoSession) {
		return OAuthStart{}, err
	}
	if err != nil {
		return OAuthStart{}, fmt.Errorf("auth: storing an OAuth state: %w", err)
	}
	return OAuthStart{URL: client.AuthorizationURL(s.redirectURI(name), state, nonce, verifier), Browser: browser}, nil
}

// CompleteOAuth finishes an attempt when the provider sends the browser back: it redeems the state
// (once, within OAuthStateTTL, by the browser that started it), trades the code for the ID token
// and verifies it (oidc), then either connects the provider account to the session's account or
// opens a session for the account it is connected to. providerError is the provider's error
// parameter ("" for none).
func (s *Service) CompleteOAuth(ctx context.Context, name, state, code, browser, providerError string) (OAuthResult, error) {
	client := s.oauth[name]
	if client == nil {
		return OAuthResult{}, ErrProviderOff
	}
	if len(state) != tokenLength {
		return OAuthResult{}, ErrOAuthFailed
	}
	now := s.clock.Now()
	var provider, verifier, nonce string
	var browserHash []byte
	var linkSession, former *string
	err := s.pool.QueryRow(ctx, `
		DELETE FROM auth_oauth_states WHERE state_hash = $1 AND expires_at > $2
		RETURNING provider, code_verifier, nonce, browser_hash, link_session_id::text, former_session_id::text`, hashToken(state), now).
		Scan(&provider, &verifier, &nonce, &browserHash, &linkSession, &former)
	if errors.Is(err, pgx.ErrNoRows) {
		return OAuthResult{}, ErrOAuthFailed
	}
	if err != nil {
		return OAuthResult{}, fmt.Errorf("auth: redeeming an OAuth state: %w", err)
	}
	if provider != name || subtle.ConstantTimeCompare(browserHash, hashToken(browser)) != 1 || providerError != "" || code == "" {
		return OAuthResult{}, ErrOAuthFailed
	}
	// The school may have switched the provider off since the start.
	if _, err := s.providerOn(ctx, name); err != nil {
		return OAuthResult{}, err
	}
	who, err := client.Exchange(ctx, code, s.redirectURI(name), verifier, nonce)
	switch {
	case errors.Is(err, oidc.ErrToken):
		return OAuthResult{}, ErrNotInvited
	case err != nil:
		s.log.Warn("auth: an OAuth sign-in did not reach the provider", "class", "provider")
		return OAuthResult{}, ErrOAuthFailed
	}
	if linkSession != nil {
		id, err := s.linkProvider(ctx, name, who, *linkSession, now)
		return OAuthResult{Identity: id}, err
	}
	id, tokens, err := s.signInWithProvider(ctx, name, who, now)
	if err != nil {
		return OAuthResult{}, err
	}
	// The session of another person in this browser ends, as with every sign-in (EndOther); when that fails, this one does not begin.
	if former != nil {
		if err := s.endBrowser(ctx, "", "", *former, id.UserID); err != nil {
			return OAuthResult{}, errors.Join(err, s.SignOut(ctx, tokens.Session, tokens.Refresh))
		}
	}
	return OAuthResult{Identity: id, Tokens: &tokens}, nil
}

// linkProvider connects the provider account to the account of the session that started the
// attempt: only when the token's address is the account's, and the provider account is not
// connected to another account. The person gets an email about the new method.
func (s *Service) linkProvider(ctx context.Context, name string, who oidc.Identity, sessionID string, now time.Time) (Identity, error) {
	var id Identity
	err := s.withTx(ctx, func(tx dbtx) error {
		var err error
		id, err = scanSessionIdentity(tx.QueryRow(ctx, `
			SELECT `+sessionIdentityColumns+`
			FROM auth_sessions s JOIN users u USING (user_id)
			WHERE s.session_id = $1::uuid AND s.refresh_expires_at > $2 AND u.status = 'ACTIVE'
			FOR UPDATE OF u`, sessionID, now))
		if err != nil {
			return err
		}
		if id.State != StateFull && id.State != StateSetupRequired {
			return ErrNotInvited
		}
		email, err := NormalizeEmail(who.Email)
		if err != nil || email != strings.ToLower(id.Email) {
			return ErrNotInvited
		}
		var owner string
		err = tx.QueryRow(ctx, `SELECT user_id::text FROM auth_oauth_links WHERE provider = $1 AND subject = $2 FOR UPDATE`,
			name, who.Subject).Scan(&owner)
		switch {
		case err == nil && owner != id.UserID:
			return ErrNotInvited
		case err == nil:
			return nil // connected already
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		// Another account of this provider replaces the earlier one.
		if _, err := tx.Exec(ctx, `DELETE FROM auth_oauth_links WHERE user_id = $1::uuid AND provider = $2`, id.UserID, name); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO auth_oauth_links (provider, subject, user_id, linked_at) VALUES ($1, $2, $3::uuid, $4)`,
			name, who.Subject, id.UserID, now); err != nil {
			return err
		}
		return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobProviderNotice, Payload: encodeProviderJob(id.UserID, name)})
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Identity{}, ErrNoSession
	case errors.Is(err, ErrNotInvited):
		return Identity{}, ErrNotInvited
	case err != nil:
		return Identity{}, fmt.Errorf("auth: connecting a provider: %w", err)
	}
	s.wake()
	return id, nil
}

// signInWithProvider opens a session for the active account the provider account is connected to.
// A staff session then still needs its second factor (State), as after a sign-in link.
func (s *Service) signInWithProvider(ctx context.Context, name string, who oidc.Identity, now time.Time) (Identity, Tokens, error) {
	var id Identity
	var tokens Tokens
	err := s.withTx(ctx, func(tx dbtx) error {
		var userID string
		if err := tx.QueryRow(ctx, `
			SELECT u.user_id::text FROM auth_oauth_links l JOIN users u USING (user_id)
			WHERE l.provider = $1 AND l.subject = $2 AND u.status = 'ACTIVE'`, name, who.Subject).Scan(&userID); err != nil {
			return err
		}
		var sessionID string
		var err error
		if tokens, sessionID, err = openSession(ctx, tx, now, userID, name); err != nil {
			return err
		}
		id, err = scanSessionIdentity(tx.QueryRow(ctx, `
			SELECT `+sessionIdentityColumns+` FROM auth_sessions s JOIN users u USING (user_id) WHERE s.session_id = $1::uuid`, sessionID))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, Tokens{}, ErrNotInvited
	}
	if err != nil {
		return Identity{}, Tokens{}, fmt.Errorf("auth: signing in with a provider: %w", err)
	}
	return id, tokens, nil
}

// The payload of JobProviderNotice in Protobuf wire format:
// message ProviderNoticeJob { string user_id = 1; string provider = 2; }, as slice 1C.4 rolled it out
// (jobs queued before an upgrade must decode; field 3 of UserJob holds the ended sessions of 1C.3).
const providerJobName protowire.Number = 2

func encodeProviderJob(userID, provider string) []byte {
	b := encodeUserJob(userID)
	return protowire.AppendString(protowire.AppendTag(b, providerJobName, protowire.BytesType), provider)
}

func decodeProviderJob(payload []byte) (userID, provider string, err error) {
	userID, _, err = decodeUserJob(payload)
	if err != nil {
		return "", "", err
	}
	for len(payload) > 0 {
		number, kind, n := protowire.ConsumeTag(payload)
		if n < 0 {
			return "", "", protowire.ParseError(n)
		}
		payload = payload[n:]
		if number == providerJobName && kind == protowire.BytesType {
			value, n := protowire.ConsumeString(payload)
			if n < 0 {
				return "", "", protowire.ParseError(n)
			}
			provider, payload = value, payload[n:]
			continue
		}
		n = protowire.ConsumeFieldValue(number, kind, payload)
		if n < 0 {
			return "", "", protowire.ParseError(n)
		}
		payload = payload[n:]
	}
	if provider != oidc.Google && provider != oidc.Microsoft {
		return "", "", errors.New("auth: the job names no provider")
	}
	return userID, provider, nil
}

// sendProviderNotice is the handler of JobProviderNotice: the email that tells the person that a
// Google or Microsoft account now signs her in, with what to do if it was not her.
func (s *Service) sendProviderNotice(ctx context.Context, job jobs.Job) error {
	userID, provider, err := decodeProviderJob(job.Payload)
	if err != nil {
		s.log.Error("auth: a provider notice job cannot be read", "class", "payload")
		return nil
	}
	var email, firstName, locale string
	err = s.pool.QueryRow(ctx, `SELECT email::text, first_name, preferred_locale FROM users WHERE user_id = $1::uuid`, userID).
		Scan(&email, &firstName, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return jobs.Classify("database", err)
	}
	school, err := settings.ReadSchool(ctx, s.pool)
	if err != nil {
		return jobs.Classify("database", err)
	}
	l := i18n.Parse(locale)
	method := i18n.T(l, i18n.MethodGoogle, nil)
	if provider == oidc.Microsoft {
		method = i18n.T(l, i18n.MethodMicrosoft, nil)
	}
	params := map[string]string{"first_name": firstName, "school": school.ShortName, "method": method, "link": s.baseURL + "/login"}
	return s.mailer.Send(ctx, notify.Message{
		To:      []string{email},
		Subject: i18n.T(l, i18n.MailProviderLinkedSubject, params),
		Text:    i18n.T(l, i18n.MailProviderLinkedBody, params),
	})
}
