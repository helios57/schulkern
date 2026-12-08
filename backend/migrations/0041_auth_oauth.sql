-- 0041_auth_oauth: sign-in with Google and Microsoft (REQ-CUST-GOV-001, REQ-TECH-SEC-001;
-- AUTH-AND-SECURITY §1; UJ-01.S2, S7, E1, E10). Every timestamp is an instant from clock.Clock passed
-- as a parameter (REQ-TECH-SYS-007).

-- One attempt to sign in or to connect a provider, from the start until the provider sends the
-- browser back: the SHA-256 of the state, the PKCE verifier and the nonce (never shown to the
-- browser), the hash of the browser's binding cookie (__Host-oauth), and for a connection the session
-- that asked for it. Redeemed once (DELETE … RETURNING), valid 10 minutes; a row of an ended session
-- goes with it.
CREATE TABLE auth_oauth_states (
    state_hash      bytea       PRIMARY KEY CHECK (length(state_hash) = 32),
    provider        text        NOT NULL CHECK (provider IN ('GOOGLE', 'MICROSOFT')),
    code_verifier   text        NOT NULL,
    nonce           text        NOT NULL,
    browser_hash    bytea       NOT NULL CHECK (length(browser_hash) = 32),
    link_session_id uuid        REFERENCES auth_sessions (session_id) ON DELETE CASCADE,
    expires_at      timestamptz NOT NULL
);
CREATE INDEX auth_oauth_states_expires_idx ON auth_oauth_states (expires_at);

-- The provider accounts connected to an account: the provider's stable subject (sub), never an
-- address. One account per subject, one subject per provider and account.
CREATE TABLE auth_oauth_links (
    provider  text        NOT NULL CHECK (provider IN ('GOOGLE', 'MICROSOFT')),
    subject   text        NOT NULL CHECK (length(subject) BETWEEN 1 AND 255),
    user_id   uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    linked_at timestamptz NOT NULL,
    PRIMARY KEY (provider, subject),
    UNIQUE (user_id, provider)
);

-- A session opened with a provider. The previous binary never writes these methods; it reads such a
-- session like any other.
ALTER TABLE auth_sessions DROP CONSTRAINT auth_sessions_method_check;
ALTER TABLE auth_sessions ADD CONSTRAINT auth_sessions_method_check
    CHECK (method IN ('MAGIC_LINK', 'DEMO', 'PASSWORD', 'GOOGLE', 'MICROSOFT'));

COMMENT ON TABLE auth_oauth_states IS 'retention: OPERATIONAL (deleted when redeemed or 10 minutes after the start)';
COMMENT ON TABLE auth_oauth_links IS 'retention: OPERATIONAL (deleted with the account)';
