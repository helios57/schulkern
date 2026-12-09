-- 0118_epochs_plan_reminders: the admin's reminder of missing plans (slice 2C.5, feature epochs;
-- REQ-CUST-ACAD-012; UJ-02.S5; DATA-MODEL §4, "Epoch plan"). One row per reminder sent: the enrolment
-- overview shows the newest one of the epoch. The row holds counts only, no names. The previous binary
-- neither reads nor writes the table.
CREATE TABLE plan_reminders (
    reminder_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    epoch_id    uuid        NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    sent_at     timestamptz NOT NULL,
    sent_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    students    integer     NOT NULL CHECK (students >= 0),
    coaches     integer     NOT NULL CHECK (coaches >= 0)
);
CREATE INDEX plan_reminders_epoch ON plan_reminders (epoch_id, sent_at DESC);
COMMENT ON TABLE plan_reminders IS 'retention: OPERATIONAL (when a reminder of missing plans went out and how many it reached; no names)';
