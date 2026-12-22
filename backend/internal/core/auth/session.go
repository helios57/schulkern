package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Tokens are the two secrets of a session as the browser holds them
// (internal/httpapi sets them as the cookies __Host-session and
// __Host-refresh). Only their SHA-256 hashes are stored.
type Tokens struct {
	Session        string
	SessionExpires time.Time
	Refresh        string
	RefreshExpires time.Time
}

// sessionToken derives the session token of a generation from the refresh
// token: HMAC-SHA256 with the refresh token as the key.
//
// Why derived and not random: a refresh must be safe to run twice at the same
// time (two tabs, a reconnect next to a scheduled refresh). With a random
// token the second refresh would replace the first one's token, and the tab
// whose answer arrives last would hold a token the server no longer knows. Here
// both refreshes compute the same token for the same generation, and the
// generation moves on only when the token has used up half of its life. The
// refresh token cannot be computed from a session token (HMAC is one-way), and
// whoever holds the refresh token could ask for a session token anyway.
func sessionToken(refresh string, generation int) string {
	mac := hmac.New(sha256.New, []byte(refresh))
	mac.Write([]byte("schulkern session " + strconv.Itoa(generation)))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// openSession stores a new session of the user and returns its tokens and its ID. It also
// deletes the user's sessions whose refresh token has expired. The account's row comes first, as in
// every command that deletes sessions: an expired session that was never swept still has tickets, and
// its deletion must not wait on rows another command holds while that one waits on this one.
func openSession(ctx context.Context, tx dbtx, now time.Time, userID, method string) (Tokens, string, error) {
	if err := lockAccount(ctx, tx, userID); err != nil {
		return Tokens{}, "", err
	}
	// A demo session of a persona has no second factor to set up and stays possible.
	if method != MethodRecovery && method != MethodDemo {
		var recovering bool
		if err := tx.QueryRow(ctx, `SELECT `+RecoveringSQL+` FROM users u WHERE u.user_id = $1::uuid`, userID).Scan(&recovering); err != nil {
			return Tokens{}, "", err
		}
		if recovering {
			return Tokens{}, "", errRecovering
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM auth_sessions WHERE user_id = $1::uuid AND refresh_expires_at <= $2`, userID, now); err != nil {
		return Tokens{}, "", err
	}
	refresh := newToken()
	t := Tokens{
		Session:        sessionToken(refresh, 1),
		SessionExpires: now.Add(SessionTTL),
		Refresh:        refresh,
		RefreshExpires: now.Add(RefreshTTL),
	}
	var sessionID string
	// The device and browser of the request that opens it, for the session list (UJ-11.S1).
	d := deviceOf(ctx)
	err := tx.QueryRow(ctx, `
		INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at,
		                           generation, method, created_at, last_seen_at, device, browser)
		VALUES ($1::uuid, $2, $3, $4, $5, 1, $6, $7, $7, $8, $9)
		RETURNING session_id::text`,
		userID, hashToken(t.Session), t.SessionExpires, hashToken(t.Refresh), t.RefreshExpires, method, now, d.Device, d.Browser).Scan(&sessionID)
	if err != nil {
		return Tokens{}, "", err
	}
	// The person page shows the last sign-in (UJ-17.S4).
	_, err = tx.Exec(ctx, `UPDATE users SET last_sign_in_at = $2 WHERE user_id = $1::uuid`, userID, now)
	return t, sessionID, err
}

// Authenticate returns who a session token belongs to, with the session's ID. It returns ErrNoSession
// for an unknown, expired or ended session and for an account that is not
// active any more.
func (s *Service) Authenticate(ctx context.Context, session string) (Identity, error) {
	if len(session) != tokenLength {
		return Identity{}, ErrNoSession
	}
	id, err := scanSessionIdentity(s.pool.QueryRow(ctx, `
		SELECT `+sessionIdentityColumns+`
		FROM auth_sessions s JOIN users u USING (user_id)
		WHERE s.session_hash = $1 AND s.session_expires_at > $2 AND s.refresh_expires_at > $2 AND u.status = 'ACTIVE'`,
		hashToken(session), s.clock.Now()))
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrNoSession
	}
	if err != nil {
		return Identity{}, fmt.Errorf("auth: reading the session: %w", err)
	}
	return id, nil
}

// SignedIn is the name of the person whose session either token belongs to; ok is false without one. It only looks: the session is not used by
// it, so a page that asks again and again keeps nobody signed in.
func (s *Service) SignedIn(ctx context.Context, session, refresh string) (name string, ok bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT u.first_name || ' ' || u.last_name FROM auth_sessions s JOIN users u USING (user_id)
		WHERE (s.refresh_hash = $1 OR (s.session_hash = $2 AND s.session_expires_at > $3)) AND s.refresh_expires_at > $3 AND u.status = 'ACTIVE' LIMIT 1`,
		hashToken(refresh), hashToken(session), s.clock.Now()).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("auth: looking for a session: %w", err)
	}
	return name, true, nil
}

