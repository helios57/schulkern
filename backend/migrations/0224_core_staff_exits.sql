-- 0224_core_staff_exits: the planned exit of a staff member with the handover to a successor (slice 5C.3;
-- REQ-CUST-GOV-013, REQ-CUST-GOV-015; UJ-11.S4, S41, E4, E40). Every timestamp is an instant from clock.Clock passed as
-- a parameter (REQ-TECH-SYS-007).

-- One exit: the last day and who takes over. PLANNED until 23:59 of that day or until a school admin lifts it (LIFTED). At
-- 23:59 a job first ends the access (ENDED) and then, in a transaction of its own, hands over what she holds (DONE); what
-- nobody could take leaves it ENDED, a to-do of every school admin (told_open_at: they were told). An access that could not be ended leaves it PLANNED with told_open_at set. message goes to the leaver and the successor; override_reason is why a successor
-- without the teacher role is right.
CREATE TABLE staff_exits (
    exit_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id         uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    last_day        date        NOT NULL,
    successor_id    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    message         text        CHECK (length(message) <= 200),
    override_reason text        CHECK (length(override_reason) <= 500),
    state           text        NOT NULL DEFAULT 'PLANNED' CHECK (state IN ('PLANNED', 'ENDED', 'DONE', 'LIFTED')),
    planned_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    planned_at      timestamptz NOT NULL,
    ended_at        timestamptz,
    told_open_at    timestamptz,
    row_version     bigint      NOT NULL,
    CHECK (user_id <> successor_id),
    CHECK ((state = 'PLANNED') = (ended_at IS NULL))
);
-- At most one planned exit per person; the person page reads the newest.
CREATE UNIQUE INDEX staff_exits_planned_idx ON staff_exits (user_id) WHERE state = 'PLANNED';
CREATE INDEX staff_exits_open_idx ON staff_exits (ended_at) WHERE state = 'ENDED';
CREATE INDEX staff_exits_user_idx ON staff_exits (user_id);
CREATE INDEX staff_exits_successor_idx ON staff_exits (successor_id);
CREATE INDEX staff_exits_planned_by_idx ON staff_exits (planned_by);

-- Who took over what: one row per exit, kind and person, so a handover completed by several shows each (names: of the classes and the
-- open completion sheets).
CREATE TABLE staff_exit_parts (
    exit_id  uuid        NOT NULL REFERENCES staff_exits (exit_id) ON DELETE CASCADE,
    taker_id uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    kind     text        NOT NULL,
    count    integer     NOT NULL CHECK (count > 0),
    names    text[]      NOT NULL DEFAULT '{}',
    taken_at timestamptz NOT NULL,
    PRIMARY KEY (exit_id, taker_id, kind)
);
CREATE INDEX staff_exit_parts_taker_idx ON staff_exit_parts (taker_id);

-- Whoever leaves without another role keeps an account with none, locked: her name stays with what she recorded, and a
-- role can be given back. The previous binary never writes such a row; it reads it like any locked account.
ALTER TABLE users DROP CONSTRAINT users_roles_check;
ALTER TABLE users ADD CONSTRAINT users_roles_check CHECK (roles > 0 OR (roles = 0 AND status = 'LOCKED'));

COMMENT ON TABLE staff_exits IS 'retention: OPERATIONAL (deleted with the account; the administrative audit trail keeps who planned it, when it was carried out and who took over)';
COMMENT ON TABLE staff_exit_parts IS 'retention: OPERATIONAL (deleted with the exit; what a staff member who left handed over to whom)';
