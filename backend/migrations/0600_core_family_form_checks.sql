-- The yearly check of the form of the families (REQ-CUST-GOV-081 and -082; UJ-17.S190 to S193, E190, E191; slice 9B.42): the school admin asks every family to
-- look through its form until a deadline, whoever has not confirmed is reminded, a child who comes later is asked on her own, and the office enters what a
-- family wrote on paper. An answer, a change and a confirmation remember who entered them for a guardian; NULL is the guardian herself, as for every row so far.

CREATE TABLE family_form_checks (
    check_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    deadline    date        NOT NULL,
    remind_days smallint[]  NOT NULL CHECK (cardinality(remind_days) <= 5), -- how many days before a deadline a family is reminded, 0 on the day itself
    entry_days  smallint    NOT NULL CHECK (entry_days BETWEEN 1 AND 90),   -- how many days a family has that comes later
    started_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    started_at  timestamptz NOT NULL,
    ended_at    timestamptz,
    row_version bigint      NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX family_form_checks_open_idx ON family_form_checks ((true)) WHERE ended_at IS NULL;
COMMENT ON TABLE family_form_checks IS 'retention: NONE (dates of the school, no personal data beside who started it)';

-- Since when an answer is expected for a child, one row each; asked_at is NULL when none is any more, because the check was ended. A child without a row is new.
CREATE TABLE family_form_asks (
    student_id    uuid        PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    check_id      uuid        REFERENCES family_form_checks (check_id) ON DELETE SET NULL, -- NULL for a child who came later
    asked_at      timestamptz,
    deadline      date,
    last_reminder date,        -- the day of the last reminder that the program sent: each is sent once
    reminded_at   timestamptz, -- the last reminder of any kind, for the list
    CHECK ((asked_at IS NULL) = (deadline IS NULL))
);
CREATE INDEX family_form_asks_check_idx ON family_form_asks (check_id);
COMMENT ON TABLE family_form_asks IS 'retention: OPERATIONAL (until the child has left)';

-- The one rule of which families still owe their answer: asked, and nobody has confirmed since. Whether the child has left is asked of core attending.At.
CREATE VIEW family_form_open AS
    SELECT a.student_id, a.check_id, a.asked_at, a.deadline, a.last_reminder, a.reminded_at FROM family_form_asks a
    WHERE a.asked_at IS NOT NULL
      AND NOT EXISTS (SELECT 1 FROM family_form_confirmations c WHERE c.student_id = a.student_id AND c.confirmed_at >= a.asked_at);

ALTER TABLE family_form_answers ADD COLUMN entered_by uuid REFERENCES users (user_id) ON DELETE CASCADE;
ALTER TABLE family_form_answers DROP CONSTRAINT family_form_answers_student_id_user_id_field_key_key;
CREATE UNIQUE INDEX family_form_answers_one_idx ON family_form_answers (student_id, user_id, field_key, entered_by) NULLS NOT DISTINCT;
ALTER TABLE family_form_changes ADD COLUMN entered_by uuid REFERENCES users (user_id) ON DELETE SET NULL;
ALTER TABLE family_form_confirmations ADD COLUMN entered_by uuid REFERENCES users (user_id) ON DELETE SET NULL;
