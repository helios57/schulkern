-- 0021_field_overrides: local corrections of imported fields, the history of guardian links and
-- account locks (REQ-TECH-SYS-011, REQ-CUST-GOV-025, REQ-CUST-GOV-015; DATA-MODEL §1.9, §2; UJ-17.S5,
-- S6, S8, S49, S10, E1). Every timestamp is a value from clock.Clock passed as a parameter
-- (REQ-TECH-SYS-007). The previous binary neither reads nor writes these tables and the new column.

-- A local correction of an imported field (ADR-23, ADR-24): the record's column holds the corrected
-- value, source_value what the source says. A write from the source updates source_value and leaves
-- the column alone, so the correction survives every sync; removing the correction writes
-- source_value back into the column. One row per record and field. entity_id names a row of the
-- entity's table; the row of a deleted record is removed with it (people.DeleteOverrides).
CREATE TABLE field_overrides (
    entity       text        NOT NULL CHECK (entity IN ('STUDENT', 'GUARDIAN', 'STAFF')),
    entity_id    uuid        NOT NULL,
    field        text        NOT NULL CHECK (field <> ''),
    source_value text,
    reason       text        NOT NULL CHECK (btrim(reason) <> '' AND char_length(reason) <= 500),
    created_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL,
    PRIMARY KEY (entity, entity_id, field)
);

-- Every change of a guardian's link to a child (DATA-MODEL §2): linked, rights changed, unlinked,
-- with the six flags before and after as a bit mask in the order of AGENTS.md §5 (custody 1,
-- academic_view 2, billing 4, pickup 8, consent_authority 16, info_only 32; NULL where there is
-- no link). Rows are only ever inserted.
CREATE TABLE guardian_link_history (
    history_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id   uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    guardian_id  uuid        NOT NULL REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    change       text        NOT NULL CHECK (change IN ('LINKED', 'FLAGS', 'UNLINKED')),
    flags_before smallint    CHECK (flags_before BETWEEN 0 AND 63),
    flags_after  smallint    CHECK (flags_after BETWEEN 0 AND 63),
    changed_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    changed_at   timestamptz NOT NULL,
    CHECK ((change = 'LINKED') = (flags_before IS NULL) AND (change = 'UNLINKED') = (flags_after IS NULL))
);
CREATE INDEX guardian_link_history_student_idx ON guardian_link_history (student_id, changed_at);
CREATE INDEX guardian_link_history_guardian_idx ON guardian_link_history (guardian_id);

-- A locked account (status LOCKED) remembers the state it had, which unlocking gives back: an
-- invited person stays invited. NULL for every account that is not locked.
ALTER TABLE users
    ADD COLUMN status_before_lock text CHECK (status_before_lock IN ('NOT_INVITED', 'INVITED', 'ACTIVE'));

COMMENT ON TABLE field_overrides IS 'retention: ACADEMIC';
COMMENT ON TABLE guardian_link_history IS 'retention: ACADEMIC';
