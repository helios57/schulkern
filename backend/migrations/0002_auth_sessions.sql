-- 0002_auth_sessions: the school's settings, accounts, sessions and single-use email tokens.
-- REQ-TECH-SEC-001, REQ-CUST-GOV-001; AUTH-AND-SECURITY §1–§2; DATA-MODEL §1, §3.
-- Every timestamp is an instant from clock.Clock passed as a parameter (REQ-TECH-SYS-007).

-- DATA-MODEL §1.1: temporal keys and exclusion constraints (btree_gist), case-insensitive emails (citext).
CREATE EXTENSION IF NOT EXISTS btree_gist;
CREATE EXTENSION IF NOT EXISTS citext;

-- Exactly one row once the installation is initialised. theme is the Protobuf school theme of the
-- theme studio (FRONTEND-AND-UX §3); NULL means the default theme.
CREATE TABLE school_settings (
    id         boolean     PRIMARY KEY DEFAULT true CHECK (id),
    name       text        NOT NULL CHECK (name <> ''),
    short_name text        NOT NULL CHECK (short_name <> ''),
    theme      bytea,
    updated_at timestamptz NOT NULL
);

-- One account per person; accounts exist only by invitation. roles is the bitmask of
-- internal/core/authz. Only an ACTIVE account can sign in.
CREATE TABLE users (
    user_id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    email            citext      NOT NULL UNIQUE,
    first_name       text        NOT NULL CHECK (first_name <> ''),
    last_name        text        NOT NULL CHECK (last_name <> ''),
    roles            integer     NOT NULL CHECK (roles > 0),
    status           text        NOT NULL CHECK (status IN ('INVITED', 'ACTIVE', 'LOCKED')),
    preferred_locale text        NOT NULL CHECK (preferred_locale IN ('de-CH', 'fr-CH', 'it-CH', 'en')),
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL
);

-- A signed-in device. Only SHA-256 hashes of the two cookie values are stored. The session token
-- (cookie __Host-session, 15 min) is derived from the refresh token (cookie __Host-refresh, 7 d)
-- and generation, so two refreshes at once hand out the same token (internal/core/auth).
CREATE TABLE auth_sessions (
    session_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id            uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    session_hash       bytea       NOT NULL UNIQUE,
    session_expires_at timestamptz NOT NULL,
    refresh_hash       bytea       NOT NULL UNIQUE,
    refresh_expires_at timestamptz NOT NULL,
    generation         integer     NOT NULL CHECK (generation > 0),
    method             text        NOT NULL CHECK (method IN ('MAGIC_LINK')),
    created_at         timestamptz NOT NULL,
    last_seen_at       timestamptz NOT NULL
);
CREATE INDEX auth_sessions_user_id_idx ON auth_sessions (user_id);

-- Single-use tokens sent by email. Only the SHA-256 hash is stored; redeeming is
-- DELETE … RETURNING, so a token works once.
CREATE TABLE auth_email_tokens (
    token_hash bytea       PRIMARY KEY,
    kind       text        NOT NULL CHECK (kind IN ('MAGIC_LINK')),
    user_id    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX auth_email_tokens_user_id_idx ON auth_email_tokens (user_id);

-- Retention (DATA-MODEL §1.10, §5): every table states its category, or that it holds no personal
-- data, as "retention: <CATEGORY>" at the start of its comment. A test fails on a table without
-- one; the table retention_policies of the governance slice reads the categories from here.
COMMENT ON TABLE schema_migrations IS 'retention: NONE (no personal data)';
COMMENT ON TABLE domain_events IS 'retention: OPERATIONAL';
COMMENT ON TABLE outbox_cursor IS 'retention: NONE (no personal data)';
COMMENT ON TABLE background_jobs IS 'retention: OPERATIONAL (a finished job is deleted after 7 days)';
COMMENT ON TABLE processed_commands IS 'retention: OPERATIONAL';
COMMENT ON TABLE school_settings IS 'retention: NONE (no personal data)';
COMMENT ON TABLE users IS 'retention: OPERATIONAL';
COMMENT ON TABLE auth_sessions IS 'retention: OPERATIONAL (deleted at sign-out and when the refresh token has expired)';
COMMENT ON TABLE auth_email_tokens IS 'retention: OPERATIONAL (deleted when redeemed and when expired)';
