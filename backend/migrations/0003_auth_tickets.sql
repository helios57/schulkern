-- 0003_auth_tickets: single-use WebSocket tickets (REQ-TECH-SEC-003; AUTH-AND-SECURITY §2).
-- POST /auth/ws-ticket issues one for the session of the request; the WebSocket handshake offers it
-- as the subprotocol nggorpc.ticket.<ticket>, and the TicketStore redeems it with DELETE … RETURNING,
-- so it works once. Only the SHA-256 hash is stored. It lives 30 s, and it is bound to the session
-- and to the roles the session had when it was issued: ending the session deletes its tickets.
-- Every timestamp is an instant from clock.Clock passed as a parameter (REQ-TECH-SYS-007).
CREATE TABLE auth_ws_tickets (
    ticket_hash bytea       PRIMARY KEY,
    session_id  uuid        NOT NULL REFERENCES auth_sessions (session_id) ON DELETE CASCADE,
    roles       integer     NOT NULL CHECK (roles > 0),
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL
);
CREATE INDEX auth_ws_tickets_session_id_idx ON auth_ws_tickets (session_id);
CREATE INDEX auth_ws_tickets_expires_at_idx ON auth_ws_tickets (expires_at);

COMMENT ON TABLE auth_ws_tickets IS 'retention: OPERATIONAL (deleted when redeemed, when expired and with their session)';
