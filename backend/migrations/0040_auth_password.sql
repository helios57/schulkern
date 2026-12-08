-- 0040_auth_password: sign-in with a password next to the sign-in link (REQ-CUST-GOV-001,
-- REQ-TECH-SEC-001; AUTH-AND-SECURITY §1; UJ-11.S14, E3, E11). Every timestamp is an instant from
-- clock.Clock passed as a parameter (REQ-TECH-SYS-007).

-- The password of an account: the Argon2id PHC string (m=19456 KiB, t=2, p=1), never the password.
-- set_at is when the person last chose it (the account page shows the method as active).
CREATE TABLE auth_passwords (
    user_id uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    hash    text        NOT NULL CHECK (hash LIKE '$argon2id$%'),
    set_at  timestamptz NOT NULL
);

-- The failed password sign-ins per address, the progressive lockout (every fifth failure locks: the
-- 5th for 1 minute, the 10th for 5, the 15th for 15, the 20th for 1 hour, from the 25th 24 hours). Keyed by the address that was typed, never by the
-- network address (a school is one NAT), and kept for addresses without an account too, so the
-- lockout tells nobody whether an account exists. A row goes after a successful sign-in, a new
-- password, and 24 hours after its last failure or the end of its lock, whichever is later.
CREATE TABLE auth_password_attempts (
    email          citext      PRIMARY KEY,
    failures       integer     NOT NULL CHECK (failures > 0),
    last_failed_at timestamptz NOT NULL,
    locked_until   timestamptz
);
CREATE INDEX auth_password_attempts_last_failed_idx ON auth_password_attempts (last_failed_at);

-- A session opened with a password. The previous binary never writes this method; it reads such a
-- session like any other.
ALTER TABLE auth_sessions DROP CONSTRAINT auth_sessions_method_check;
ALTER TABLE auth_sessions ADD CONSTRAINT auth_sessions_method_check CHECK (method IN ('MAGIC_LINK', 'DEMO', 'PASSWORD'));

COMMENT ON TABLE auth_passwords IS 'retention: OPERATIONAL (deleted with the account)';
COMMENT ON TABLE auth_password_attempts IS 'retention: OPERATIONAL (deleted 24 hours after the last failure, after a successful sign-in and with a new password)';
