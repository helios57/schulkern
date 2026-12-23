-- 0395_learning_year_report_reading: who reads whose reports, the notes of a reader, and which notices of the timeline went out (feature learning,
-- slice 6B.8; REQ-CUST-ACAD-073, -074; UJ-02.S90, S91, E84, E85; YEAR-REPORT §5). The previous binary neither reads nor writes any of this; a
-- report it finds in the state READING or READ is a draft for it.

CREATE TABLE year_report_readers (
    template_id    uuid NOT NULL REFERENCES year_report_templates (template_id) ON DELETE CASCADE,
    coach_user_id  uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    reader_user_id uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (template_id, coach_user_id),
    CHECK (coach_user_id <> reader_user_id)
);
CREATE INDEX year_report_readers_reader_idx ON year_report_readers (reader_user_id);
COMMENT ON TABLE year_report_readers IS 'retention: OPERATIONAL (who reads the reports of a coach)';

-- Who reads the report, from the click of the coach on; read_at: she has.
ALTER TABLE year_reports ADD COLUMN reader_user_id uuid REFERENCES users (user_id) ON DELETE SET NULL, ADD COLUMN read_at timestamptz;
CREATE INDEX year_reports_reader_idx ON year_reports (reader_user_id) WHERE reader_user_id IS NOT NULL;

CREATE TABLE year_report_notes (
    note_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    report_id  uuid        NOT NULL REFERENCES year_reports (report_id) ON DELETE CASCADE,
    section_id uuid        NOT NULL REFERENCES year_report_sections (section_id),
    text       text        NOT NULL CHECK (text <> '' AND char_length(text) <= 1000),
    written_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    written_at timestamptz NOT NULL,
    done_at    timestamptz
);
CREATE INDEX year_report_notes_report_idx ON year_report_notes (report_id);
COMMENT ON TABLE year_report_notes IS 'retention: OPERATIONAL (deleted when the report is finished)';

-- A notice of the timeline goes out once, whatever happens to the day afterwards.
ALTER TABLE year_report_stages ADD COLUMN reminded_at timestamptz;
ALTER TABLE year_report_templates ADD COLUMN opened_told_at timestamptz;
UPDATE year_report_templates SET opened_told_at = updated_at;
