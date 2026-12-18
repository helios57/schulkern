-- 0150_epochs_trial_at_once: a trial takes effect at once (slice 2F.8, feature epochs; REQ-CUST-ACAD-021, REQ-CUST-ACAD-012;
-- UJ-15.S28, UJ-16.S46, S47, S49; DATA-MODEL §4, "Trial"). A trial enrolment that still waits for a decision becomes CONFIRMED
-- and loses the warning TRIAL (the code is no longer set); its note goes with it, nobody decides it any more. The table
-- epoch_reminders holds which of the two reminder jobs of an epoch ran, so each reminds once per epoch also when the dates of
-- the epoch moved and the job was queued again. The previous binary reads a CONFIRMED trial as an accepted one and ignores
-- the table. One job (kind epochs.reminders_backfill, due at a fixed past instant, so no business time is read here) queues the two
-- reminders of every epoch that exists already; it runs once.
UPDATE enrolments
   SET status = 'CONFIRMED', warnings = array_remove(warnings, 'TRIAL'), student_note = NULL,
       decided_by = NULL, decided_at = NULL, decision_comment = NULL, row_version = row_version + 1
 WHERE trial AND status = 'PENDING';
UPDATE enrolments SET warnings = array_remove(warnings, 'TRIAL') WHERE trial AND 'TRIAL' = ANY (warnings);

CREATE TABLE epoch_reminders (
    epoch_id uuid        NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    kind     text        NOT NULL CHECK (kind IN ('TRIAL', 'PLANS')),
    sent_at  timestamptz NOT NULL,
    PRIMARY KEY (epoch_id, kind)
);
COMMENT ON TABLE epoch_reminders IS 'retention: OPERATIONAL (when the coach reminders of an epoch ran; no names)';

INSERT INTO background_jobs (feature, kind, payload, idempotency_key, status, run_at, created_at)
VALUES ('epochs', 'epochs.reminders_backfill', ''::bytea, 'epochs.reminders_backfill:0150', 'QUEUED', 'epoch'::timestamptz, 'epoch'::timestamptz)
ON CONFLICT (idempotency_key) DO NOTHING;
