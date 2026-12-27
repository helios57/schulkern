-- 0634_core_child_list_fields: the own fields of a list of children, who fills them in, and with whom it is shared (package childlists; slice 9B.22; REQ-CUST-GOV-093,
-- -094; UJ-17.S212 to S214, E213 to E216; DATA-MODEL §4). The request to the parents is an announcement of the feature comm (0635).

-- asked: the parents were asked, so the own fields stay as they are and the office opens the list too. narrowed: the fields that narrowed the list when it had answers or
-- its parents were asked, also after their filter is gone: whoever does not read them of a child does not read the own fields either, because an answer tells who was asked.
ALTER TABLE child_lists
    ADD COLUMN note  text    NOT NULL DEFAULT '' CHECK (char_length(note) <= 2000),
    ADD COLUMN asked boolean NOT NULL DEFAULT false,
    ADD COLUMN narrowed text[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT child_lists_asked_check CHECK (NOT asked OR owner_id IS NOT NULL);

CREATE TABLE child_list_shares (
    list_id uuid NOT NULL REFERENCES child_lists (list_id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (list_id, user_id)
);
CREATE INDEX child_list_shares_user_idx ON child_list_shares (user_id);
COMMENT ON TABLE child_list_shares IS 'retention: OPERATIONAL (with its list)';

CREATE TABLE child_list_fields (
    field_id   uuid     PRIMARY KEY DEFAULT uuidv7(),
    list_id    uuid     NOT NULL REFERENCES child_lists (list_id) ON DELETE CASCADE,
    place      smallint NOT NULL,
    name       text     NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    kind       text     NOT NULL CHECK (kind IN ('TEXT', 'NUMBER', 'YES_NO', 'CHOICE', 'DAY')),
    options    text[]   NOT NULL DEFAULT '{}',
    per_family boolean  NOT NULL,
    CHECK ((kind = 'CHOICE') = (cardinality(options) BETWEEN 2 AND 20) AND (kind = 'CHOICE' OR options = '{}'))
);
CREATE INDEX child_list_fields_list_idx ON child_list_fields (list_id);
COMMENT ON TABLE child_list_fields IS 'retention: OPERATIONAL (with its list)';

-- One answer for each child, or for each household; a guardian without a household answers for herself. unit_id is whose it is. value_sealed has the
-- AAD = unit_id ":" field_id; NULL: answered and left empty.
CREATE TABLE child_list_answers (
    field_id     uuid        NOT NULL REFERENCES child_list_fields (field_id) ON DELETE CASCADE,
    student_id   uuid        REFERENCES students (student_id) ON DELETE CASCADE,
    household_id uuid        REFERENCES households (household_id) ON DELETE CASCADE,
    guardian_id  uuid        REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    unit_id      uuid        NOT NULL GENERATED ALWAYS AS (coalesce(student_id, household_id, guardian_id)) STORED,
    value_sealed bytea       CHECK (octet_length(value_sealed) > 14),
    answered_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    answered_at  timestamptz NOT NULL,
    PRIMARY KEY (field_id, unit_id),
    CHECK (num_nonnulls(student_id, household_id, guardian_id) = 1)
);
CREATE INDEX child_list_answers_unit_idx ON child_list_answers (unit_id);
CREATE INDEX child_list_answers_student_idx ON child_list_answers (student_id);
CREATE INDEX child_list_answers_household_idx ON child_list_answers (household_id);
CREATE INDEX child_list_answers_guardian_idx ON child_list_answers (guardian_id);
COMMENT ON TABLE child_list_answers IS 'retention: HEALTH (one year after the child left, or the last child of the family, core attending.At)';
