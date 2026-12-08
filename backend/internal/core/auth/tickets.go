package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// TicketTTL is the life of a WebSocket ticket (REQ-TECH-SEC-003): it only has to survive the
// round trip from POST /auth/ws-ticket to the handshake.
const TicketTTL = 30 * time.Second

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
		if _, err := tx.Exec(ctx, `DELETE FROM auth_ws_tickets WHERE expires_at <= $1`, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO auth_ws_tickets (ticket_hash, session_id, roles, created_at, expires_at)
			VALUES ($1, $2::uuid, $3, $4, $5)`,
			hashToken(ticket), claims.SessionID, int32(roles), now, now.Add(ttl))
		return err
	})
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
	)
	// The row goes whatever it holds: an expired ticket is used up too.
	err := t.s.pool.QueryRow(ctx, `
		DELETE FROM auth_ws_tickets t
		USING auth_sessions s, users u
		WHERE t.ticket_hash = $1 AND s.session_id = t.session_id AND u.user_id = s.user_id
		RETURNING u.user_id::text, s.session_id::text, t.roles, t.expires_at,
		          u.status = 'ACTIVE' AND s.refresh_expires_at > $2`,
		hashToken(ticket), now).Scan(&claims.Subject, &claims.SessionID, &roles, &expires, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, wsgrpc.ErrTicketInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("auth: redeeming a ticket: %w", err)
	}
	if !now.Before(expires) || !active {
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
		SELECT `+sessionIdentityColumns+`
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
