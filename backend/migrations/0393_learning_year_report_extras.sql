-- 0393_learning_year_report_extras: a field that stands only in the report of one child (feature learning, slice 6B.6; REQ-CUST-ACAD-077;
-- UJ-02.S97; YEAR-REPORT §4). Its text is a row of year_report_fields with extra_id in the place of block_id. The previous binary never writes
-- extra_id, and its ON CONFLICT names the constraint, which keeps its name and what it held.
-- After a rollback it cannot read a text with block_id NULL: the rows of year_report_extras are deleted first then.

CREATE TABLE year_report_extras (
    extra_id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    report_id           uuid        NOT NULL REFERENCES year_reports (report_id) ON DELETE CASCADE,
    section_id          uuid        NOT NULL REFERENCES year_report_sections (section_id),
    position            integer     NOT NULL,
    title               text        NOT NULL CHECK (title <> '' AND char_length(title) <= 120),
    responsible_user_id uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_by          uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at          timestamptz NOT NULL
);
CREATE INDEX year_report_extras_report_idx ON year_report_extras (report_id);
COMMENT ON TABLE year_report_extras IS 'retention: ACADEMIC (a field of the year report of one child)';

ALTER TABLE year_report_fields ADD COLUMN extra_id uuid REFERENCES year_report_extras (extra_id) ON DELETE CASCADE;
ALTER TABLE year_report_fields ADD CONSTRAINT year_report_fields_place CHECK (block_id IS NULL OR extra_id IS NULL);
ALTER TABLE year_report_fields DROP CONSTRAINT year_report_fields_once;
ALTER TABLE year_report_fields ADD CONSTRAINT year_report_fields_once UNIQUE NULLS NOT DISTINCT (report_id, block_id, extra_id, item_id, part);
CREATE INDEX year_report_fields_extra_idx ON year_report_fields (extra_id) WHERE extra_id IS NOT NULL;
