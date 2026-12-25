-- 0471_health_diagnoses: the diagnoses of the children (feature health, slice 9B.17; REQ-CUST-GOV-072; UJ-06.S85 to S88, E83 to E85; DATA-MODEL §4).
-- The previous binary neither reads nor writes the tables, and it never writes the new purpose.

-- The text about a child, sealed with internal/crypto: AAD = student_id ":" "diagnosis". NULL: there is none (any more); the row stays, so a form
-- from before is stale, and so does whether the documents have been handed in.
CREATE TABLE student_diagnoses (
    student_id          uuid        PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    text_sealed         bytea       CHECK (octet_length(text_sealed) > 30),
    documents_handed_in boolean     NOT NULL DEFAULT false,
    updated_by          uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at          timestamptz NOT NULL,
    row_version         bigint      NOT NULL DEFAULT 1
);
COMMENT ON TABLE student_diagnoses IS 'retention: HEALTH (after a child left as long as diagnosis_settings says; NULL there: until somebody deletes it)';

-- How many years the diagnoses and their documents stay after a child left; NULL: nothing is deleted.
CREATE TABLE diagnosis_settings (
    only_row        boolean  PRIMARY KEY DEFAULT true CHECK (only_row),
    retention_years smallint CHECK (retention_years BETWEEN 1 AND 50),
    row_version     bigint   NOT NULL DEFAULT 1
);
COMMENT ON TABLE diagnosis_settings IS 'retention: OPERATIONAL (no personal data)';
INSERT INTO diagnosis_settings DEFAULT VALUES;

-- The guardians agree that the team of the level reads the text.
ALTER TABLE consents DROP CONSTRAINT consents_purpose_check, ADD CONSTRAINT consents_purpose_check CHECK (purpose IN ('HEALTH', 'EMERGENCY_LIST', 'DIAGNOSIS_TEAM'));
