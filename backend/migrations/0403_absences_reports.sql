-- 0403_absences: the absences of the children (feature absences, slice 6C.1; REQ-CUST-OPS-001, REQ-CUST-OPS-002; UJ-03.S73, E8, E15, E73;
-- DATA-MODEL §3). The previous binary neither reads nor writes these tables.

-- Why a child is absent: the school's list. A built-in category is named by the page in the reader's language, another one by its label.
CREATE TABLE absence_categories (
    category_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    builtin     text        UNIQUE CHECK (builtin IN ('ILLNESS', 'APPOINTMENT', 'FAMILY')),
    label       text        CHECK (btrim(label) <> '' AND char_length(label) <= 40),
    position    smallint    NOT NULL,
    archived_at timestamptz,
    CHECK (num_nonnulls(builtin, label) > 0)
);
INSERT INTO absence_categories (builtin, position) VALUES ('ILLNESS', 1), ('APPOINTMENT', 2), ('FAMILY', 3);
COMMENT ON TABLE absence_categories IS 'retention: NONE (no personal data)';

-- An absence counts for the school days from first_day to last_day, each for the same part. Two reports may overlap; the days they cover
-- together count. A withdrawn one stays as a row. counts_since is when the school knew it: the report, or the secretary's confirmation of
-- days that were over (request_id). category_id and note are read by the reporter, the teachers and the office only. sent_first_day,
-- sent_last_day and sent_part are the days as the reporter left them: somebody else who shortens or withdraws the report changes only what
-- counts, so a guardian whom a pickup restriction names reads what she sent and nothing about what became of it.
CREATE TABLE absences (
    absence_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id      uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    first_day       date        NOT NULL,
    last_day        date        NOT NULL,
    part            text        NOT NULL CHECK (part IN ('DAY', 'AM', 'PM')),
    sent_first_day  date        NOT NULL,
    sent_last_day   date        NOT NULL,
    sent_part       text        NOT NULL CHECK (sent_part IN ('DAY', 'AM', 'PM')),
    category_id     uuid        NOT NULL REFERENCES absence_categories (category_id),
    note            text        CHECK (note <> '' AND char_length(note) <= 500),
    reported_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    reported_at     timestamptz NOT NULL,
    counts_since    timestamptz NOT NULL,
    request_id      uuid        REFERENCES override_requests (request_id) ON DELETE SET NULL,
    override_reason text        CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    override_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    override_at     timestamptz,
    cancelled_at    timestamptz,
    cancelled_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    row_version     bigint      NOT NULL DEFAULT 1,
    CHECK (first_day <= last_day),
    CHECK (sent_first_day <= sent_last_day)
);
CREATE INDEX absences_student ON absences (student_id, first_day) WHERE cancelled_at IS NULL;
CREATE INDEX absences_days ON absences (first_day, last_day) WHERE cancelled_at IS NULL;
COMMENT ON TABLE absences IS 'retention: OPERATIONAL (when a child was absent, why, and the note for the teachers)';

-- What waits for the office is the command as the family sent it, with the category and the note: it goes with the absences and not with the
-- requests about a student's plan.
COMMENT ON COLUMN override_requests.payload IS 'retention: the category of the feature that stored it; OPERATIONAL for absences.* (the days, the category and the note of a report)';
