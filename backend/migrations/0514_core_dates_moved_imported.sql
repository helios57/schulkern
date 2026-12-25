-- 0514_core_dates_moved_imported: a new date tells whom it is for, a moved one says from when, holidays are read from a calendar file as drafts, and the
-- letter with the dates has a text (REQ-CUST-COMM-021 to -024; UJ-17.S145, S147, S152 to S155, E146 to E148; #447, #510, #513).

-- The first day it was announced for, while it is on another one (*verschoben vom*); a correction leaves nothing here.
ALTER TABLE school_holidays
    ADD COLUMN moved_from      date,
    ADD COLUMN moved_from_last date,
    ADD CONSTRAINT school_holidays_moved_check CHECK ((moved_from IS NULL) = (moved_from_last IS NULL) AND moved_from_last >= moved_from);

-- A draft of a kind for days off is a holiday that is not released: it stands here, where nobody but the office reads it, and the release makes it a row of
-- school_holidays, so whatever asks for the holidays never meets a draft. replaces: the released holiday that it changes; that one holds until then.
-- replaces_version: how that holiday stood when the draft was made; when it was changed since, somebody chooses. together: the draft came with others, by a
-- copy or from a file, and is meant for the common release, which tells nobody.
ALTER TABLE school_dates
    ADD COLUMN moved_from      date,
    ADD COLUMN moved_from_last date,
    ADD COLUMN replaces        uuid REFERENCES school_holidays (holiday_id) ON DELETE SET NULL,
    ADD COLUMN replaces_version bigint,
    ADD COLUMN together        boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT school_dates_moved_check CHECK ((moved_from IS NULL) = (moved_from_last IS NULL) AND moved_from_last >= moved_from),
    ADD CONSTRAINT school_dates_replaces_check CHECK (replaces IS NULL OR draft);
CREATE UNIQUE INDEX school_dates_replaces_key ON school_dates (replaces);

-- What a school year has once for all its dates. dates_released: its drafts were released together, so a date that comes later tells whom it is for.
CREATE TABLE school_date_years (
    academic_year_id uuid    PRIMARY KEY REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    dates_released   boolean NOT NULL DEFAULT false,
    letter_text      text    NOT NULL DEFAULT '' CHECK (char_length(letter_text) <= 4000),
    letter_version   bigint  NOT NULL DEFAULT 0 -- counts the changes of the text
);
COMMENT ON TABLE school_date_years IS 'retention: NONE (no personal data)';

INSERT INTO school_date_years (academic_year_id, dates_released)
SELECT academic_year_id, true FROM school_dates GROUP BY academic_year_id HAVING bool_and(NOT draft) AND bool_or(copied_from IS NOT NULL);

-- What a calendar file said when it was read last, by the entry of the file: a holiday that says something else now was changed by the school. date_id is the
-- draft or the holiday it became; it may be gone, then the school removed it.
CREATE TABLE school_date_imports (
    academic_year_id uuid NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    entry            text NOT NULL CHECK (char_length(entry) <= 300),
    date_id          uuid NOT NULL,
    title            text NOT NULL,
    first_day        date NOT NULL,
    last_day         date NOT NULL,
    PRIMARY KEY (academic_year_id, entry)
);
CREATE INDEX school_date_imports_date_idx ON school_date_imports (date_id);
COMMENT ON TABLE school_date_imports IS 'retention: NONE (no personal data)';

-- Who has the letter with the dates: one for the guardians of a household who read about the same children, so a tick is one of a guardian about a child.
-- guardian_id is NULL for a child about whom no guardian may read. date_letters (0398) keeps the ticks of the previous binary; they are taken over for every
-- guardian of the child of that day.
CREATE TABLE date_letter_receipts (
    academic_year_id uuid NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    student_id       uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    guardian_id      uuid REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    received_on      date NOT NULL,
    UNIQUE NULLS NOT DISTINCT (academic_year_id, student_id, guardian_id)
);
CREATE INDEX date_letter_receipts_student_idx ON date_letter_receipts (student_id);
CREATE INDEX date_letter_receipts_guardian_idx ON date_letter_receipts (guardian_id);
COMMENT ON TABLE date_letter_receipts IS 'retention: OPERATIONAL';

INSERT INTO date_letter_receipts (academic_year_id, student_id, guardian_id, received_on)
SELECT l.academic_year_id, l.student_id, sg.guardian_id, l.received_on
FROM date_letters l LEFT JOIN student_guardians sg ON sg.student_id = l.student_id AND sg.valid_period @> l.received_on AND NOT sg.info_only AND (sg.custody OR sg.academic_view);