// Refresh renews the session token of the session a refresh token belongs to:
// for SessionTTL from now, never beyond the life of the refresh token. The
// refresh token itself stays as it is for its RefreshTTL. The row is locked
// for the transaction, so two refreshes of one session run one after the other
// and return the same session token (sessionToken); internal/httpapi also
// serialises them per session before they take a database connection.
func (s *Service) Refresh(ctx context.Context, refresh string) (Identity, Tokens, error) {
	if len(refresh) != tokenLength {
		return Identity{}, Tokens{}, ErrNoSession
	}
	var id Identity
	var tokens Tokens
	now := s.clock.Now()
	err := s.withTx(ctx, func(tx dbtx) error {
		var sessionID string
		var generation int
		var sessionExpires, refreshExpires time.Time
		err := tx.QueryRow(ctx, `
			SELECT session_id::text, generation, session_expires_at, refresh_expires_at
			FROM auth_sessions
			WHERE refresh_hash = $1 AND refresh_expires_at > $2
			FOR NO KEY UPDATE`, hashToken(refresh), now).Scan(&sessionID, &generation, &sessionExpires, &refreshExpires)
		if err != nil {
			return err
		}
		id, err = scanSessionIdentity(tx.QueryRow(ctx, `
			SELECT `+sessionIdentityColumns+`
			FROM auth_sessions s JOIN users u USING (user_id)
			WHERE s.session_id = $1::uuid AND u.status = 'ACTIVE'`, sessionID))
		if err != nil {
			return err
		}
		// A new token only when the current one has used up half of its life (or all of it): a
		// second refresh right after the first hands out the same token again.
		if sessionExpires.Sub(now) < SessionTTL/2 {
			generation++
		}
		if id.IdleMinutes > 0 {
			// On a shared tablet each use moves the end.
			refreshExpires = now.Add(time.Duration(id.IdleMinutes) * time.Minute)
		}
		tokens = Tokens{
			Session:        sessionToken(refresh, generation),
			SessionExpires: now.Add(SessionTTL),
			Refresh:        refresh,
			RefreshExpires: refreshExpires,
		}
		if tokens.SessionExpires.After(refreshExpires) {
			tokens.SessionExpires = refreshExpires
		}
		_, err = tx.Exec(ctx, `
			UPDATE auth_sessions
			SET generation = $2, session_hash = $3, session_expires_at = $4, last_seen_at = $5, refresh_expires_at = $6
			WHERE session_id = $1::uuid`, sessionID, generation, hashToken(tokens.Session), tokens.SessionExpires, now, refreshExpires)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, Tokens{}, ErrNoSession
	}
	if err != nil {
		return Identity{}, Tokens{}, fmt.Errorf("auth: refreshing the session: %w", err)
	}
	return id, tokens, nil
}

// SignOut ends the session that either token belongs to; a browser whose
// session cookie has expired still holds the refresh cookie. Unknown tokens
// end nothing and are no error.
//
// Its WebSocket tickets go with it (ON DELETE CASCADE), and the hook set with
// OnSessionEnd closes its open sockets (REQ-TECH-SEC-003).
func (s *Service) SignOut(ctx context.Context, session, refresh string) error {
	return s.endBrowser(ctx, session, refresh, "", "")
}

// BrowserAccount is the account whose session a browser holds, by either cookie; "" when it holds none.
func (s *Service) BrowserAccount(ctx context.Context, session, refresh string) (string, error) {
	if session == "" && refresh == "" {
		return "", nil
	}
	var account string
	err := s.pool.QueryRow(ctx, `SELECT user_id::text FROM auth_sessions WHERE session_hash = $1 OR refresh_hash = $2
		ORDER BY session_hash = $1 DESC LIMIT 1`, hashToken(session), hashToken(refresh)).Scan(&account)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("auth: whose session the browser holds: %w", err)
	}
	return account, nil
}

