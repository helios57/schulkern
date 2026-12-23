-- 0390_epochs_year_general_texts: the description of an offering for the year report (feature epochs, slice 6B.4; REQ-CUST-ACAD-072, -052;
-- UJ-02.S85, E18; YEAR-REPORT §3). One text per module and school year for all its students; without a row the general part of the
-- feedback of the latest epoch stands for it. A year summary that is written in a year report takes 4000 characters instead of 1000; the
-- tab of the offerings still takes 1000. The previous binary neither reads nor writes the new table.

CREATE TABLE year_general_texts (
    module_id        uuid        NOT NULL REFERENCES modules (module_id) ON DELETE CASCADE,
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    text             text        NOT NULL CHECK (char_length(text) <= 4000),
    written_by       uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_by       uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at       timestamptz NOT NULL,
    row_version      bigint      NOT NULL DEFAULT 1,
    PRIMARY KEY (module_id, academic_year_id)
);
COMMENT ON TABLE year_general_texts IS 'retention: ACADEMIC (the description of an offering in the year reports, no student)';

ALTER TABLE year_summaries DROP CONSTRAINT year_summaries_text_check;
ALTER TABLE year_summaries ADD CONSTRAINT year_summaries_text_check CHECK (char_length(text) <= 4000);
