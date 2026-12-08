-- 0020_core_people: the people of the school and the administrative audit trail (REQ-CUST-GOV-025,
-- REQ-CUST-GOV-015, REQ-TECH-DB-010; DATA-MODEL §2, §3; UJ-17.S1–S4, S7, S9). Every timestamp and
-- every "today" is a value from clock.Clock passed as a parameter (REQ-TECH-SYS-007).

-- A person known to the school before her invitation: staff added by hand or by the roster, and
-- every guardian, has an account in NOT_INVITED until an invitation wave reaches her (slice 1A.7).
-- Only an ACTIVE account signs in, so the previous binary treats the new state like INVITED.
ALTER TABLE users DROP CONSTRAINT users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check CHECK (status IN ('NOT_INVITED', 'INVITED', 'ACTIVE', 'LOCKED'));

-- Staff come from the roster (staff.csv) or are added by hand (DATA-MODEL §1.9): an imported record
-- carries its source and ID, and when the roster last confirmed it. created_by names who added a
-- record by hand (NULL for an import and for the first admin). last_sign_in_at is written when a
-- session opens; the previous binary does not write it.
ALTER TABLE users
    ADD COLUMN external_source    text,
    ADD COLUMN external_id        text,
    ADD COLUMN external_synced_at timestamptz,
    ADD COLUMN created_by         uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN last_sign_in_at    timestamptz,
    ADD CONSTRAINT users_external_check CHECK ((external_source IS NULL) = (external_id IS NULL)),
    ADD CONSTRAINT users_external_key UNIQUE (external_source, external_id);

-- A school year: half-open, years never overlap.
CREATE TABLE academic_years (
    academic_year_id uuid      PRIMARY KEY DEFAULT uuidv7(),
    name             text      NOT NULL UNIQUE CHECK (name <> ''),
    period           daterange NOT NULL CHECK (NOT isempty(period) AND lower(period) IS NOT NULL AND upper(period) IS NOT NULL),
    EXCLUDE USING gist (period WITH &&)
);

-- A class of a school year with its class teacher, who is the coach of every student of the class
-- without an own coach (student_enrollments.coach_user_id). A deleted account leaves the class
-- without a class teacher: the previous binary's demo reset deletes accounts outside its seed and
-- knows nothing of classes.
CREATE TABLE classes (
    class_id              uuid PRIMARY KEY DEFAULT uuidv7(),
    academic_year_id      uuid NOT NULL REFERENCES academic_years (academic_year_id),
    name                  text NOT NULL CHECK (name <> ''),
    class_teacher_user_id uuid REFERENCES users (user_id) ON DELETE SET NULL,
    UNIQUE (academic_year_id, name)
);

-- A household with a Swiss Type S address (DATA-MODEL §2): optional for a guardian, since a roster
-- gives only names and emails.
CREATE TABLE households (
    household_id    uuid    PRIMARY KEY DEFAULT uuidv7(),
    street          text    CHECK (char_length(street) <= 70),
    building_number text    CHECK (char_length(building_number) <= 16),
    postal_code     text    NOT NULL CHECK (postal_code <> ''),
    town            text    NOT NULL CHECK (town <> ''),
    country_code    char(2) NOT NULL
);

-- A student's master data. user_id is the student's own account (a login from the login grade on);
-- email is the student's contact address and where its invitation goes. Families share addresses,
-- so it is not unique (owner, 2026-12-08): it may be a guardian's, a staff member's or another
-- student's; only an address no other account uses becomes a sign-in account (UJ-17.S14). A record
-- added by hand has no external ID and is never changed or flagged by the roster.
CREATE TABLE students (
    student_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    first_name         text        NOT NULL CHECK (first_name <> ''),
    last_name          text        NOT NULL CHECK (last_name <> ''),
    birth_date         date,
    email              citext,
    user_id            uuid        UNIQUE REFERENCES users (user_id) ON DELETE SET NULL,
    preferred_locale   text        NOT NULL CHECK (preferred_locale IN ('de-CH', 'fr-CH', 'it-CH', 'en')),
    external_source    text,
    external_id        text,
    external_synced_at timestamptz,
    created_by         uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL,
    updated_at         timestamptz NOT NULL,
    row_version        bigint      NOT NULL DEFAULT 1,
    CHECK ((external_source IS NULL) = (external_id IS NULL)),
    UNIQUE (external_source, external_id)
);

-- A guardian is a person with an account (name and email live in users; an email is found once,
-- so a known guardian is linked, never duplicated). The household is optional.
CREATE TABLE guardians (
    guardian_id        uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id            uuid        NOT NULL UNIQUE REFERENCES users (user_id) ON DELETE CASCADE,
    household_id       uuid        REFERENCES households (household_id) ON DELETE SET NULL,
    external_source    text,
    external_id        text,
    external_synced_at timestamptz,
    created_by         uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL,
    updated_at         timestamptz NOT NULL,
    row_version        bigint      NOT NULL DEFAULT 1,
    CHECK ((external_source IS NULL) = (external_id IS NULL)),
    UNIQUE (external_source, external_id)
);