// EndOther ends the session a browser holds when it belongs to somebody else than userID, who signs in there now: the tabs of a browser
// share one connection, so hers would show the page of the one before her. The same person keeps what is open in her other tabs.
func (s *Service) EndOther(ctx context.Context, session, refresh, userID string) error {
	if session == "" && refresh == "" {
		return nil
	}
	return s.endBrowser(ctx, session, refresh, "", userID)
}

// endBrowser ends the session that either token or the ID names, but not one of the account keep.
func (s *Service) endBrowser(ctx context.Context, session, refresh, sessionID, keep string) error {
	var ended []string
	err := s.withTx(ctx, func(tx dbtx) error {
		// The accounts' rows first, in key order (lockAccount): the deletion cascades to the tickets. The
		// two tokens name one session; two different ones would name two accounts at most.
		var accounts []string
		if err := tx.QueryRow(ctx, `
			SELECT coalesce(array_agg(DISTINCT user_id::text ORDER BY user_id::text), '{}')
			FROM auth_sessions WHERE (session_hash = $1 OR refresh_hash = $2 OR session_id = NULLIF($4, '')::uuid) AND user_id::text <> $3`, hashToken(session), hashToken(refresh), keep, sessionID).Scan(&accounts); err != nil {
			return err
		}
		for _, userID := range accounts {
			if err := lockAccount(ctx, tx, userID); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `
			WITH gone AS (
				DELETE FROM auth_sessions WHERE (session_hash = $1 OR refresh_hash = $2 OR session_id = NULLIF($4, '')::uuid) AND user_id::text <> $3 RETURNING session_id)
			SELECT coalesce(array_agg(session_id::text), '{}') FROM gone`, hashToken(session), hashToken(refresh), keep, sessionID).Scan(&ended)
	})
	if err != nil {
		return fmt.Errorf("auth: ending the session: %w", err)
	}
	for _, id := range ended {
		s.sessionEnded(id)
	}
	return nil
}

// sessionIdentityColumns is identityColumns followed by the session's ID and what decides its
// state (State): whether the session has passed a second factor, whether the account owes one, and
// which it has. For a users row named u and an auth_sessions row named s.
var sessionIdentityColumns = identityColumns + `, s.session_id::text, s.second_factor_at IS NOT NULL, ` + HasFactorSQL + `,
	` + hasTOTPSQL + `,
	EXISTS (SELECT 1 FROM auth_passkeys k WHERE k.user_id = u.user_id), s.method = 'DEMO', coalesce(s.idle_minutes, 0), s.method = 'RECOVERY', ` + RecoveringSQL

// scanSessionIdentity reads sessionIdentityColumns.
func scanSessionIdentity(row pgx.Row) (Identity, error) {
	var id Identity
	var roles int32
	var passed bool
	err := row.Scan(&id.UserID, &id.Email, &id.FirstName, &id.LastName, &roles, &id.Locale, &id.SessionID, &passed, &id.HasFactor,
		&id.HasTOTP, &id.HasPasskey, &id.Demo, &id.IdleMinutes, &id.Recovered, &id.Recovering)
	id.Roles = authz.Role(roles)
	id.State = stateOf(id.Roles, passed, id.HasFactor)
	return id, err
}
