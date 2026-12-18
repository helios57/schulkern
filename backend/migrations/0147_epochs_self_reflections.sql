-- 0147_epochs_self_reflections: the self-reflection of a student for one enrolment (slice 2F.3, feature epochs; REQ-CUST-ACAD-020;
-- UJ-15.S27, E12, E15, E16). One row per enrolment once she or a guardian of a child without a login saved it: a Protobuf payload
-- (StoredSelfReflection) with the three-level rating of each learning goal by its position in the module, the three answers
-- before the assessment and the review after it. The first part is read-only once the completion of the enrolment is recorded;
-- the service checks that, not the table. The previous binary neither reads nor writes the table.

CREATE TABLE self_reflections (
    enrolment_id uuid        PRIMARY KEY REFERENCES enrolments (enrolment_id) ON DELETE CASCADE,
    payload      bytea       NOT NULL,
    updated_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL,
    row_version  bigint      NOT NULL DEFAULT 1
);

COMMENT ON TABLE self_reflections IS 'retention: ACADEMIC (the self-reflection of a student for one enrolment)';