-- Which guardian may do what for which child, over time (DATA-MODEL §2): the six flags of
-- AGENTS.md §5. A link that ends keeps its row with a closed period.
CREATE TABLE student_guardians (
    student_id        uuid      NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    guardian_id       uuid      NOT NULL REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    custody           boolean   NOT NULL,
    academic_view     boolean   NOT NULL,
    billing           boolean   NOT NULL,
    pickup            boolean   NOT NULL,
    consent_authority boolean   NOT NULL,
    info_only         boolean   NOT NULL,
    valid_period      daterange NOT NULL CHECK (NOT isempty(valid_period)),
    PRIMARY KEY (student_id, guardian_id, valid_period WITHOUT OVERLAPS)
);
CREATE INDEX student_guardians_guardian_idx ON student_guardians (guardian_id);

-- A student's enrolment over time: the grade (0 the playgroup year, HarmoS 1–11, 12 a voluntary 10th
-- school year; owner, 2026-12-08; the level is derived), class and coach. A
-- student without an own coach has the class teacher (coach_user_id NULL), so a deleted coach's
-- account hands the student back to the class teacher.
CREATE TABLE student_enrollments (
    student_id    uuid      NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    active_period daterange NOT NULL CHECK (NOT isempty(active_period)),
    grade         smallint  NOT NULL CHECK (grade BETWEEN 0 AND 12),
    class_id      uuid      NOT NULL REFERENCES classes (class_id),
    coach_user_id uuid      REFERENCES users (user_id) ON DELETE SET NULL,
    PRIMARY KEY (student_id, active_period WITHOUT OVERLAPS)
);
CREATE INDEX student_enrollments_class_idx ON student_enrollments (class_id);
CREATE INDEX student_enrollments_coach_idx ON student_enrollments (coach_user_id);

-- The administrative audit trail (REQ-CUST-GOV-015, REQ-TECH-DB-010): who did what to which
-- record, when, in which role, before and after, and why. Rows are only ever inserted. IDs, field
-- names and values; the names the trail shows are read at display time, so actor and subject carry
-- no reference (an entry outlives the record it names). actor_roles are the roles the actor's
-- session held (authz bits; 0 for the operator's CLI and an import).
CREATE TABLE admin_audit_log (
    entry_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    at            timestamptz NOT NULL,
    actor_user_id uuid,
    actor_roles   integer     NOT NULL CHECK (actor_roles >= 0),
    action        text        NOT NULL CHECK (action <> ''),
    subject_kind  text        NOT NULL CHECK (subject_kind IN ('STUDENT', 'GUARDIAN', 'STAFF')),
    subject_id    uuid        NOT NULL,
    -- The other record of a link: the student a guardian was linked to.
    related_id    uuid,
    field         text,
    before_value  text,
    after_value   text,
    reason        text,
    override      boolean     NOT NULL DEFAULT false
);
CREATE INDEX admin_audit_log_at_idx ON admin_audit_log (at DESC, entry_id DESC);

-- Nobody changes or deletes an entry (REQ-CUST-GOV-015). The one change allowed is the retention
-- purge (DATA-MODEL §6, REQ-TECH-DB-010): it empties before_value and after_value of personal data
-- deleted earlier and keeps everything else. Deleting entries after their retention period arrives
-- with the retention job, which brings its own rule. TRUNCATE is no row change: only the demo reset
-- of a test instance uses it.
CREATE FUNCTION admin_audit_log_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE'
       AND NEW.before_value IS NULL AND NEW.after_value IS NULL
       AND (NEW.entry_id, NEW.at, NEW.actor_user_id, NEW.actor_roles, NEW.action, NEW.subject_kind, NEW.subject_id,
            NEW.related_id, NEW.field, NEW.reason, NEW.override)
           IS NOT DISTINCT FROM
           (OLD.entry_id, OLD.at, OLD.actor_user_id, OLD.actor_roles, OLD.action, OLD.subject_kind, OLD.subject_id,
            OLD.related_id, OLD.field, OLD.reason, OLD.override) THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'admin_audit_log is append-only' USING ERRCODE = 'insufficient_privilege';
END $$;
CREATE TRIGGER admin_audit_log_append_only BEFORE UPDATE OR DELETE ON admin_audit_log
    FOR EACH ROW EXECUTE FUNCTION admin_audit_log_append_only();

COMMENT ON TABLE academic_years IS 'retention: NONE (no personal data)';
COMMENT ON TABLE classes IS 'retention: ACADEMIC';
COMMENT ON TABLE households IS 'retention: OPERATIONAL';
COMMENT ON TABLE students IS 'retention: ACADEMIC';
COMMENT ON TABLE guardians IS 'retention: ACADEMIC';
COMMENT ON TABLE student_guardians IS 'retention: ACADEMIC';
COMMENT ON TABLE student_enrollments IS 'retention: ACADEMIC';
COMMENT ON TABLE admin_audit_log IS 'retention: AUDIT_ADMIN';
