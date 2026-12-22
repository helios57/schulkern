-- 0386_epochs_plan_texts: the student's own text in a module of her week plan, for example what she works on in the study time (issue #426,
-- feature epochs; REQ-CUST-ACAD-086; UJ-02.S104 to UJ-02.S106, UJ-02.E104). plan_texts holds at most one text of an enrolment for every
-- week of the epoch (week_start NULL) and one for a single week, which goes before it. offering_types.own_text says whether the offerings of
-- an Art have such a text; NULL is the default of its kind: on for study time, off for every other. The previous binary neither reads nor
-- writes either.

CREATE TABLE plan_texts (
    plan_text_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    enrolment_id uuid        NOT NULL REFERENCES enrolments (enrolment_id) ON DELETE CASCADE,
    week_start   date        CHECK (extract(isodow FROM week_start) = 1),
    text         text        NOT NULL CHECK (btrim(text) <> '' AND char_length(text) <= 80),
    updated_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL,
    CONSTRAINT plan_texts_week_key UNIQUE NULLS NOT DISTINCT (enrolment_id, week_start)
);
COMMENT ON TABLE plan_texts IS 'retention: ACADEMIC (what a student writes into her week plan)';

ALTER TABLE offering_types ADD COLUMN own_text boolean;
