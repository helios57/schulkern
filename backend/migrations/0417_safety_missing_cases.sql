-- 0417_safety_missing_cases: a child who is missing after an alarm (REQ-CUST-SAFE-002, -008, -015; slice 7B.5; UJ-09.S89, S91, E86, E91).

-- One row: who is told at once besides every school admin, whether the parents wait until a school admin decides it, and after how many minutes without
-- a decision everybody who can decide hears again.
CREATE TABLE safety_settings (
    id                       boolean  PRIMARY KEY DEFAULT true CHECK (id),
    evacuation_tells_office  boolean  NOT NULL DEFAULT true,
    evacuation_tells_coach   boolean  NOT NULL DEFAULT false,
    evacuation_parents_wait  boolean  NOT NULL DEFAULT false,
    take_over_minutes        smallint NOT NULL DEFAULT 5 CHECK (take_over_minutes BETWEEN 1 AND 60),
    row_version              bigint   NOT NULL DEFAULT 1
);
COMMENT ON TABLE safety_settings IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO safety_settings DEFAULT VALUES;

-- A child who is missing, one case for each alarm. told: whom whoever ended the alarm had told. parents_wait_since: the parents wait for a school admin;
-- parents_told_by is NULL when the setting told them at once. parents_tried_at: they should have heard, and nobody could be reached; parents_missed names whom
-- nothing reached. seen_*: what the ticks say that arrived after the end. tells_office: whether the setting
-- named the secretary. outcome_user_id: the parent with whom she was.
CREATE TABLE missing_child_cases (
    case_id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id         uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    source             text        NOT NULL CHECK (source IN ('EVACUATION')),
    event_id           uuid        REFERENCES evacuation_events (event_id) ON DELETE SET NULL,
    drill              boolean     NOT NULL,
    site_name          text        NOT NULL,
    class_name         text        NOT NULL,
    opened_at          timestamptz NOT NULL,
    opened_by          uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    told               text        NOT NULL,
    tells_office       boolean     NOT NULL,
    parents_wait_since timestamptz,
    parents_told_at    timestamptz,
    parents_told_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    parents_tried_at   timestamptz,
    parents_missed     text[]      NOT NULL DEFAULT '{}',
    police_at          timestamptz,
    police_by          uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    police_off_at      timestamptz,
    police_off_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    seen_state         text        CHECK (seen_state IN ('PRESENT', 'NOT_HERE')),
    seen_at            timestamptz,
    seen_by            uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    seen_received_at   timestamptz,
    closed_at          timestamptz,
    closed_by          uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    outcome            text        CHECK (outcome IN ('FOUND', 'WITH_PARENT')),
    outcome_user_id    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    row_version        bigint      NOT NULL DEFAULT 1,
    UNIQUE (event_id, student_id),
    CHECK ((closed_at IS NULL) = (outcome IS NULL)),
    CHECK (police_off_at IS NULL OR police_at IS NOT NULL)
);
CREATE INDEX missing_child_cases_student_idx ON missing_child_cases (student_id);
CREATE INDEX missing_child_cases_open_idx ON missing_child_cases (opened_at) WHERE closed_at IS NULL;
CREATE INDEX missing_child_cases_opened_by_idx ON missing_child_cases (opened_by);
CREATE INDEX missing_child_cases_parents_by_idx ON missing_child_cases (parents_told_by);
CREATE INDEX missing_child_cases_police_by_idx ON missing_child_cases (police_by);
CREATE INDEX missing_child_cases_police_off_idx ON missing_child_cases (police_off_by);
CREATE INDEX missing_child_cases_seen_by_idx ON missing_child_cases (seen_by);
CREATE INDEX missing_child_cases_closed_by_idx ON missing_child_cases (closed_by);
CREATE INDEX missing_child_cases_outcome_idx ON missing_child_cases (outcome_user_id);
COMMENT ON TABLE missing_child_cases IS 'retention: SAFETY';

-- Who knows of a case: the same people hear what becomes of it. parent: told as a guardian of the child.
CREATE TABLE missing_child_told (
    case_id uuid    NOT NULL REFERENCES missing_child_cases (case_id) ON DELETE CASCADE,
    user_id uuid    NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    parent  boolean NOT NULL,
    PRIMARY KEY (case_id, user_id)
);
CREATE INDEX missing_child_told_user_idx ON missing_child_told (user_id);
COMMENT ON TABLE missing_child_told IS 'retention: SAFETY (with its case)';

-- What each parent answered, the last answer.
CREATE TABLE missing_child_answers (
    case_id     uuid        NOT NULL REFERENCES missing_child_cases (case_id) ON DELETE CASCADE,
    user_id     uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    with_me     boolean     NOT NULL,
    answered_at timestamptz NOT NULL,
    PRIMARY KEY (case_id, user_id)
);
CREATE INDEX missing_child_answers_user_idx ON missing_child_answers (user_id);
COMMENT ON TABLE missing_child_answers IS 'retention: SAFETY (with its case)';
