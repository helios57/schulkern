-- 0101_epochs_modules: the module catalog (slice 2A.2, feature epochs; REQ-CUST-ACAD-007,
-- REQ-CUST-ACAD-012; UJ-14.S1, S14, E1, E6, E21; DATA-MODEL §4, ADR-27). A teacher creates her own
-- modules, the school admin any. Every instant is a value from clock.Clock passed as a parameter.
-- The previous binary neither reads nor writes these tables.

-- The last running number given per code prefix (a subject's prefix, MOD without a subject). A code
-- is never given twice, also not after its module is deleted, so the number lives here and not in
-- max(code).
CREATE TABLE module_code_numbers (
    prefix      text    PRIMARY KEY CHECK (prefix ~ '^[A-Z]{3}$'),
    last_number integer NOT NULL CHECK (last_number >= 1)
);

-- A module of the catalog: the code (prefix, hyphen, running number of at least three digits) is
-- generated once and never changes; subject_id NULL is *ohne Fach* (also after its subject was removed
-- from the settings: the code keeps its prefix; slice 2A.8 keeps subjects in use). owner_user_id is the
-- teacher who created it, NULL once her account is deleted (then only the school admin edits it).
-- STUDY_TIME (*Lernzeit*) has no weekly hours, every other kind has them (the default of its
-- offerings).
CREATE TABLE modules (
    module_id     uuid         PRIMARY KEY DEFAULT uuidv7(),
    code          text         NOT NULL UNIQUE CHECK (code ~ '^[A-Z]{3}-[0-9]{3,}$'),
    title         text         NOT NULL CHECK (title <> '' AND char_length(title) <= 120),
    subject_id    uuid         REFERENCES subjects (subject_id) ON DELETE SET NULL,
    kind          text         NOT NULL CHECK (kind IN ('GUIDED', 'GUIDED_TASKS', 'TASKS', 'SELF', 'STUDY_TIME')),
    workload_ws   numeric(3,1) CHECK (workload_ws > 0),
    description   text         NOT NULL CHECK (description <> '' AND char_length(description) <= 4000),
    owner_user_id uuid         REFERENCES users (user_id) ON DELETE SET NULL,
    created_at    timestamptz  NOT NULL,
    updated_at    timestamptz  NOT NULL,
    row_version   bigint       NOT NULL DEFAULT 1,
    CHECK ((kind = 'STUDY_TIME') = (workload_ws IS NULL))
);
CREATE INDEX modules_owner_idx ON modules (owner_user_id);

COMMENT ON TABLE module_code_numbers IS 'retention: NONE (running numbers of the module codes)';
COMMENT ON TABLE modules IS 'retention: ACADEMIC (the module catalog; owner_user_id names the teacher who created it)';
