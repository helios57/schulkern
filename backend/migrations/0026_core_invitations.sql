-- 0026_core_invitations: the open invitation of an account (REQ-CUST-GOV-001, REQ-TECH-SEC-001;
-- AUTH-AND-SECURITY §1; UJ-01.S1, S5, E8). Every timestamp is an instant from clock.Clock passed as
-- a parameter (REQ-TECH-SYS-007).
--
-- An account has at most one open invitation: sending it again replaces the row, so the old link
-- stops working (UJ-01.E8). Only the SHA-256 hash of the 256-bit token is stored. Accepting is
-- DELETE … RETURNING in the transaction that activates the account and opens the session, so a
-- link works once. invited_by names who sent it (the invitation page shows the name and role as
-- they are at reading time); NULL when that account was deleted. The previous binary neither reads
-- nor writes the table and has no route that accepts an invitation.
CREATE TABLE invitations (
    user_id    uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    token_hash bytea       NOT NULL UNIQUE,
    invited_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at)
);

COMMENT ON TABLE invitations IS 'retention: OPERATIONAL (deleted when accepted, replaced when sent again)';
