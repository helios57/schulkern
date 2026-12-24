-- 0430_core_important_info: what is important to know about a child, entered once (*Wichtige Infos*, slice 9B.16; REQ-CUST-GOV-070; UJ-06.S80, S81;
-- ADR-24, DATA-MODEL §4). It lies in core, so every list that needs it reads this one place (package importantinfo). The previous binary neither
-- reads nor writes the tables, and it never writes the new purpose.

-- The text of a child, sealed with internal/crypto: AES-256-GCM, AAD = student_id ":" "important_info". NULL: nothing is important any more; the
-- row stays, so a form from before is stale.
CREATE TABLE student_important_infos (
    student_id  uuid        PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    text_sealed bytea       CHECK (octet_length(text_sealed) > 30),
    updated_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at  timestamptz NOT NULL,
    row_version bigint      NOT NULL DEFAULT 1
);
COMMENT ON TABLE student_important_infos IS 'retention: HEALTH';

-- How a guardian says that the text should read, until the office has decided; one at a time. Sealed with the AAD student_id ":"
-- "important_info_report"; NULL: nothing is important any more. row_version tells two reports of the same child apart.
CREATE TABLE student_important_info_reports (
    student_id  uuid        PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    text_sealed bytea       CHECK (octet_length(text_sealed) > 30),
    reported_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    reported_at timestamptz NOT NULL,
    row_version bigint      GENERATED ALWAYS AS IDENTITY
);
COMMENT ON TABLE student_important_info_reports IS 'retention: HEALTH (until the office has decided)';

-- The guardians agree, once, that the text stands on the list that the school hangs up.
ALTER TABLE consents DROP CONSTRAINT consents_purpose_check, ADD CONSTRAINT consents_purpose_check CHECK (purpose IN ('HEALTH', 'EMERGENCY_LIST'));
