-- 0005_auth_totp: the second factor of staff (REQ-TECH-SEC-001, REQ-TECH-SEC-002; AUTH-AND-SECURITY §1, §4;
-- UJ-01.S3, S8–S10, E5, E9). Every timestamp is an instant from clock.Clock passed as a parameter
-- (REQ-TECH-SYS-007).

-- When the session passed its second factor. NULL: a staff session may only set one up or enter it
-- (MFA_SETUP_REQUIRED, MFA_REQUIRED); later the step-up compares with it (REQ-TECH-SEC-010).
ALTER TABLE auth_sessions ADD COLUMN second_factor_at timestamptz;

-- The TOTP secret of an account (RFC 6238, 30 s, 6 digits). secret is sealed with internal/crypto:
-- AES-256-GCM, the key version as its prefix, AAD user_id ":" "totp_secret". confirmed_at is NULL
-- while the set-up waits for its first code. last_used_totp_step is the step of the last code that
-- was accepted: a code of that step or an older one is refused (replay guard, UJ-01.E5).
CREATE TABLE auth_totp (
    user_id             uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    secret              bytea       NOT NULL,
    last_used_totp_step bigint      NOT NULL DEFAULT 0,
    created_at          timestamptz NOT NULL,
    confirmed_at        timestamptz
);

-- The 10 single-use recovery codes of an account: Argon2id hashes (PHC strings), never the codes.
-- A used code keeps its row with used_at; a new set-up replaces all of them.
CREATE TABLE auth_recovery_codes (
    code_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    code_hash  text        NOT NULL CHECK (code_hash LIKE '$argon2id$%'),
    created_at timestamptz NOT NULL,
    used_at    timestamptz
);
CREATE INDEX auth_recovery_codes_user_id_idx ON auth_recovery_codes (user_id);

COMMENT ON TABLE auth_totp IS 'retention: OPERATIONAL (deleted with the account and when the second factor is reset)';
COMMENT ON TABLE auth_recovery_codes IS 'retention: OPERATIONAL (deleted with the account and replaced by a new set-up)';
