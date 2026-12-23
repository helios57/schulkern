-- 0392_learning_year_report_running_text: the text suggestions of the school and the ticks at the feedback beside a running text (feature
-- learning, slice 6B.5; REQ-CUST-ACAD-076; UJ-02.S96, S18, E94; YEAR-REPORT §4a). A suggestion with draft is a copy nobody released: only the
-- school admin reads it. The previous binary neither reads nor writes these tables.

CREATE TABLE year_report_suggestions (
    suggestion_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    template_id   uuid        NOT NULL REFERENCES year_report_templates (template_id) ON DELETE CASCADE,
    site_id       uuid        REFERENCES sites (site_id),
    position      integer     NOT NULL,
    title         text        NOT NULL CHECK (title <> '' AND char_length(title) <= 80),
    text          text        NOT NULL CHECK (text <> '' AND char_length(text) <= 4000),
    draft         boolean     NOT NULL DEFAULT false,
    archived_at   timestamptz,
    updated_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at    timestamptz NOT NULL,
    row_version   bigint      NOT NULL DEFAULT 1
);
CREATE INDEX year_report_suggestions_template_idx ON year_report_suggestions (template_id);
COMMENT ON TABLE year_report_suggestions IS 'retention: NONE (a school setting, no personal data)';

-- What the coach did with the feedback of an offering; module_id has no foreign key, because modules are a table of the feature epochs.
CREATE TABLE year_report_worked_in (
    report_id uuid        NOT NULL REFERENCES year_reports (report_id) ON DELETE CASCADE,
    module_id uuid        NOT NULL,
    state     text        NOT NULL CHECK (state IN ('WORKED_IN', 'NOT_USED')),
    set_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    set_at    timestamptz NOT NULL,
    PRIMARY KEY (report_id, module_id)
);
COMMENT ON TABLE year_report_worked_in IS 'retention: ACADEMIC (which feedback stands in the text of a year report)';
