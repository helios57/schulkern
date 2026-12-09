-- 0114_epochs_staff_enrolments: an enrolment the office made, and a place over the maximum (slice
-- 2B.6, feature epochs; REQ-CUST-ACAD-009, REQ-CUST-GOV-021; UJ-17.S38, S39; DATA-MODEL §4, "Places").
-- entered_by names the staff member who enrolled a student or put her on the waitlist (empty for the
-- student's own pick and for the draw); the override columns carry the school admin's reason for a
-- place over the maximum, who gave it and when (the Override chip; the audit row is written with it).
-- The previous binary neither reads nor writes the new columns.
ALTER TABLE enrolments
    ADD COLUMN entered_by      uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN override_reason text CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    ADD COLUMN override_by     uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN override_at     timestamptz;
