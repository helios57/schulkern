-- 0031_core_settings: the school settings of slice 1B.1 (REQ-CUST-GOV-024; UJ-17.S19, S20, S22;
-- ADR-22: calendar and holidays are settings, never code). Every timestamp is a value from
-- clock.Clock passed as a parameter (REQ-TECH-SYS-007).
--
-- school_settings gains the address of the privacy notice (linked from the login page when set),
-- the sign-in methods the school switches on (the sign-in link is always on) and the grade from
-- which students get their own login (HarmoS; 9 is OS 7, the default). version counts the changes,
-- so a client drops a live change older than what it holds. The previous binary neither reads nor
-- writes the new columns, and it reads the login grade as its constant 9, the default here.
ALTER TABLE school_settings
    ADD COLUMN privacy_url       text     CHECK (privacy_url IS NULL OR (privacy_url ~ '^https://[^\s/]+' AND char_length(privacy_url) <= 500)),
    ADD COLUMN sign_in_microsoft boolean  NOT NULL DEFAULT false,
    ADD COLUMN sign_in_google    boolean  NOT NULL DEFAULT false,
    ADD COLUMN login_grade       smallint NOT NULL DEFAULT 9 CHECK (login_grade BETWEEN 1 AND 12),
    ADD COLUMN version           bigint   NOT NULL DEFAULT 1 CHECK (version > 0);

-- The holidays and days off of a school year (*Ferien und Feiertage*): a name and the days, both
-- inclusive (a single day has first_day = last_day). A holiday may lie outside the school days, as
-- the summer holidays after the last school day do. They go with their year: the previous binary's
-- demo reset deletes the years, and the holidays with them.
CREATE TABLE school_holidays (
    holiday_id       uuid PRIMARY KEY DEFAULT uuidv7(),
    academic_year_id uuid NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    name             text NOT NULL CHECK (name <> '' AND char_length(name) <= 100),
    first_day        date NOT NULL,
    last_day         date NOT NULL CHECK (last_day >= first_day)
);
CREATE INDEX school_holidays_year_idx ON school_holidays (academic_year_id, first_day);

-- A settings change is audited like a change to a person (REQ-CUST-GOV-015): subject_kind SCHOOL,
-- with the nil UUID as its subject (there is one school). The previous binary lists such a row
-- with an empty name and its action as it is stored.
ALTER TABLE admin_audit_log DROP CONSTRAINT admin_audit_log_subject_kind_check;
ALTER TABLE admin_audit_log ADD CONSTRAINT admin_audit_log_subject_kind_check
    CHECK (subject_kind IN ('STUDENT', 'GUARDIAN', 'STAFF', 'SCHOOL'));

COMMENT ON TABLE school_holidays IS 'retention: NONE (no personal data)';
