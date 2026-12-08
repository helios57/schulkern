-- 0007_auth_demo: the demo mode of a test instance (REQ-TECH-QA-012; UJ-13.S6, S11, E7, E8).
-- Every timestamp is an instant from clock.Clock passed as a parameter (REQ-TECH-SYS-007).

-- A visitor of the demo instance picks a persona and gets a session of method DEMO, without sign-in
-- link or second factor (internal/core/auth, only with SCHULKERN_DEMO=1). The previous binary never
-- writes the new value and reads the column nowhere.
ALTER TABLE auth_sessions DROP CONSTRAINT auth_sessions_method_check;
ALTER TABLE auth_sessions ADD CONSTRAINT auth_sessions_method_check CHECK (method IN ('MAGIC_LINK', 'DEMO'));

-- Exactly one row once `schulkern demo-reset` has seeded the database. A database with school
-- settings but without this row was initialised with `schulkern init`: a school's real data, which
-- demo-reset refuses to touch.
CREATE TABLE demo_seed (
    id        boolean     PRIMARY KEY DEFAULT true CHECK (id),
    seeded_at timestamptz NOT NULL
);

COMMENT ON TABLE demo_seed IS 'retention: NONE (no personal data)';
