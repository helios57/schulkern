-- 0223_core_staff_recovery: a staff member without any second factor gets back into her account after a check in
-- person and with two people (slice 5C.2; REQ-CUST-GOV-012, REQ-CUST-GOV-015, REQ-TECH-SEC-002; AUTH-AND-SECURITY
-- §4 *Four-eyes staff recovery*; UJ-11.S3, S40, E2, E41). Every timestamp is an instant from clock.Clock passed as
-- a parameter (REQ-TECH-SYS-007).

-- One recovery: opened with a reason by somebody of the office who checked the person herself, then approved or
-- declined by a school admin. The two are never the same person, whatever roles she holds. REPLACED: somebody else
-- opened it again. Ended without a decision: WITHDRAWN by its opener, EXPIRED after 24 hours, CLOSED because the
-- opener or the person was locked or lost the role it stands on. The link's token is an auth_email_tokens row (kind RECOVERY), never stored here.
CREATE TABLE recovery_requests (
    recovery_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id        uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    opened_by      uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    opened_at      timestamptz NOT NULL,
    reason         text        NOT NULL CHECK (reason <> '' AND length(reason) <= 500),
    state          text        NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN', 'APPROVED', 'DECLINED', 'REPLACED', 'WITHDRAWN', 'EXPIRED', 'CLOSED')),
    decided_by     uuid        REFERENCES users (user_id) ON DELETE CASCADE,
    decided_at     timestamptz,
    decline_reason text        CHECK (length(decline_reason) <= 500),
    CHECK (opened_by <> decided_by),
    CHECK (user_id <> opened_by AND user_id <> decided_by),
    CHECK ((state = 'OPEN') = (decided_at IS NULL)),
    CHECK ((decided_by IS NULL) = (state IN ('OPEN', 'WITHDRAWN', 'EXPIRED', 'CLOSED'))),
    CHECK ((state = 'DECLINED') = (decline_reason IS NOT NULL))
);
-- At most one open recovery per person; the person page reads the newest.
CREATE UNIQUE INDEX recovery_requests_open_idx ON recovery_requests (user_id) WHERE state = 'OPEN';
CREATE INDEX recovery_requests_user_idx ON recovery_requests (user_id, opened_at DESC);
CREATE INDEX recovery_requests_opened_by_idx ON recovery_requests (opened_by);
CREATE INDEX recovery_requests_decided_by_idx ON recovery_requests (decided_by);

-- When the ways into an account were revoked by a recovery (this one, or the operator's recover-admin): until a new
-- second factor is set up only the recovery link opens a session, so whoever holds the mailbox alone gets nowhere with
-- an ordinary sign-in link. Counts while the account has a staff role; a guardian needs no second factor. The previous
-- binary does not read it.
ALTER TABLE users ADD COLUMN recovering_since timestamptz;

-- A session opened with a recovery link: the set-up page says what happened. The previous binary never writes this
-- method; it reads such a session like any other.
ALTER TABLE auth_sessions DROP CONSTRAINT auth_sessions_method_check;
ALTER TABLE auth_sessions ADD CONSTRAINT auth_sessions_method_check
    CHECK (method IN ('MAGIC_LINK', 'DEMO', 'PASSWORD', 'GOOGLE', 'MICROSOFT', 'PASSKEY', 'RECOVERY'));

COMMENT ON TABLE recovery_requests IS 'retention: OPERATIONAL (deleted with the account; the administrative audit trail keeps who opened and approved it and why)';
