package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// The demo sign-in of the public demo instance (REQ-TECH-QA-012, UJ-13.S11, E7, E8): a visitor picks a
// demo profile and gets a session of that persona without sign-in link, email or second factor. It
// exists only when the installation runs with SCHULKERN_DEMO=1 (Options.Demo, never in production);
// otherwise every call returns ErrDemoOff, and internal/httpapi registers no route for it either.

var (
	// ErrDemoOff means the installation is not a demo instance.
	ErrDemoOff = errors.New("auth: the demo mode is off")
	// ErrNoDemoProfile means no active account has the persona's address: an unknown persona, one
	// bound to a tester (its account has the tester's address) or one that is locked.
	ErrNoDemoProfile = errors.New("auth: no demo profile for this persona")
)

const (
	// MethodDemo is the sign-in method of a demo session (auth_sessions.method).
	MethodDemo = "DEMO"
	// DemoSessionTTL is the life of a demo session as a whole (its refresh token).
	DemoSessionTTL = 24 * time.Hour
	// MaxDemoSessions is how many demo sessions exist at most: a demo sign-in ends the oldest beyond
	// it, so a script cannot fill the session table, and nobody is ever refused a demo sign-in.
	MaxDemoSessions = 200
)

// DemoProfiles returns the active accounts among the addresses, in the order given; an address
// without an active account is left out. The addresses are the demo personas' (internal/seed).
func (s *Service) DemoProfiles(ctx context.Context, emails []string) ([]Identity, error) {
	if !s.demo {
		return nil, ErrDemoOff
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+identityColumns+`
		FROM unnest($1::text[]) WITH ORDINALITY AS wanted(email, position)
		JOIN users u ON u.email = wanted.email::citext
		WHERE u.status = 'ACTIVE'
		ORDER BY wanted.position`, emails)
	if err != nil {
		return nil, fmt.Errorf("auth: reading the demo profiles: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Identity, error) { return scanIdentity(row) })
	if err != nil {
		return nil, fmt.Errorf("auth: reading the demo profiles: %w", err)
	}
	return out, nil
}

// DemoSignIn opens a session for the active account with the address: a session of method DEMO
// whose second factor counts as passed, so a staff persona is FULL at once. The session holds the
// account's roles and nothing more; it ends like any other (sign-out, demo-reset), after
// DemoSessionTTL at the latest, or when MaxDemoSessions newer demo sessions exist.
func (s *Service) DemoSignIn(ctx context.Context, email string) (Identity, Tokens, error) {
	if !s.demo {
		return Identity{}, Tokens{}, ErrDemoOff
	}
	address, err := NormalizeEmail(email)
	if err != nil {
		return Identity{}, Tokens{}, ErrNoDemoProfile
	}
	var id Identity
	var tokens Tokens
	var ended []string
	now := s.clock.Now()
	err = s.withTx(ctx, func(tx dbtx) error {
		var userID string
		if err := tx.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1 AND status = 'ACTIVE'`, address).Scan(&userID); err != nil {
			return err
		}
		// The sweep below deletes demo sessions of other personas too, so their accounts are locked with
		// this one, in key order, before any session row (lockAccount): two demo sign-ins of different
		// personas then cannot each hold one and want the other.
		if _, err := tx.Exec(ctx, `
			SELECT 1 FROM users WHERE user_id = $1::uuid OR user_id IN (SELECT user_id FROM auth_sessions WHERE method = 'DEMO')
			ORDER BY user_id FOR NO KEY UPDATE`, userID); err != nil {
			return err
		}
		var sessionID string
		if tokens, sessionID, err = openSession(ctx, tx, now, userID, MethodDemo); err != nil {
			return err
		}
		tokens.RefreshExpires = now.Add(DemoSessionTTL)
		if _, err := tx.Exec(ctx, `UPDATE auth_sessions SET second_factor_at = $2, refresh_expires_at = $3 WHERE session_id = $1::uuid`,
			sessionID, now, tokens.RefreshExpires); err != nil {
			return err
		}
		// The expired demo sessions go, and the oldest beyond the cap.
		if err := tx.QueryRow(ctx, `
			WITH gone AS (
				DELETE FROM auth_sessions
				WHERE method = 'DEMO' AND (refresh_expires_at <= $1 OR session_id IN (
					SELECT session_id FROM auth_sessions WHERE method = 'DEMO' AND session_id <> $2::uuid
					ORDER BY created_at DESC, session_id DESC OFFSET $3))
				RETURNING session_id)
			SELECT coalesce(array_agg(session_id::text), '{}') FROM gone`, now, sessionID, MaxDemoSessions-1).Scan(&ended); err != nil {
			return err
		}
		id, err = scanSessionIdentity(tx.QueryRow(ctx, `
			SELECT `+sessionIdentityColumns+` FROM auth_sessions s JOIN users u USING (user_id) WHERE s.session_id = $1::uuid`, sessionID))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, Tokens{}, ErrNoDemoProfile
	}
	if err != nil {
		return Identity{}, Tokens{}, fmt.Errorf("auth: opening a demo session: %w", err)
	}
	for _, ended := range ended {
		s.sessionEnded(ended)
	}
	return id, tokens, nil
}
