-- 0277_learning_year_reports: the year report of one child (feature learning, slice 6B.2; REQ-CUST-ACAD-071, REQ-CUST-GOV-046; UJ-02.S82,
-- S83, E80, E95; YEAR-REPORT §4). A report begins with its first saved field; before that it is computed from the template.
-- facts_changed_at: her name or form changed since; facts_seen_at: the coach clicked the note away. The previous binary neither reads
-- nor writes these tables.

CREATE TABLE year_reports (
    report_id        uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id       uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    template_id      uuid        NOT NULL REFERENCES year_report_templates (template_id),
    state            text        NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT', 'READING', 'READ', 'FINISHED')),
    content_version  bigint      NOT NULL DEFAULT 0,
    facts_changed_at timestamptz,
    facts_seen_at    timestamptz,
    created_at       timestamptz NOT NULL,
    row_version      bigint      NOT NULL DEFAULT 1,
    UNIQUE (student_id, academic_year_id)
);
CREATE INDEX year_reports_template_idx ON year_reports (template_id);
COMMENT ON TABLE year_reports IS 'retention: ACADEMIC';

-- What a person did to one field: a row only then. item_id is the module or the subject of a field of a MODULES or OFFERINGS block
-- (modules are a table of the feature epochs, so there is no foreign key). text NULL is automatic: from the template, the sentence or
-- a draft. A sentence that is removed is archived and stays chosen.
CREATE TABLE year_report_fields (
    field_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    report_id   uuid        NOT NULL REFERENCES year_reports (report_id) ON DELETE CASCADE,
    block_id    uuid        REFERENCES year_report_blocks (block_id),
    item_id     uuid,
    part        text        NOT NULL DEFAULT 'TEXT' CHECK (part IN ('TEXT', 'OPENING', 'GENERAL', 'PERSONAL')),
    sentence_id uuid        REFERENCES year_report_sentences (sentence_id),
    text        text        CHECK (char_length(text) <= 12000),
    omitted     boolean     NOT NULL DEFAULT false,
    written_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at  timestamptz NOT NULL,
    row_version bigint      NOT NULL DEFAULT 1,
    CONSTRAINT year_report_fields_once UNIQUE NULLS NOT DISTINCT (report_id, block_id, item_id, part)
);
CREATE INDEX year_report_fields_block_idx ON year_report_fields (block_id);
COMMENT ON TABLE year_report_fields IS 'retention: ACADEMIC (the texts of a year report)';
