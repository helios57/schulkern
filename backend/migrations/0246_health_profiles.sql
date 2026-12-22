-- 0246_health_profiles: the health tier of the feature health (slice 6A.1; REQ-CUST-GOV-004, REQ-TECH-SEC-005; UJ-06.S1, E1, E7). The
-- previous binary neither reads nor writes the table.

-- The emergency hint and the parents' note of a student, sealed with internal/crypto: AES-256-GCM, AAD = student_id ":" "emergency_hint" or
-- "parents_note", the key version in front, so a value copied into another row or field does not open. Values stand here only while the
-- health consent does (the service writes both under the student's row lock): revoking it sets them to NULL and raises row_version, so a form from
-- before stays stale. The retention deletes the row. NULL is also a field nobody wrote.
CREATE TABLE student_health_profiles (
    student_id            uuid        PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    emergency_hint_sealed bytea       CHECK (octet_length(emergency_hint_sealed) > 30),
    parents_note_sealed   bytea       CHECK (octet_length(parents_note_sealed) > 30),
    updated_by            uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at            timestamptz NOT NULL,
    row_version           bigint      NOT NULL DEFAULT 1
);
COMMENT ON TABLE student_health_profiles IS 'retention: HEALTH';
