-- 0131_core_api_keys: personal API keys and the school's API access (slice 1D.20; REQ-TECH-SEC-014,
-- REQ-CUST-GOV-031, REQ-TECH-RPC-014, ADR-29; UJ-11.S22, E23-E25, UJ-17.S86, UJ-13.S13). A key is stored only as
-- the SHA-256 of its text; it acts with its person's roles of the moment (only those in `roles`) while it is
-- neither revoked nor expired and the school's setting allows them. The previous binary neither reads nor writes
-- the table or the two new columns, which have defaults.
CREATE TABLE api_keys (
    key_id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id           uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    name              text        NOT NULL CHECK (name <> '' AND char_length(name) <= 60),
    key_hash          bytea       NOT NULL UNIQUE CHECK (length(key_hash) = 32),
    mode              text        NOT NULL CHECK (mode IN ('READ', 'WRITE')),
    roles             integer     NOT NULL CHECK (roles > 0),
    created_at        timestamptz NOT NULL,
    expires_at        timestamptz NOT NULL CHECK (expires_at > created_at),
    last_used_at      timestamptz,
    last_used_channel text        CHECK (last_used_channel IN ('api', 'mcp')),
    revoked_at        timestamptz,
    revoked_by        uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    CHECK ((last_used_at IS NULL) = (last_used_channel IS NULL))
);

CREATE INDEX api_keys_by_user ON api_keys (user_id, created_at);

COMMENT ON TABLE api_keys IS 'retention: OPERATIONAL (deleted with the account; the name, mode, roles and dates of a key, never its value)';

-- The school's API access: off (the default), staff or all roles.
ALTER TABLE school_settings
    ADD COLUMN api_access text NOT NULL DEFAULT 'off' CHECK (api_access IN ('off', 'staff', 'all'));

-- The name of the key a change was made with (*über API: <name>*); NULL for a change in the browser.
ALTER TABLE admin_audit_log
    ADD COLUMN via_api_key text CHECK (via_api_key <> '' AND char_length(via_api_key) <= 60);

-- The retention purge may clear the values only: the key's name stays like the other columns.
CREATE OR REPLACE FUNCTION admin_audit_log_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE'
       AND NEW.before_value IS NULL AND NEW.after_value IS NULL
       AND (NEW.entry_id, NEW.at, NEW.actor_user_id, NEW.actor_roles, NEW.action, NEW.subject_kind, NEW.subject_id,
            NEW.related_id, NEW.field, NEW.reason, NEW.override, NEW.via_api_key)
           IS NOT DISTINCT FROM
           (OLD.entry_id, OLD.at, OLD.actor_user_id, OLD.actor_roles, OLD.action, OLD.subject_kind, OLD.subject_id,
            OLD.related_id, OLD.field, OLD.reason, OLD.override, OLD.via_api_key) THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'admin_audit_log is append-only' USING ERRCODE = 'insufficient_privilege';
END $$;
