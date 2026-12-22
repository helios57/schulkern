package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// One browser has one session. Its tabs share the cookies and, per account, one socket: a second session beside the one of the cookies would
// go on living in a tab, whoever signs in or out there afterwards.

// OneSession makes the session that a sign-in just opened (id) the only one of its browser, which held the two tokens, or the session
// formerID, before. The session of somebody else ends. Her own full session is renewed: it takes the tokens, the method and the times of the
// new one, which is deleted, and keeps its ID, so the socket of her other tabs stays open and what is typed there stays; the tokens it had
// are dead. id then names the renewed session. While the new session still owes its second factor nothing of this happens to her full
// session: the new one remembers it, and passSession joins the two.
//
// The caller takes the new session back when this fails.
func (s *Service) OneSession(ctx context.Context, id *Identity, session, refresh, formerID string) error {
	var ended []string
	kept := id.SessionID
	err := s.withTx(ctx, func(tx dbtx) error {
		held, err := heldBy(ctx, tx, session, refresh, formerID, id.SessionID)
		if err != nil || len(held) == 0 {
			return err
		}
		// Her full session, read under the lock of her account: at most one, and neither one that is over nor one that owes its factor.
		full := ""
		for _, h := range held {
			o, err := scanSessionIdentity(tx.QueryRow(ctx, `SELECT `+sessionIdentityColumns+` FROM auth_sessions s JOIN users u USING (user_id)
				WHERE s.session_id = $1::uuid AND s.user_id = $2::uuid AND s.refresh_expires_at > $3`, h, id.UserID, s.clock.Now()))
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err == nil && o.State == StateFull && full == "" {
				full = h
			}
		}
		for _, h := range held {
			if h != full {
				ended = append(ended, h)
			}
		}
		if err := endSessions(ctx, tx, ended); err != nil {
			return err
		}
		switch {
		case full == "":
			return nil
		case id.State != StateFull:
			_, err := tx.Exec(ctx, `UPDATE auth_sessions SET former_session_id = $2::uuid WHERE session_id = $1::uuid`, id.SessionID, full)
			return err
		}
		kept = full
		return renewSession(ctx, tx, full, id.SessionID)
	})
	if err != nil {
		return fmt.Errorf("auth: one session per browser: %w", err)
	}
	id.SessionID = kept
	for _, e := range ended {
		s.sessionEnded(e)
	}
	return nil
}

// heldBy are the sessions a browser holds by either token, or the one named, each with the one it remembers, but not the session except. The
// accounts' rows are locked first, in key order (lockAccount), the one of except with them.
func heldBy(ctx context.Context, tx dbtx, session, refresh, named, except string) ([]string, error) {
	const held = `
		WITH held AS (
			SELECT session_id, former_session_id FROM auth_sessions
			WHERE (session_hash = $1 OR refresh_hash = $2 OR session_id = NULLIF($3, '')::uuid) AND session_id IS DISTINCT FROM NULLIF($4, '')::uuid),
		all_held AS (SELECT session_id FROM held UNION SELECT former_session_id FROM held WHERE former_session_id IS NOT NULL)`
	args := []any{hashToken(session), hashToken(refresh), named, except}
	if _, err := tx.Exec(ctx, held+` SELECT 1 FROM users WHERE user_id IN (
		SELECT user_id FROM auth_sessions WHERE session_id IN (SELECT session_id FROM all_held) OR session_id = NULLIF($4, '')::uuid)
		ORDER BY user_id FOR NO KEY UPDATE`, args...); err != nil {
		return nil, err
	}
	var ids []string
	err := tx.QueryRow(ctx, held+` SELECT coalesce(array_agg(session_id::text ORDER BY session_id), '{}') FROM all_held`, args...).Scan(&ids)
	return ids, err
}

// endSessions deletes sessions of locked accounts; their tickets go with them.
func endSessions(ctx context.Context, tx dbtx, ids []string) error {
	_, err := tx.Exec(ctx, `DELETE FROM auth_sessions WHERE session_id = ANY($1::uuid[])`, append([]string{}, ids...))
	return err
}

// renewSession gives the session kept what a new sign-in of the same account opened, and deletes the row of that sign-in. The account is locked.
func renewSession(ctx context.Context, tx dbtx, kept, opened string) error {
	var sessionHash, refreshHash []byte
	var sessionExpires, refreshExpires, created, seen time.Time
	var generation int
	var method, device, browser string
	var factor *time.Time
	var idle *int
	err := tx.QueryRow(ctx, `DELETE FROM auth_sessions WHERE session_id = $1::uuid
		RETURNING session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at, idle_minutes, device, browser`, opened).
		Scan(&sessionHash, &sessionExpires, &refreshHash, &refreshExpires, &generation, &method, &created, &seen, &factor, &idle, &device, &browser)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoSession
	}
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE auth_sessions SET session_hash = $2, session_expires_at = $3, refresh_hash = $4, refresh_expires_at = $5, generation = $6,
		method = $7, created_at = $8, last_seen_at = $9, second_factor_at = $10, idle_minutes = $11, device = $12, browser = $13, former_session_id = NULL
		WHERE session_id = $1::uuid`, kept, sessionHash, sessionExpires, refreshHash, refreshExpires, generation, method, created, seen, factor, idle, device, browser)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrNoSession
	}
	return err
}
