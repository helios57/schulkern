package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// TicketTTL is the life of a WebSocket ticket (REQ-TECH-SEC-003): it only has to survive the
// round trip from POST /auth/ws-ticket to the handshake.
const TicketTTL = 30 * time.Second

// sessionIsFull is stateOf(roles, passed, hasFactor) == StateFull in SQL, for an auth_sessions row s
// and a users row u; staff is the placeholder ("$6") that carries authz.StaffRoles.
func sessionIsFull(staff string) string {
	return `(s.second_factor_at IS NOT NULL OR (u.roles & ` + staff + ` = 0 AND NOT EXISTS (
		SELECT 1 FROM auth_totp t WHERE t.user_id = u.user_id AND t.confirmed_at IS NOT NULL)))`
}

// Tickets is the PostgreSQL TicketStore of wsgrpc (AGENTS.md §5): single-use 256-bit tickets,
// stored as SHA-256 hashes, bound to a session and its roles, redeemed with DELETE … RETURNING.
// Every instant comes from the injected clock.
type Tickets struct{ s *Service }

var _ wsgrpc.TicketStore = Tickets{}

// Tickets returns the ticket store of the session engine.
func (s *Service) Tickets() Tickets { return Tickets{s: s} }

// IssueTicket mints a ticket for the session an identity was read from (Authenticate). A session
// that still needs its second factor gets none (ErrSecondFactorRequired): without a socket no RPC
// works (UJ-01.S3).
func (s *Service) IssueTicket(ctx context.Context, id Identity) (string, error) {
	if id.State != StateFull {
		return "", ErrSecondFactorRequired
	}
	return s.Tickets().Issue(ctx, wsgrpc.TicketClaims{Subject: id.UserID, SessionID: id.SessionID, Roles: id.Roles.Names()}, TicketTTL)
}

