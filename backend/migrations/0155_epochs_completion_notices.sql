-- 0155_epochs_completion_notices: late completions with reminders and one notice per epoch (slice 2F.10, feature epochs;
-- REQ-CUST-ACAD-018; UJ-16.S52, S55, UJ-15.S46, E32, UJ-17.S91). completions_notified_at is when the student and her coach were told
-- that the completions of the epoch are recorded, parents_notified_at when her guardians were, parents_notified_by who told them with
-- *Eltern benachrichtigen* (NULL for the server on the next epoch's first day). The earlier binary told of each entry, so every plan
-- that has a completion counts as told for the student and the coach: completions_notified_at becomes the latest recorded_at of its
-- completions; the guardians stay untold. epoch_reminders takes the kinds of the three reminders and of the notice job.
-- completion_reminder_settings is the school's setting; without its row three reminders after 7 days, 14 days after the first and 7
-- days before the next epoch hold. The previous binary ignores the columns and the table.

ALTER TABLE epoch_plans
    ADD COLUMN completions_notified_at timestamptz,
    ADD COLUMN parents_notified_at     timestamptz,
    ADD COLUMN parents_notified_by     uuid REFERENCES users (user_id) ON DELETE SET NULL;

UPDATE epoch_plans pl SET completions_notified_at = r.at
  FROM (SELECT x.plan_id, max(x.recorded_at) AS at
          FROM (SELECT en.plan_id, mc.recorded_at
                  FROM module_completions mc JOIN enrolments en ON en.enrolment_id = mc.enrolment_id
                UNION ALL
                SELECT p.plan_id, sc.recorded_at
                  FROM self_module_completions sc
                  JOIN self_modules sm ON sm.self_module_id = sc.self_module_id
                  JOIN epoch_plans p ON p.student_id = sm.student_id AND p.epoch_id = sm.epoch_id) x
         GROUP BY x.plan_id) r
 WHERE r.plan_id = pl.plan_id;

ALTER TABLE epoch_reminders DROP CONSTRAINT epoch_reminders_kind_check;
ALTER TABLE epoch_reminders ADD CONSTRAINT epoch_reminders_kind_check
    CHECK (kind IN ('TRIAL', 'PLANS', 'COMPLETIONS_1', 'COMPLETIONS_2', 'COMPLETIONS_3', 'COMPLETION_NOTICE'));

CREATE TABLE completion_reminder_settings (
    only_row    boolean     PRIMARY KEY DEFAULT true CHECK (only_row),
    count       smallint    NOT NULL CHECK (count BETWEEN 0 AND 3),
    first_days  smallint    NOT NULL CHECK (first_days BETWEEN 1 AND 99),
    second_days smallint    NOT NULL CHECK (second_days BETWEEN 1 AND 99),
    third_days  smallint    NOT NULL CHECK (third_days BETWEEN 1 AND 99),
    updated_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at  timestamptz NOT NULL,
    row_version bigint      NOT NULL DEFAULT 1
);
COMMENT ON TABLE completion_reminder_settings IS 'retention: NONE (no personal data)';
