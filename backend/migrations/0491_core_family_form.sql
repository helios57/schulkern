-- 0491_core_family_form: the form of the families (Organisatorisches; package familyform; slice 9B.18; REQ-CUST-GOV-074 to -076; UJ-17.S160 to S163;
-- DATA-MODEL §2). What a block holds stands where it stood before; here are the blocks, the answers to the school's own fields, and what the families have
-- asked for until the office has decided. The previous binary neither reads nor writes these tables.

-- More than one nationality and language of a child: the first stays in students.nationality and students.first_language, which the statistics need.
ALTER TABLE students
    ADD COLUMN more_nationalities text[] NOT NULL DEFAULT '{}' CHECK (array_to_string(more_nationalities, ',') ~ '^([A-Z]{2}(,[A-Z]{2})*)?$'),
    ADD COLUMN more_languages     text[] NOT NULL DEFAULT '{}' CHECK (array_to_string(more_languages, ',') ~ '^([a-z]{2}(,[a-z]{2})*)?$');

-- A block: one of the program (builtin) or one of the school (title). place is the order in which a new level shows them.
CREATE TABLE family_form_blocks (
    block_id    uuid     PRIMARY KEY DEFAULT uuidv7(),
    builtin     text     UNIQUE CHECK (builtin ~ '^[A-Z_]{1,40}$'),
    title       text     CHECK (char_length(title) BETWEEN 1 AND 80),
    note        text     NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    readers     text     NOT NULL DEFAULT 'OFFICE' CHECK (readers IN ('OFFICE', 'TEACHERS')),
    place       integer  NOT NULL,
    row_version bigint   NOT NULL DEFAULT 1,
    CHECK ((builtin IS NULL) <> (title IS NULL))
);
CREATE UNIQUE INDEX family_form_blocks_title_idx ON family_form_blocks (lower(title)) WHERE title IS NOT NULL;
COMMENT ON TABLE family_form_blocks IS 'retention: NONE (a school setting, no personal data)';

-- The fields whose answers are kept here: those of the school's blocks (name), and two of the program (builtin).
CREATE TABLE family_form_fields (
    field_id uuid     PRIMARY KEY DEFAULT uuidv7(),
    block_id uuid     NOT NULL REFERENCES family_form_blocks (block_id) ON DELETE CASCADE,
    builtin  text     UNIQUE CHECK (builtin ~ '^[A-Z_]{1,40}$'),
    name     text     CHECK (char_length(name) BETWEEN 1 AND 80),
    kind     text     NOT NULL CHECK (kind IN ('TEXT', 'NUMBER', 'YES_NO', 'CHOICE')),
    place    integer  NOT NULL,
    CHECK ((builtin IS NULL) <> (name IS NULL))
);
CREATE INDEX family_form_fields_block_idx ON family_form_fields (block_id);
COMMENT ON TABLE family_form_fields IS 'retention: NONE (a school setting, no personal data)';

CREATE TABLE family_form_options (
    option_id uuid    PRIMARY KEY DEFAULT uuidv7(),
    field_id  uuid    NOT NULL REFERENCES family_form_fields (field_id) ON DELETE CASCADE,
    builtin   text    CHECK (builtin ~ '^[A-Z_]{1,40}$'),
    name      text    CHECK (char_length(name) BETWEEN 1 AND 60),
    place     integer NOT NULL,
    CHECK ((builtin IS NULL) <> (name IS NULL))
);
CREATE INDEX family_form_options_field_idx ON family_form_options (field_id);
COMMENT ON TABLE family_form_options IS 'retention: NONE (a school setting, no personal data)';

INSERT INTO family_form_blocks (builtin, readers, place) VALUES
    ('PERSONAL', 'OFFICE', 1), ('OWN_CONTACT', 'OFFICE', 2), ('CONTACTS', 'OFFICE', 3), ('PHONES', 'OFFICE', 4), ('HALF_DAYS', 'OFFICE', 5), ('LUNCH', 'OFFICE', 6),
    ('TRAVELCARD', 'TEACHERS', 7), ('IMPORTANT', 'OFFICE', 8), ('DIAGNOSES', 'OFFICE', 9), ('SKILLS', 'TEACHERS', 10);
INSERT INTO family_form_fields (block_id, builtin, kind, place)
    SELECT block_id, builtin, CASE builtin WHEN 'TRAVELCARD' THEN 'CHOICE' ELSE 'TEXT' END, 1 FROM family_form_blocks WHERE builtin IN ('TRAVELCARD', 'SKILLS');
INSERT INTO family_form_options (field_id, builtin, place)
    SELECT f.field_id, o.builtin, o.place FROM family_form_fields f, (VALUES ('GA', 1), ('HALF_FARE', 2), ('NONE', 3)) o (builtin, place) WHERE f.builtin = 'TRAVELCARD';