// Issue stores a ticket for claims.SessionID with the roles of claims.Roles. A ttl of zero, or
// one over TicketTTL, is TicketTTL. It also deletes the tickets that have expired.
func (t Tickets) Issue(ctx context.Context, claims wsgrpc.TicketClaims, ttl time.Duration) (string, error) {
	roles := authz.ParseRoles(claims.Roles)
	if claims.SessionID == "" || !roles.Valid() {
		return "", errors.New("auth: a ticket needs a session and its roles")
	}
	if ttl <= 0 || ttl > TicketTTL {
		ttl = TicketTTL
	}
	now := t.s.clock.Now()
	ticket := newToken()
	err := t.s.withTx(ctx, func(tx dbtx) error {
		// The account's row is held FOR SHARE until this commits: ActivateTOTP takes it FOR NO KEY UPDATE
		// before it deletes the other sessions' tickets, so a ticket is either deleted by it or written
		// after it and then refused below (the second statement reads what the activation committed).
		// It is taken first, before any ticket row is touched, so the two never wait on each other in
		// opposite orders. A session that has ended, expired or whose account is not active is no session.
		var locked string
		err := tx.QueryRow(ctx, `
			SELECT u.user_id::text FROM users u
			WHERE u.user_id = (SELECT user_id FROM auth_sessions WHERE session_id = $1::uuid AND refresh_expires_at > $2)
			  AND u.status = 'ACTIVE' FOR SHARE`, claims.SessionID, now).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		// Then the session itself (users first, then the session: the order of every command that ends
		// sessions): it cannot be deleted until this commits, so the insert below finds it.
		var held string
		err = tx.QueryRow(ctx, `SELECT session_id::text FROM auth_sessions WHERE session_id = $1::uuid FOR KEY SHARE`, claims.SessionID).Scan(&held)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		// Expired tickets go in passing; one another transaction is deleting is left to it.
		if _, err := tx.Exec(ctx, `
			DELETE FROM auth_ws_tickets WHERE ticket_hash IN (
				SELECT ticket_hash FROM auth_ws_tickets WHERE expires_at <= $1 FOR UPDATE SKIP LOCKED)`, now); err != nil {
			return err
		}
		// Written only while the session is still full, by the rule of stateOf.
		tag, err := tx.Exec(ctx, `
			INSERT INTO auth_ws_tickets (ticket_hash, session_id, roles, created_at, expires_at)
			SELECT $1, s.session_id, $3, $4, $5
			FROM auth_sessions s JOIN users u USING (user_id)
			WHERE s.session_id = $2::uuid AND u.status = 'ACTIVE' AND s.refresh_expires_at > $4 AND `+sessionIsFull("$6"),
			hashToken(ticket), claims.SessionID, int32(roles), now, now.Add(ttl), int32(authz.StaffRoles))
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			// Not full, or no session any more (the account was locked since the lock above): which one?
			var alive bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM auth_sessions s JOIN users u USING (user_id)
				               WHERE s.session_id = $1::uuid AND u.status = 'ACTIVE' AND s.refresh_expires_at > $2)`,
				claims.SessionID, now).Scan(&alive); err != nil {
				return err
			}
			if !alive {
				return ErrNoSession
			}
			return ErrSecondFactorRequired
		}
		return nil
	})
	if errors.Is(err, ErrSecondFactorRequired) || errors.Is(err, ErrNoSession) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("auth: issuing a ticket: %w", err)
	}
	return ticket, nil
}

// Redeem consumes a ticket: of two redemptions of the same ticket, exactly one finds the row. An
// unknown, used or expired ticket, and one whose session or account has ended since, is
// wsgrpc.ErrTicketInvalid; which of these it was is not told.
func (t Tickets) Redeem(ctx context.Context, ticket string) (*wsgrpc.TicketClaims, error) {
	if len(ticket) != tokenLength {
		return nil, wsgrpc.ErrTicketInvalid
	}
	now := t.s.clock.Now()
	var (
		claims  wsgrpc.TicketClaims
		roles   int32
		expires time.Time
		active  bool
		full    bool
	)
	// The row goes whatever it holds: an expired ticket is used up too.
	err := t.s.pool.QueryRow(ctx, `
		DELETE FROM auth_ws_tickets t
		USING auth_sessions s, users u
		WHERE t.ticket_hash = $1 AND s.session_id = t.session_id AND u.user_id = s.user_id
		RETURNING u.user_id::text, s.session_id::text, roles_at(u.user_id, t.roles, $2), t.expires_at,
		          u.status = 'ACTIVE' AND s.refresh_expires_at > $2, `+sessionIsFull("$3"),
		hashToken(ticket), now, int32(authz.StaffRoles)).Scan(&claims.Subject, &claims.SessionID, &roles, &expires, &active, &full)
	if errors.Is(err, pgx.ErrNoRows) {
		return t.s.redeemDevice(ctx, ticket, now)
	}
	if err != nil {
		return nil, fmt.Errorf("auth: redeeming a ticket: %w", err)
	}
	// A session that needs its second factor opens no socket, whatever the ticket was written as.
	if !now.Before(expires) || !active || !full {
		return nil, wsgrpc.ErrTicketInvalid
	}
	claims.Roles = authz.Role(roles).Names()
	claims.ExpiresAt = expires
	return &claims, nil
}

// SessionIdentity returns who a live session belongs to, by the session's ID (the principal of a
// socket). ErrNoSession when the session has ended or the account is not active any more.
func (s *Service) SessionIdentity(ctx context.Context, sessionID string) (Identity, error) {
	id, err := scanSessionIdentity(s.pool.QueryRow(ctx, `
		SELECT `+identityAt("$2")+`
		FROM auth_sessions s JOIN users u USING (user_id)
		WHERE s.session_id = $1::uuid AND s.refresh_expires_at > $2 AND u.status = 'ACTIVE'`,
		sessionID, s.clock.Now()))
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrNoSession
	}
	if err != nil {
		return Identity{}, fmt.Errorf("auth: reading the session: %w", err)
	}
	return id, nil
}

// DropTickets deletes the unused WebSocket tickets of an account in the caller's transaction (REQ-TECH-SEC-003, UJ-10.E3): whoever changes
// what a person may see leaves her no ticket from before. It takes the account's row first (the lock order), so a ticket that is being
// written is deleted too, or is written after the change.
func DropTickets(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, userID string) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, userID); err != nil {
		return fmt.Errorf("auth: locking an account: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM auth_ws_tickets t USING auth_sessions s WHERE t.session_id = s.session_id AND s.user_id = $1::uuid`, userID); err != nil {
		return fmt.Errorf("auth: deleting tickets: %w", err)
	}
	return nil
}
