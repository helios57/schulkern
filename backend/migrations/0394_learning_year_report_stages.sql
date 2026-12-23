-- 0394_learning_year_report_stages: the four stages of a template with their days, one reminder of a field per day, and the template a report had
-- before (feature learning, slice 6B.7; REQ-CUST-ACAD-071, -073; UJ-02.S87, S89, E83; YEAR-REPORT §4, §5). A template without rows has the four
-- stages without days. The previous binary neither reads nor writes any of this.

CREATE TABLE year_report_stages (
    template_id uuid    NOT NULL REFERENCES year_report_templates (template_id) ON DELETE CASCADE,
    stage       text    NOT NULL CHECK (stage IN ('FEEDBACK', 'WRITING', 'READING', 'FINISHED')),
    -- The school's own name; empty: the name in the language of whoever reads it.
    name        text    NOT NULL DEFAULT '' CHECK (char_length(name) <= 40),
    used        boolean NOT NULL DEFAULT true CHECK (used OR stage IN ('FEEDBACK', 'READING')),
    due_on      date,
    PRIMARY KEY (template_id, stage)
);
COMMENT ON TABLE year_report_stages IS 'retention: NONE (a school setting, no personal data)';

-- How many days before the end of a stage its people are reminded; 0 for never.
ALTER TABLE year_report_templates ADD COLUMN remind_days smallint NOT NULL DEFAULT 7 CHECK (remind_days BETWEEN 0 AND 30);

-- The template of a report before somebody chose another one: the way back.
ALTER TABLE year_reports ADD COLUMN previous_template_id uuid REFERENCES year_report_templates (template_id) ON DELETE SET NULL;
CREATE INDEX year_reports_previous_template_idx ON year_reports (previous_template_id) WHERE previous_template_id IS NOT NULL;

-- *Erinnern*: once a day per field. A report that nobody has begun has fields too, so the row names the child and the year. field_id is the block, or
-- the field that stands only in this report; for the description of an offering, one text for all its children, it is the module, without a child.
-- No foreign key, the row only counts on its day.
CREATE TABLE year_report_reminders (
    student_id       uuid        REFERENCES students (student_id) ON DELETE CASCADE,
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    field_id         uuid        NOT NULL,
    item_id          uuid,
    part             text        NOT NULL CHECK (part IN ('TEXT', 'OPENING', 'GENERAL', 'PERSONAL')),
    reminded_on      date        NOT NULL,
    reminded_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    CONSTRAINT year_report_reminders_once UNIQUE NULLS NOT DISTINCT (student_id, academic_year_id, field_id, item_id, part, reminded_on)
);
COMMENT ON TABLE year_report_reminders IS 'retention: OPERATIONAL (who was reminded of a field of a year report)';
