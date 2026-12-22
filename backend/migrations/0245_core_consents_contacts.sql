-- 0245_core_consents_contacts: the facts of core that the health data stands on (slice 6A.1; REQ-CUST-GOV-003, REQ-CUST-GOV-004,
-- REQ-TECH-SEC-013; UJ-06.S1, S20, E5; ADR-24, DATA-MODEL §2 and §4): consents, emergency contacts, the
-- safety flag after a revoked consent. The previous binary neither reads nor writes these tables. The access log itself is the schema
-- `audit` of `schulkern bootstrap`, never of a migration.

-- A consent for one purpose, from its instant until it is revoked: a fact with a person at both ends. At most one per student and purpose
-- stands; the earlier ones stay as the history. Photos, excursions and Microsoft 365 are other purposes, each with its own consent.
CREATE TABLE consents (
    consent_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    purpose    text        NOT NULL CHECK (purpose IN ('HEALTH')),
    given_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    given_at   timestamptz NOT NULL,
    revoked_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    revoked_at timestamptz CHECK (revoked_at >= given_at),
    CHECK (revoked_at IS NOT NULL OR revoked_by IS NULL)
);
CREATE UNIQUE INDEX consents_standing_idx ON consents (student_id, purpose) WHERE revoked_at IS NULL;
CREATE INDEX consents_student_idx ON consents (student_id, purpose, given_at DESC);
COMMENT ON TABLE consents IS 'retention: HEALTH (who consented to what and when; goes with the student)';

-- Whom the school calls about a student, in the order of place. A guardian with custody is always on the list: her row holds only her place
-- (contact_id is her guardian_id), her name and numbers are read from her account. set_by and set_at say who wrote a row last.
CREATE TABLE emergency_contacts (
    student_id   uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    contact_id   uuid        NOT NULL,
    place        smallint    NOT NULL CHECK (place > 0),
    guardian_id  uuid        REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    name         text        CHECK (char_length(name) BETWEEN 1 AND 80),
    relationship text        NOT NULL DEFAULT '' CHECK (char_length(relationship) <= 40),
    phones       text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(phones) <= 2 AND array_to_string(phones, ',') ~ '^(\+[1-9][0-9]{6,14}(,|$))*$'),
    pickup       boolean     NOT NULL DEFAULT false,
    set_by       uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    set_at       timestamptz NOT NULL,
    PRIMARY KEY (student_id, contact_id),
    UNIQUE (student_id, place) DEFERRABLE INITIALLY DEFERRED,
    CHECK ((guardian_id IS NULL AND name IS NOT NULL AND cardinality(phones) > 0) OR (guardian_id = contact_id AND name IS NULL AND cardinality(phones) = 0))
);
COMMENT ON TABLE emergency_contacts IS 'retention: ACADEMIC (goes with the student)';

-- The version of a student's list: two people who change it at once collide here. No row: nobody has changed it yet.
CREATE TABLE emergency_contact_lists (
    student_id  uuid   PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    row_version bigint NOT NULL
);
COMMENT ON TABLE emergency_contact_lists IS 'retention: ACADEMIC (goes with the student)';

-- What stays of a life-threatening allergy after the consent was revoked (the vital interest of the child, REQ-CUST-GOV-004): that there is
-- one, never which. It is open until a school admin has talked to the parents or the parents consent anew.
CREATE TABLE vital_interest_flags (
    flag_id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id        uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    opened_at         timestamptz NOT NULL,
    opened_by         uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    closed_at         timestamptz CHECK (closed_at >= opened_at),
    closed_by         uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    closed_by_consent boolean     NOT NULL DEFAULT false,
    CHECK (closed_at IS NOT NULL OR (closed_by IS NULL AND NOT closed_by_consent))
);
CREATE UNIQUE INDEX vital_interest_flags_open_idx ON vital_interest_flags (student_id) WHERE closed_at IS NULL;
COMMENT ON TABLE vital_interest_flags IS 'retention: HEALTH (that an allergy was life-threatening, never which)';

-- The checks of the chain of the access log: the one of every night and those somebody started. entries fit, last_no is the newest one ever written and last_hash its hash (NULL without a log), changed are
-- those that do not fit, missing the first number of every gap; incidents is how many the operator closed or caused, lost_incidents how many more were known before, no_schema that the schema audit was gone. alerted_to
-- are who got the email about it, alerted_at when the last of them did.
CREATE TABLE access_log_checks (
    check_id       uuid        PRIMARY KEY DEFAULT uuidv7(),
    at             timestamptz NOT NULL,
    entries        bigint      NOT NULL,
    last_no        bigint      NOT NULL,
    last_hash      bytea,
    changed        bigint[]    NOT NULL DEFAULT '{}',
    missing        bigint[]    NOT NULL DEFAULT '{}',
    incidents      integer     NOT NULL DEFAULT 0,
    lost_incidents integer     NOT NULL DEFAULT 0,
    no_schema      boolean     NOT NULL DEFAULT false,
    alerted_to     text[]      NOT NULL DEFAULT '{}',
    alerted_at     timestamptz
);
CREATE INDEX access_log_checks_at_idx ON access_log_checks (at DESC);
COMMENT ON TABLE access_log_checks IS 'retention: AUDIT_HEALTH (no personal data)';
