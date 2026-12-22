-- 0156_epochs_level_evaluation: how the modules of each level's students are evaluated, and the feedback of an offering (slice 2F.12,
-- feature epochs; REQ-CUST-ACAD-051; UJ-17.S89, UJ-16.S53). A level without a row has completion sheets, so nothing changes until the
-- school sets something; the setting goes with its level. offering_feedback holds the general part of an offering (one offering is one
-- epoch), offering_feedback_entries the sentences of one participant. The previous binary neither reads nor writes the tables.

CREATE TABLE level_evaluations (
    level_id   uuid        PRIMARY KEY REFERENCES school_levels (level_id) ON DELETE CASCADE,
    mode       text        NOT NULL CHECK (mode IN ('COMPLETION_SHEET', 'FEEDBACK', 'FEEDBACK_YEAR_REPORT')),
    updated_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL
);
COMMENT ON TABLE level_evaluations IS 'retention: NONE (no personal data)';

CREATE TABLE offering_feedback (
    offering_id  uuid        PRIMARY KEY REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    general_text text        NOT NULL CHECK (char_length(general_text) <= 1000),
    updated_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL,
    row_version  bigint      NOT NULL DEFAULT 1
);
COMMENT ON TABLE offering_feedback IS 'retention: ACADEMIC (the general part of the feedback of an offering)';

CREATE TABLE offering_feedback_entries (
    enrolment_id uuid        PRIMARY KEY REFERENCES enrolments (enrolment_id) ON DELETE CASCADE,
    text         text        NOT NULL CHECK (char_length(text) <= 400),
    updated_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL,
    row_version  bigint      NOT NULL DEFAULT 1
);
COMMENT ON TABLE offering_feedback_entries IS 'retention: ACADEMIC (the personal sentences of the feedback of a student)';