-- What a level shows. A level without a row shows every block, in the order of the blocks.
CREATE TABLE family_form_levels (
    level_id    uuid   PRIMARY KEY REFERENCES school_levels (level_id) ON DELETE CASCADE,
    row_version bigint NOT NULL DEFAULT 1
);
COMMENT ON TABLE family_form_levels IS 'retention: NONE (a school setting, no personal data)';
CREATE TABLE family_form_level_blocks (
    level_id uuid    NOT NULL REFERENCES family_form_levels (level_id) ON DELETE CASCADE,
    block_id uuid    NOT NULL REFERENCES family_form_blocks (block_id) ON DELETE CASCADE,
    place    integer NOT NULL,
    PRIMARY KEY (level_id, block_id)
);
CREATE INDEX family_form_level_blocks_block_idx ON family_form_level_blocks (block_id);
COMMENT ON TABLE family_form_level_blocks IS 'retention: NONE (a school setting, no personal data)';

-- The answer of a child to a field of family_form_fields, sealed with internal/crypto: AAD = student_id ":" field_id, because nobody knows what a school asks.
CREATE TABLE child_field_values (
    student_id   uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    field_id     uuid        NOT NULL REFERENCES family_form_fields (field_id),
    value_sealed bytea       NOT NULL CHECK (octet_length(value_sealed) > 14),
    updated_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL,
    PRIMARY KEY (student_id, field_id)
);
CREATE INDEX child_field_values_field_idx ON child_field_values (field_id);
COMMENT ON TABLE child_field_values IS 'retention: HEALTH (one year after the child left, core attending.At)';

-- The answer of a guardian that she has not confirmed yet. payload_sealed holds what she found and what she answers, AAD = student_id ":" answer_id. over is the
-- change that waited when she answered. owner is her account for a field about herself, NULL for one about the child.
CREATE TABLE family_form_answers (
    answer_id      uuid        PRIMARY KEY,
    student_id     uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    user_id        uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    field_key      text        NOT NULL CHECK (char_length(field_key) BETWEEN 1 AND 80),
    payload_sealed bytea       NOT NULL CHECK (octet_length(payload_sealed) > 14),
    over           uuid,
    saved_at       timestamptz NOT NULL,
    row_version    bigint      NOT NULL DEFAULT 1,
    UNIQUE (student_id, user_id, field_key),
    UNIQUE (student_id, answer_id) -- what the sealed value is bound to
);
COMMENT ON TABLE family_form_answers IS 'retention: HEALTH (one year after the last save)';

-- A change a guardian confirmed. It waits for the office; the payload, as above with change_id, goes with the decision.
CREATE TABLE family_form_changes (
    change_id      uuid        PRIMARY KEY,
    student_id     uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    field_key      text        NOT NULL CHECK (char_length(field_key) BETWEEN 1 AND 80),
    owner          uuid        REFERENCES users (user_id) ON DELETE CASCADE,
    payload_sealed bytea       CHECK (octet_length(payload_sealed) > 14),
    asked_by       uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    asked_at       timestamptz NOT NULL,
    state          text        NOT NULL DEFAULT 'WAITING' CHECK (state IN ('WAITING', 'ACCEPTED', 'DECLINED', 'CLOSED')), -- CLOSED: the child has left
    decided_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    decided_at     timestamptz,
    reason_sealed  bytea       CHECK (octet_length(reason_sealed) > 14),
    passed_on_at   timestamptz, -- when a secretary gave it to the school admins, whose rule it leaves aside
    UNIQUE (student_id, change_id), -- what the sealed values are bound to
    CHECK ((state = 'WAITING') = (payload_sealed IS NOT NULL)),
    CHECK ((state = 'WAITING') = (decided_at IS NULL))
);
CREATE UNIQUE INDEX family_form_changes_waiting_idx ON family_form_changes (student_id, field_key, owner) NULLS NOT DISTINCT WHERE state = 'WAITING';
CREATE INDEX family_form_changes_student_idx ON family_form_changes (student_id, state);
COMMENT ON TABLE family_form_changes IS 'retention: HEALTH (one year after the decision; without its values from then on)';

-- Who confirmed the form of a child, and when.
CREATE TABLE family_form_confirmations (
    confirmation_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id      uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    user_id         uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    confirmed_at    timestamptz NOT NULL
);
CREATE INDEX family_form_confirmations_student_idx ON family_form_confirmations (student_id, confirmed_at DESC);
COMMENT ON TABLE family_form_confirmations IS 'retention: OPERATIONAL (one year after the child left, core attending.At)';
