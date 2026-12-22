-- 0222_auth_passkeys: passkeys (WebAuthn) as a sign-in method and as the second factor of staff
-- (slice 5C.1; REQ-CUST-GOV-001, REQ-CUST-GOV-012, REQ-TECH-SEC-001, REQ-TECH-SEC-002; AUTH-AND-SECURITY
-- §1, §1a; UJ-11.S18, E5). Every timestamp is an instant from clock.Clock passed as a parameter
-- (REQ-TECH-SYS-007).

-- A passkey of an account: the credential's ID and public key (COSE), never a secret. sign_count is the
-- authenticator's counter at its last use (0 for a synced passkey): one that does not move on is
-- refused. The two backup flags are what the authenticator said; backup_eligible never changes. label is
-- the person's own name for it.
CREATE TABLE auth_passkeys (
    passkey_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id         uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    credential_id   bytea       NOT NULL UNIQUE CHECK (length(credential_id) BETWEEN 1 AND 1023),
    public_key      bytea       NOT NULL,
    sign_count      bigint      NOT NULL CHECK (sign_count >= 0),
    transports      text[]      NOT NULL DEFAULT '{}',
    backup_eligible boolean     NOT NULL,
    backup_state    boolean     NOT NULL,
    label           text        NOT NULL CHECK (label <> '' AND length(label) <= 60),
    created_at      timestamptz NOT NULL,
    last_used_at    timestamptz
);
CREATE INDEX auth_passkeys_user_id_idx ON auth_passkeys (user_id);

-- One ceremony from its start until the browser answers: the SHA-256 of its token and the library's own
-- session data (challenge, relying party, user verification). Redeemed once (DELETE … RETURNING), valid 5
-- minutes. A registration and a second-factor check belong to the session that started them and go with
-- it; a sign-in has none yet.
CREATE TABLE auth_passkey_ceremonies (
    token_hash   bytea       PRIMARY KEY CHECK (length(token_hash) = 32),
    kind         text        NOT NULL CHECK (kind IN ('REGISTER', 'SIGN_IN', 'VERIFY')),
    session_id   uuid        REFERENCES auth_sessions (session_id) ON DELETE CASCADE,
    session_data bytea       NOT NULL,
    expires_at   timestamptz NOT NULL,
    CHECK ((session_id IS NULL) = (kind = 'SIGN_IN'))
);
CREATE INDEX auth_passkey_ceremonies_expires_idx ON auth_passkey_ceremonies (expires_at);
CREATE INDEX auth_passkey_ceremonies_session_id_idx ON auth_passkey_ceremonies (session_id);

-- A session opened with a passkey. The previous binary never writes this method; it reads such a session
-- like any other.
ALTER TABLE auth_sessions DROP CONSTRAINT auth_sessions_method_check;
ALTER TABLE auth_sessions ADD CONSTRAINT auth_sessions_method_check
    CHECK (method IN ('MAGIC_LINK', 'DEMO', 'PASSWORD', 'GOOGLE', 'MICROSOFT', 'PASSKEY'));

COMMENT ON TABLE auth_passkeys IS 'retention: OPERATIONAL (deleted with the account, by the person and by a recovery)';
COMMENT ON TABLE auth_passkey_ceremonies IS 'retention: OPERATIONAL (deleted when redeemed or 5 minutes after the start)';
