-- 0157_epochs_year_summaries: the year summary of a module for a child on *Rückmeldung, im Jahresbericht* (slice 2F.13, feature epochs;
-- REQ-CUST-ACAD-052; UJ-16.S54, E44): one text per child, module and school year. written_by is who wrote it first, updated_by who changed
-- it last. The previous binary neither reads nor writes the table.

CREATE TABLE year_summaries (
    student_id       uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    module_id        uuid        NOT NULL REFERENCES modules (module_id) ON DELETE CASCADE,
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    text             text        NOT NULL CHECK (char_length(text) <= 1000),
    written_by       uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_by       uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at       timestamptz NOT NULL,
    row_version      bigint      NOT NULL DEFAULT 1,
    PRIMARY KEY (student_id, module_id, academic_year_id)
);
COMMENT ON TABLE year_summaries IS 'retention: ACADEMIC (the year summary of a student in a module)';
