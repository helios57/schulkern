-- 0409_core_family_changes: a new guardian and a change of custody (core; slice 9B.2, REQ-CUST-GOV-010; DATA-MODEL §2). The previous binary writes every table by its column names, so the defaults hold for it.

-- informed: an information-only guardian gets the automatic notices about the child, because the school switched them on for her (Art. 275a
-- ZGB; off by default). row_version: two people who edit the same guardian at once.
ALTER TABLE student_guardians
    ADD COLUMN informed    boolean NOT NULL DEFAULT false,
    ADD COLUMN row_version bigint  NOT NULL DEFAULT 1;

-- guardian_is_told is the one rule about which link gets the notices about a child (PROFILES §3, *Family*).
-- It takes the columns and not the row: a read of somebody whom a pickup restriction names finds a view in place of the table.
CREATE FUNCTION guardian_is_told(info_only boolean, informed boolean, custody boolean, academic_view boolean) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE WHEN info_only THEN informed ELSE custody OR academic_view END
$$;

-- other_users: the accounts with a similar name about which the school admin said that they are somebody else.
ALTER TABLE pickup_restrictions
    ADD COLUMN other_users uuid[] NOT NULL DEFAULT '{}';

-- The account a pickup restriction names, beside the entry about it: she never reads it, also when she is nobody's guardian and after its end.
ALTER TABLE admin_audit_log
    ADD COLUMN named_id uuid;

-- The days a change holds, and why it was made: the reason is for the school admin and the audit trail only.
ALTER TABLE guardian_link_history
    ADD COLUMN valid_from  date,
    ADD COLUMN valid_until date,
    ADD COLUMN reason      text CHECK (btrim(reason) <> '' AND char_length(reason) <= 300);

-- The rights the form proposes for a guardian who is added by hand, as the bit mask of guardian_link_history: none by default.
ALTER TABLE school_settings
    ADD COLUMN new_guardian_flags smallint NOT NULL DEFAULT 0 CHECK (new_guardian_flags BETWEEN 0 AND 63);

-- What finance has to look at after a change in a family, while a feature turns the billable lines into invoices: the contract of a debtor
-- whose rights changed. It names whom and since when, never why.
CREATE TABLE family_checks (
    check_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id  uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    guardian_id uuid        NOT NULL REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    changed_on  date        NOT NULL,
    created_at  timestamptz NOT NULL,
    done_at     timestamptz,
    done_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    CHECK (done_at IS NOT NULL OR done_by IS NULL)
);
CREATE UNIQUE INDEX family_checks_open ON family_checks (student_id, guardian_id) WHERE done_at IS NULL;
CREATE INDEX family_checks_guardian ON family_checks (guardian_id);
COMMENT ON TABLE family_checks IS 'retention: ACADEMIC (that a guardian''s rights changed, without the reason)';
